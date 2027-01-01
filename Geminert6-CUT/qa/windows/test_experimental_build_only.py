"""Bounded offline verifier tests. Synthetic PE records are never executed."""
import json,stat,struct,tempfile,unittest,zipfile
from pathlib import Path
import qualify_experimental_build as q
def fake_pe(machine=0x8664,subsystem=2,signed=False,installer=False):
    b=bytearray(800);b[:2]=b'MZ';struct.pack_into('<I',b,60,128);b[128:132]=b'PE\0\0';struct.pack_into('<HH',b,132,machine,3);o=152;struct.pack_into('<H',b,148,240 if machine==0x8664 else 224);struct.pack_into('<H',b,o,0x20b if machine==0x8664 else 0x10b);struct.pack_into('<H',b,o+68,subsystem);dd=o+(112 if machine==0x8664 else 96);struct.pack_into('<I',b,dd-4,16)
    if signed:struct.pack_into('<II',b,dd+32,700,20)
    if installer:
        s=b'<requestedExecutionLevel level="asInvoker" uiAccess="false"/>';b[500:500+len(s)]=s
    return bytes(b)
class BuildOnlyTests(unittest.TestCase):
    def test_pe_unsigned_invoker(self):
        q.pe(fake_pe(),0x8664,2);q.pe(fake_pe(subsystem=3),0x8664,3);q.pe(fake_pe(0x14c,2,installer=True),0x14c,2,True)
        for d,m,s,i in [(fake_pe(signed=True),0x8664,2,False),(fake_pe(0x14c),0x8664,2,False),(fake_pe(),0x8664,3,False),(fake_pe(0x14c),0x14c,2,True),(b'MZ'+b'x'*600,0x8664,2,False),(fake_pe()[:150],0x8664,2,False)]:
            with self.assertRaises(q.Refusal):q.pe(d,m,s,i)
    def test_portable_exact_allowlist(self):
        with tempfile.TemporaryDirectory(prefix='cut-build-parser-')as t:
            root=Path(t);gr=root/'go';gr.mkdir();(gr/'LICENSE').write_text('synthetic license');(gr/'PATENTS').write_text('synthetic patent');src=q.BUILDER.source_inventory();d=q.expected_source_payload(q.ROOT,gr);d['CUT.exe']=fake_pe();d['cutdesk.exe']=fake_pe(subsystem=3);d['START-HERE.txt']=q.BUILDER.EXPERIMENTAL_START.encode();font=q.ROOT/'captions'/'raster'/'assets'/'DejaVuSans.ttf';d['THIRD-PARTY-NOTICES.txt']=('No FFmpeg or ffprobe binaries are distributed.\n'+q.digest(font)+'  DejaVuSans.ttf\n'+''.join(q.sha_bytes(d[n])+'  '+n+'\n'for n in sorted(q.NOTICE_NAMES))).encode()
            def build(name,data=None,edit=None,extra=None,link=None):
                payload=dict(d if data is None else data);m={'scope':q.SCOPE,'target':'windows-amd64','go':q.GO_VERSION,'source':src,'payload':{'CUT/'+n:{'bytes':len(v),'sha256':q.sha_bytes(v)}for n,v in payload.items()},'externalDependencies':['FFmpeg','FFprobe','local browser'],'codecBinariesBundled':False,'experimentalShortcutArgs':q.ARGS}
                if edit:edit(m)
                payload['BUILD-MANIFEST.json']=json.dumps(m).encode();path=root/name
                with zipfile.ZipFile(path,'w')as z:
                    for n,v in sorted(payload.items()):
                        i=zipfile.ZipInfo('CUT/'+n,(1980,1,1,0,0,0));i.create_system=3;i.external_attr=((stat.S_IFLNK if n==link else stat.S_IFREG)|0o644)<<16;i.compress_type=zipfile.ZIP_DEFLATED;z.writestr(i,v)
                    if extra:
                        i=zipfile.ZipInfo(extra,(1980,1,1,0,0,0));i.create_system=3;i.external_attr=(stat.S_IFREG|0o644)<<16;i.compress_type=zipfile.ZIP_DEFLATED;z.writestr(i,b'no')
                return path
            self.assertEqual(set(q.verify_portable(build('good.zip'),src,gr)),set(q.ALL_NAMES));altered=dict(d);altered['ui/index.html']=b'changed';missing=dict(d);missing.pop('NSIS-3.11-NOTICES.txt');signed=dict(d);signed['CUT.exe']=fake_pe(signed=True)
            for p in (build('codec.zip',extra='CUT/ffmpeg.exe'),build('path.zip',extra='CUT/../private.txt'),build('alias.zip',extra='CUT/cut.EXE'),build('link.zip',link='ui/index.html'),build('altered.zip',data=altered),build('missing.zip',data=missing),build('signed.zip',data=signed),build('scope.zip',edit=lambda m:m.update(scope='released')),build('flag.zip',edit=lambda m:m.update(codecBinariesBundled=True)),build('hash.zip',edit=lambda m:m['payload']['CUT/CUT.exe'].update(sha256='0'*64)),build('shortcut.zip',edit=lambda m:m.update(experimentalShortcutArgs=[]))):
                with self.subTest(p=p.name),self.assertRaises(q.Refusal):q.verify_portable(p,src,gr)
    def test_nsis_exact_listing(self):
        d={'CUT.exe':b'123','ui/index.html':b'45'};p={'$PLUGINSDIR/System.dll':b'6789'};h='\nType = Nsis\nPhysical Size = 12345\nSubType = NSIS-3 Unicode BadCmd=13\n';m=[('$PLUGINSDIR/System.dll','4'),('CUT.exe','3'),('ui/index.html','')]
        def listing(v):return h+'\n----------\n'+'\n\n'.join(f'Path = {n}\nSize = {s}\nAttributes = \nMethod = LZMA:23\nSolid = +'for n,s in v)+'\n'
        self.assertEqual(set(q.listing(listing(m),d,p,12345)),set(d)|set(p))
        for bad in (m+[('ffprobe.exe','2')],m+[('cut.EXE','3')],m[:-1]+[('../private.txt','2')],m[:-1],[(m[0][0],'9'),*m[1:]],[(m[0][0],''),*m[1:]],m+[m[0]]):
            with self.subTest(bad=bad),self.assertRaises(q.Refusal):q.listing(listing(bad),d,p,12345)
        with self.assertRaises(q.Refusal):q.listing(listing(m),d,p,100)
        with self.assertRaises(q.Refusal):q.unique_json(b'{"x":1,"x":2}')
if __name__=='__main__':unittest.main()
