"""Independent Python standard-library conformance oracle and fixture exporter.

No installation, network, unknown path extraction, external codec or executable.
Not a native editor. ZIP entries are streams, never filesystem instructions.
"""
import hashlib, io, json, re, struct, sys, unicodedata, zipfile
from pathlib import Path
U=re.compile(r'[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\Z')
H=re.compile(r'[0-9a-f]{64}\Z'); M=1<<20; D=8<<20; LIMIT=1<<30; N=10000
KEYS=set('format major minor projectId revisionId parents title ownerApp documents assets requiredFeatures'.split())
def need(v,msg):
    if not v: raise ValueError(msg)
def sha(b): return hashlib.sha256(b).hexdigest()
def enc(o):
    return json.dumps(o,ensure_ascii=False,sort_keys=True,separators=(',',':'),allow_nan=False).replace('\u2028','\\u2028').replace('\u2029','\\u2029').encode()
def parse(data,cap):
    need(len(data)<=cap,'JSON size')
    def obj(pairs):
        o={}
        for k,v in pairs:
            need(k not in o and len(k.encode())<=256,'duplicate/large key');o[k]=v
        return o
    def numeric(s):
        need(len(s)<=17 and re.fullmatch(r'0|-?[1-9][0-9]*',s),'integer shape')
        n=int(s);need(abs(n)<(1<<53),'integer size');return n
    def bad(x): raise ValueError('exact integers only')
    o=json.loads(data.decode('utf-8'),object_pairs_hook=obj,parse_int=numeric,parse_float=bad,parse_constant=bad)
    count=0
    def walk(v,depth):
        nonlocal count
        count+=1;need(count<=120000 and depth<=32,'complexity')
        if type(v) is str:need(len(v.encode())<=M,'string size')
        if type(v) is list:
            for x in v:walk(x,depth+1)
        if type(v) is dict:
            for x in v.values():walk(x,depth+1)
    walk(o,0);need(type(o) is dict,'root object');return o
def intin(x,a,b):return type(x) is int and a<=x<=b
def label(s):
    return type(s) is str and 0<len(s.encode())<=256 and all(unicodedata.category(ch)!='Cc' and not (0x202a<=ord(ch)<=0x202e or 0x2066<=ord(ch)<=0x2069) for ch in s)
def normalize(m):
    need(set(m)==KEYS or set(m)==KEYS|{'extensions'},'fields')
    need(m['format']=='g6.project' and intin(m['major'],1,1) and intin(m['minor'],0,65535) and m['ownerApp']=='cut' and label(m['title']),'version/owner/title')
    need(m['requiredFeatures']==[],'required features')
    ext=m.get('extensions',{});need(type(ext) is dict and len(ext)<=64 and all(re.fullmatch(r'[a-z][a-z0-9-]{0,30}(\.[a-z][a-z0-9-]{0,30}){1,4}',k) and type(v) is bool for k,v in ext.items()),'extensions')
    p=m['parents'];need(type(p) is list and len(p)<=2,'parents');ids=[m['projectId'],m['revisionId'],*p];m['parents']=sorted(p)
    expect={};media={}
    for group in ('documents','assets'):
        elems=m[group];need(type(elems) is list and len(elems)<N,'count')
        for x in elems:
            id,h,size=x['id'],x['sha256'],x['bytes'];ids.append(id)
            need(type(h) is str and H.fullmatch(h) and intin(size,0,LIMIT),'resource')
            if group=='documents':
                need(set(x)=={'id','kind','schemaMajor','sha256','bytes'} and x['kind']=='cut.timeline' and intin(x['schemaMajor'],1,1) and 2<=size<=D,'document')
                expect['docs/'+id+'.json']=(h,size,True)
            else:
                need(set(x)=={'id','label','mediaType','bytes','sha256','storage'} and label(x['label']) and re.fullmatch(r'[a-z][a-z0-9.+-]{0,31}/[a-z0-9][a-z0-9.+-]{0,63}',x['mediaType']),'asset')
                st=x['storage'];need(st in ('missing','embedded') and media.get(h,(size,st))==(size,st),'shared asset consistency');media[h]=(size,st)
                if st=='embedded':expect[f'media/{h[:2]}/{h}']=(h,size,False)
        m[group]=sorted(elems,key=lambda o:o['id'])
    need(all(type(id) is str and U.fullmatch(id) for id in ids) and len(set(ids))==len(ids),'identities')
    need(len(expect)+1<=N and sum(v[1] for v in expect.values())<=LIMIT and len(enc(m))<=M,'budget')
    logical={**m,'assets':[{k:v for k,v in a.items() if k!='storage'} for a in m['assets']]}
    return expect,sha(enc(logical))
def preflight(f):
    f.seek(0,2);n=f.tell();need(22<=n<=LIMIT,'archive size');tail=n-22
    def read(off,k):
        need(0<=off<=n-k and k<=256,'header boundary');f.seek(off);b=f.read(k);need(len(b)==k,'header truncated');return b
    e=struct.unpack('<4s4H2IH',read(tail,22))
    need(e[0]==b'PK\x05\x06' and e[1:3]==(0,0) and e[-1]==0,'ZIP end')
    ct1,ct2,cs,co=e[3:7]
    if ct1==65535 or ct2==65535 or cs==0xffffffff or co==0xffffffff:
        sig,disk,off,disks=struct.unpack('<4sIQI',read(tail-20,20))
        need(sig==b'PK\x06\x07' and disk==0 and disks==1 and off==tail-76,'locator')
        z=struct.unpack('<4sQ2H2I4Q',read(off,56));need(z[0]==b'PK\x06\x06' and z[1]==44 and z[3]<=45 and z[4:6]==(0,0),'ZIP64')
        for a,b,s in zip((ct1,ct2,cs,co),z[6:],(65535,65535,0xffffffff,0xffffffff)):need(a==s or a==b,'end conflict')
        ct1,ct2,cs,co=z[6:];tail=off
    need(ct1==ct2 and 1<=ct1<=N and 0<=co<=tail and cs==tail-co and cs<=ct1*147,'central directory bounds')
    # Bound zipfile entry allocation independently of its own declared record count.
    p=co
    for i in range(ct1):
        b=read(p,46);need(b[:4]==b'PK\x01\x02','central entry');nl,el,cl=struct.unpack_from('<3H',b,28)
        need(0<nl<=73 and el<=28 and cl==0,'entry variable fields');p+=46+nl+el;need(p<=tail,'catalog bounds')
    need(p==tail,'unclaimed table');return co,ct1,n
def extra_sizes(values,extra):
    num=values.count(0xffffffff)
    need(not extra if num==0 else len(extra)==4+8*num and struct.unpack_from('<HH',extra)==(1,8*num),'extra fields')
    it=iter(struct.unpack('<'+'Q'*num,extra[4:]) if num else ())
    v=[next(it) if a==0xffffffff else a for a in values];need(all(a<=LIMIT for a in v),'large member');return v
def verify(path):
    with open(path,'rb') as f:
        co,count,n=preflight(f)
        with zipfile.ZipFile(f) as z:
            infos=z.infolist();need(len(infos)==count,'entry count')
            names=set();p=0
            for info in sorted(infos,key=lambda i:i.header_offset):
                nm=info.orig_filename;need(nm==info.filename and nm not in names and nm.isascii(),'ambiguous name');names.add(nm)
                need(info.create_system in (0,3,10,19) and info.extract_version<=45 and info.flag_bits in (0,2048) and info.compress_type==0 and not info.comment and not info.volume and not info.internal_attr,'entry metadata')
                mode=info.external_attr>>16;need(not((info.external_attr&65535)&~32) and not(mode&~0o100777) and (info.create_system not in (0,10) or mode==0),'external attrs')
                # Inspect raw central ZIP64 fields independently, including unknown extras.
                # A second sequential scan below ties size/offset sentinels to permitted extra values.
                need(info.header_offset==p and info.compress_size==info.file_size<=LIMIT,'gap/size')
                f.seek(p);lh=f.read(30);need(len(lh)==30 and lh[:4]==b'PK\x03\x04','local')
                _,ver,fl,method,tm,dt,crc,comp,uncomp,nl,el=struct.unpack('<4s5H3I2H',lh)
                need(ver<=45 and fl==info.flag_bits and method==0 and crc==info.CRC and nl==len(nm) and el<=20 and f.read(nl)==nm.encode('ascii'),'local header')
                ls=extra_sizes([uncomp,comp],f.read(el));need(ls==[info.file_size,info.file_size],'local sizes');p=f.tell()+info.file_size
                sr=(info.date_time[0]-1980)<<9 | info.date_time[1]<<5 | info.date_time[2];st=info.date_time[3]<<11 | info.date_time[4]<<5 | info.date_time[5]//2
                need((dt,tm)==(sr,st),'date/time mismatch')
            need(p==co,'unclaimed bytes')
            p=co
            for info in infos:
                f.seek(p);raw=f.read(46);nl,el,cl=struct.unpack_from('<3H',raw,28);f.seek(nl,1)
                extra=f.read(el);u=struct.unpack_from('<I',raw,24)[0];c=struct.unpack_from('<I',raw,20)[0];off=struct.unpack_from('<I',raw,42)[0]
                need(extra_sizes([u,c,off],extra)==[info.file_size,info.compress_size,info.header_offset],'central sizes');p+=46+nl+el
            meta=z.getinfo('project.json');need(meta.file_size<=M,'manifest size');manifest=parse(z.read(meta),M)
            expected,digest=normalize(manifest);need(names==set(expected)|{'project.json'},'missing or unlisted member')
            for name,(h,sz,doc) in expected.items():
                info=z.getinfo(name);need(info.file_size==sz,'declared length')
                with z.open(info) as stream:
                    if doc:
                        b=stream.read(D+1);need(len(b)==sz and sha(b)==h,'document integrity');parse(b,D)
                    else:
                        calc=hashlib.sha256();total=0
                        while (b:=stream.read(65536)):calc.update(b);total+=len(b)
                        need(total==sz and calc.hexdigest()==h,'media integrity')
            return digest
def write_archive(items,target):
    """Independent classic ZIP writer, entry byte contents passed explicitly."""
    with zipfile.ZipFile(target,'w',compression=zipfile.ZIP_STORED,allowZip64=True) as z:
        for name,data in sorted(items,key=lambda item:item[0]):
            zi=zipfile.ZipInfo(name,(1980,1,1,0,0,0));zi.create_system=3;zi.external_attr=0o100600<<16
            z.writestr(zi,data)
if __name__=='__main__':
    try:print(verify(sys.argv[1]))
    except Exception as e:print('rejected:',str(e),file=sys.stderr);sys.exit(1)
