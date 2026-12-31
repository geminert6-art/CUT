"""Generate the original, inert fixtures. All payloads are authored here."""
import argparse, copy, io, json, struct, warnings, zipfile
from pathlib import Path
from reference import enc,sha,write_archive,verify
P=Path(__file__).resolve().parents[1]/'fixtures'
ID=lambda n:f'00000000-0000-4000-8000-{n:012x}'
def base():
    return dict(format='g6.project',major=1,minor=0,projectId=ID(1),revisionId=ID(2),parents=[],title='Lantern & rain',ownerApp='cut',documents=[],assets=[],requiredFeatures=[])
payload=b'G6 original fixture\x00'+bytes(range(64));h=sha(payload);media=f'media/{h[:2]}/{h}'
def art(id=4,st='embedded'):return dict(id=ID(id),label='Dusk <study> ☾',mediaType='application/octet-stream',bytes=len(payload),sha256=h,storage=st)
doc=b'{"schemaMajor":1,"conformance":"envelope-only"}'
def desc(data=doc):return dict(id=ID(3),kind='cut.timeline',schemaMajor=1,bytes=len(data),sha256=sha(data))
docs='docs/'+ID(3)+'.json'
def extract_bytes(items):
    b=io.BytesIO()
    with warnings.catch_warnings():
        warnings.simplefilter('ignore',UserWarning);write_archive(items,b)
    return b.getvalue()
def main(out):
    out.mkdir(parents=True,exist_ok=True);index={}
    def fixture(name,m=None,files=(),valid=True,raw=None,edit=None):
        meta=raw if raw is not None else enc(m if m is not None else base())
        data=extract_bytes([('project.json',meta),*files]);data=edit(data) if edit else data
        target=out/(name+'.g6project');target.write_bytes(data)
        try:d=verify(target); accepted=True
        except Exception:d=None;accepted=False
        if accepted!=valid:raise AssertionError((name,d,valid))
        index[name]={'valid':valid,'bytes':len(data),'packageSha256':sha(data)}
        if valid:index[name]['logicalSha256']=d
    m=base();fixture('empty',m)
    m['documents']=[desc()];m['assets']=[art()];fixture('embedded',m,[(docs,doc),(media,payload)])
    m['assets'][0]['storage']='missing';fixture('missing',m,[(docs,doc)])
    m['assets']=[art(5),art(4)];fixture('duplicate-media-refs',m,[(docs,doc),(media,payload)])
    m=base();m['minor']=1;fixture('compatible-minor-one',m)
    m=base();m['extensions']={'org.g6.quiet':True};fixture('optional-extension',m)
    m['requiredFeatures']=['org.g6.future'];fixture('required-feature',m,valid=False)
    m=base();m['major']=2;fixture('unknown-major',m,valid=False)
    fixture('duplicate-entry',base(),[('project.json',enc(base()))],False)
    m=base();m['assets']=[art()];fixture('wrong-media-hash',m,[(media,b'x'*len(payload))],False)
    fixture('oversized-metadata',raw=enc(base())+b' '*(1<<20),valid=False)
    fixture('out-of-bound-member',base(),[('../not-a-resource',b'')],False)
    fixture('noncanonical-case',base(),[('PROJECT.JSON',b'{}')],False)
    m=base();m['assets']=[art()];fixture('unlisted-missing-media',m,valid=False)
    m['assets'][0]['bytes']+=1;fixture('declared-size-mismatch',m,[(media,payload)],False)
    m=base();m['assets']=[art(4,'missing'),art(5,'embedded')];fixture('inconsistent-shared-storage',m,[(media,payload)],False)
    m=base();m['assets']=[art(4,'missing'),art(4,'missing')];fixture('duplicate-resource-id',m,valid=False)
    m=base();m['documents']=[desc()];m['documents'][0]['schemaMajor']=7;fixture('document-version',m,[(docs,doc)],False)
    bad=b'{"nested":{"a":1,"\\u0061":2}}';m=base();m['documents']=[desc(bad)];fixture('duplicate-json-document',m,[(docs,bad)],False)
    fixture('duplicate-json-manifest',raw=b'{"title":"a",'+enc(base())[1:],valid=False)
    fixture('unpaired-surrogate',raw=enc(base()).replace(b'Lantern & rain',b'broken \\ud800'),valid=False)
    fixture('unknown-locator-field',raw=enc({**base(),'sourcePath':'not-an-access-grant'}),valid=False)
    fixture('overlarge-integer',raw=enc(base()).replace(b'"minor":0',b'"minor":9007199254740993'),valid=False)
    def patch(name,offset,value,kind):
        def f(data):
            b=bytearray(data);where=0 if kind=='local' else b.index(b'PK\x01\x02');b[where+offset:where+offset+len(value)]=value;return bytes(b)
        fixture(name,valid=False,edit=f)
    patch('symlink-metadata',38,struct.pack('<I',0o120777<<16),'central')
    patch('encrypted-flag',8,struct.pack('<H',1),'central')
    patch('descriptor-flag',8,struct.pack('<H',8),'central')
    patch('compressed-method',10,struct.pack('<H',8),'central')
    patch('declared-huge-member',22,struct.pack('<I',0xfffffffe),'local')
    patch('disagreeing-local-name',30,b'P','local')
    fixture('trailing-bytes',valid=False,edit=lambda b:b+b'not-a-footer')
    fixture('truncated',valid=False,edit=lambda b:b[:-3])
    # Explicit ZIP64 entry sizes/offset and end, even though the payload is tiny.
    def force64(data):
        old=zipfile.ZipFile(io.BytesIO(data));value=old.read('project.json');old.close()
        import zlib
        crc=zlib.crc32(value);name=b'project.json';size=len(value)
        lx=struct.pack('<HHQQ',1,16,size,size)
        local=struct.pack('<4s5H3I2H',b'PK\x03\x04',45,0,0,0,33,crc,0xffffffff,0xffffffff,len(name),len(lx))+name+lx+value
        cx=struct.pack('<HHQQQ',1,24,size,size,0)
        cd=struct.pack('<4s6H3I5H2I',b'PK\x01\x02',45,45,0,0,0,33,crc,0xffffffff,0xffffffff,len(name),len(cx),0,0,0,0,0xffffffff)+name+cx
        end64=struct.pack('<4sQ2H2I4Q',b'PK\x06\x06',44,45,45,0,0,1,1,len(cd),len(local))
        locator=struct.pack('<4sIQI',b'PK\x06\x07',0,len(local+cd),1)
        end=struct.pack('<4s4H2IH',b'PK\x05\x06',0,0,65535,65535,0xffffffff,0xffffffff,0)
        return local+cd+end64+locator+end
    fixture('explicit-zip64-all-fields',edit=force64)
    def local64(data):
        plain=zipfile.ZipFile(io.BytesIO(data));value=plain.read('project.json');plain.close();buf=io.BytesIO()
        with zipfile.ZipFile(buf,'w') as z:
            zi=zipfile.ZipInfo('project.json',(1980,1,1,0,0,0));zi.create_system=3;zi.external_attr=0o100600<<16
            with z.open(zi,'w',force_zip64=True) as f:f.write(value)
        return buf.getvalue()
    fixture('explicit-zip64-local',edit=local64)
    fixture('unclaimed-prefix',valid=False,edit=lambda b:b'NO'+b)
    fixture('entry-case-variant',base(),[('Docs/00000000-0000-4000-8000-000000000003.json',b'{}')],False)
    def wrong_crc(data):
        x=bytearray(data);j=x.index(b'PK\x01\x02');x[14:18]=x[j+16:j+20]=b'\x00'*4;return bytes(x)
    fixture('wrong-stored-crc',valid=False,edit=wrong_crc)
    fixture('local-extra-unknown',valid=False,edit=lambda b:local64(b).replace(b'\x01\x00\x10\x00',b'\x02\x00\x10\x00',1))
    fixture('conflicting-zip64-end',valid=False,edit=lambda b:force64(b)[:-14]+struct.pack('<H',2)+force64(b)[-12:])
    (out/'index.json').write_bytes(json.dumps(index,indent=2,sort_keys=True).encode()+b'\n')
    print(f'{len(index)} cases: {sum(r["valid"] for r in index.values())} accept, {sum(not r["valid"] for r in index.values())} reject')
if __name__=='__main__':
    p=argparse.ArgumentParser();p.add_argument('--out',type=Path,default=P);main(p.parse_args().out)
