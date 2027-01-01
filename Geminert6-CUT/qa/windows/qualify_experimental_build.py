"""Exact build-only qualification. Never executes generated Windows binaries.
No installation, privilege change, network bootstrap, signing or release.
"""
from __future__ import annotations
import argparse,ctypes,hashlib,importlib.util,json,os,platform,re,shutil,stat,struct,subprocess,sys,tempfile,zipfile
from pathlib import Path
from hosted_trim_qualification import exact_source,OWNER
from installed_trim_inventory import ancestry,ordinary,digest
ROOT=Path(__file__).resolve().parents[2]; REPO=ROOT.parent
SPEC=importlib.util.spec_from_file_location('build_desktop',ROOT/'packaging'/'build_desktop.py'); BUILDER=importlib.util.module_from_spec(SPEC); SPEC.loader.exec_module(BUILDER)
GO_VERSION='go1.27.5';SCOPE='UNSIGNED EXPERIMENTAL Windows build-only candidate; no installed runtime certification'
BASE='CUT-windows-amd64-UNSIGNED-EXPERIMENTAL';PORTABLE=BASE+'.zip';INSTALLER=BASE+'-setup.exe';RECEIPT='BUILD-ONLY-QUALIFICATION.json'
ARGS=['--windows-trim-pilot','--windows-effects-pilot','--windows-linked-pilot']
UI_NAMES=frozenset('''ui/api.js ui/app.js ui/captions/caption-lane.css ui/captions/caption-lane.mjs ui/captions/caption-model.mjs ui/commands/command-deck.css ui/commands/command-deck.mjs ui/commands/command-model.mjs ui/editor-model.js ui/highprofile/captions.mjs ui/highprofile/editor.css ui/highprofile/editor.html ui/highprofile/editor.mjs ui/icons.js ui/index.html ui/preview.js ui/style.css ui/visuals.js'''.split())
NOTICE_NAMES=frozenset(('licenses/captions/LICENSE-DejaVu-Sans-TTF.txt','licenses/captions/LICENSE-DejaVu.txt'))
PAYLOAD_NAMES=UI_NAMES|NOTICE_NAMES|frozenset(('CUT.exe','cutdesk.exe','Go-LICENSE.txt','Go-PATENTS.txt','LICENSE.txt','NOTICE.txt','Suite-Format-LICENSE.txt','START-HERE.txt','THIRD-PARTY-NOTICES.txt','NSIS-3.11-NOTICES.txt'))
ALL_NAMES=PAYLOAD_NAMES|{'BUILD-MANIFEST.json'}
PLUGINS={'$PLUGINSDIR/modern-wizard.bmp':'Contrib/Graphics/Wizard/win.bmp','$PLUGINSDIR/nsDialogs.dll':'Plugins/x86-unicode/nsDialogs.dll','$PLUGINSDIR/System.dll':'Plugins/x86-unicode/System.dll'}
LIMIT=96<<20;FILE_LIMIT=48<<20;COMMIT=re.compile(r'[a-f0-9]{40}\Z')
SHORTCUTS={'Geminert6 CUT Dev.lnk':'','Geminert6 CUT Trim Pilot (experimental).lnk':ARGS[0],'Geminert6 CUT Effects Room (experimental).lnk':ARGS[1],'Geminert6 CUT Linked Edit Room (experimental).lnk':ARGS[2]}
class Refusal(Exception):pass
def need(x,m):
    if not x:raise Refusal(m)
def unique_json(blob):
    def hook(items):
        d={}
        for k,v in items:need(k not in d,'duplicate manifest member');d[k]=v
        return d
    return json.loads(blob,object_pairs_hook=hook)
def sha_bytes(v):return hashlib.sha256(v).hexdigest()
def ordinary_file(p,maximum=FILE_LIMIT):
    need(ancestry(p)and ordinary(p)and 0<p.stat().st_size<=maximum,'ordinary bounded local file required');return p
def run(args,cwd=ROOT,timeout=90,env=None):
    r=subprocess.run([str(x)for x in args],cwd=cwd,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=timeout,check=False)
    need(r.returncode==0,'local build or archive inspection failed');need(len(r.stdout)<=2<<20 and len(r.stderr)<=2<<20,'unexpected tool output length');return r.stdout
def pe(data,machine,subsystem,installer=False):
    need(512<=len(data)<=FILE_LIMIT and data[:2]==b'MZ','non-PE payload');at=struct.unpack_from('<I',data,60)[0];need(64<=at<=len(data)-256 and data[at:at+4]==b'PE\0\0','PE header bounds');m,sections=struct.unpack_from('<HH',data,at+4);size=struct.unpack_from('<H',data,at+20)[0];o=at+24;magic=struct.unpack_from('<H',data,o)[0];dd=o+(112 if magic==0x20b else 96)
    need(m==machine and 1<=sections<=96 and magic==(0x20b if machine==0x8664 else 0x10b)and o+size<=len(data)and dd+40<=o+size,'PE machine/optional header mismatch');need(struct.unpack_from('<H',data,o+68)[0]==subsystem and struct.unpack_from('<I',data,dd-4)[0]>=5 and struct.unpack_from('<II',data,dd+32)==(0,0),'PE subsystem or unsigned certificate table mismatch')
    if installer:need(data[:min(len(data),1<<20)].count(b'<requestedExecutionLevel level="asInvoker" uiAccess="false"/>')==1,'installer execution-level marker differs')
def expected_source_payload(root,goroot):
    d={name:root/name for name in UI_NAMES};d.update({'Go-LICENSE.txt':goroot/'LICENSE','Go-PATENTS.txt':goroot/'PATENTS','LICENSE.txt':root/'LICENSE','NOTICE.txt':root/'NOTICE','Suite-Format-LICENSE.txt':root.parent/'Geminert6-Suite-Format'/'LICENSE','NSIS-3.11-NOTICES.txt':root/'packaging'/'NSIS-3.11-NOTICES.txt'})
    for name in NOTICE_NAMES:d[name]=root/'captions'/'raster'/'assets'/Path(name).name
    return {name:ordinary_file(p).read_bytes()for name,p in d.items()}
def verify_portable(archive,source,goroot):
    ordinary_file(archive,LIMIT);expected=expected_source_payload(ROOT,goroot)
    with zipfile.ZipFile(archive)as z:
        info=z.infolist();names=[x.filename for x in info];need(len(names)==len(ALL_NAMES)==len(set(n.casefold()for n in names))and set(names)=={'CUT/'+n for n in ALL_NAMES},'portable payload allowlist mismatch')
        need(all(0<x.file_size<=FILE_LIMIT and not x.is_dir()and not(x.flag_bits&1)and x.compress_type==zipfile.ZIP_DEFLATED and ((x.external_attr>>16)&0o170000)==stat.S_IFREG and x.date_time==(1980,1,1,0,0,0)for x in info)and sum(x.file_size for x in info)<=LIMIT,'nonregular/encrypted/unbounded/noncanonical ZIP');need(z.testzip()is None,'portable ZIP CRC mismatch');data={n[4:]:z.read(n)for n in names}
    m=unique_json(data['BUILD-MANIFEST.json']);need(set(m)=={'scope','target','go','source','payload','externalDependencies','codecBinariesBundled','experimentalShortcutArgs'}and m['scope']==SCOPE and m['target']=='windows-amd64'and m['go']==GO_VERSION and m['source']==source and m['codecBinariesBundled']is False and m['externalDependencies']==['FFmpeg','FFprobe','local browser']and m['experimentalShortcutArgs']==ARGS,'build manifest identity/policy mismatch')
    need(m['payload']=={'CUT/'+n:{'bytes':len(data[n]),'sha256':sha_bytes(data[n])}for n in PAYLOAD_NAMES},'portable manifest payload hash mismatch');need(all(data[n]==v for n,v in expected.items())and sha_bytes(data['NSIS-3.11-NOTICES.txt'])==BUILDER.NSIS_NOTICE_SHA256,'ordinary UI/license bytes changed')
    text=data['START-HERE.txt'].decode('utf-8');need(text==BUILDER.EXPERIMENTAL_START and all(text.count(arg)==1 for arg in ARGS),'experimental instructions differ');font=ordinary_file(ROOT/'captions'/'raster'/'assets'/'DejaVuSans.ttf');lines=data['THIRD-PARTY-NOTICES.txt'].decode().splitlines();need('No FFmpeg or ffprobe binaries are distributed.'in lines and digest(font)+'  DejaVuSans.ttf'in lines and all(sha_bytes(data[n])+'  '+n in lines for n in NOTICE_NAMES),'font notice evidence differs');r=str(REPO);need(all(r.encode('utf-8')not in b and r.encode('utf-16le')not in b for b in data.values()),'embedded checkout path')
    pe(data['CUT.exe'],0x8664,2);pe(data['cutdesk.exe'],0x8664,3);return data
def listing(text,data,plugins,actual_size):
    need(text.count('\n----------\n')==1,'unexpected NSIS archive listing format');header,body=text.split('\n----------\n');need('\nType = Nsis\n'in header and re.search(r'(?m)^Physical Size = '+str(actual_size)+r'$',header)and '\nSubType = NSIS-3 Unicode'in header,'unexpected NSIS format/size');names={};folded=set();expected={k:len(v)for k,v in (data|plugins).items()}
    for block in body.strip().split('\n\n'):
        fields={}
        for row in block.splitlines():
            key,sep,val=row.partition(' = ');need(sep and key not in fields,'malformed NSIS member');fields[key]=val
        name=fields.get('Path','').replace('\\','/');need(name in expected and name.casefold()not in folded and fields.get('Attributes','')in ('','A')and fields.get('Method','').startswith('LZMA:')and fields.get('Solid')=='+','unexpected NSIS member or attributes');size=fields.get('Size');need(size==''or(size is not None and size.isdecimal()and int(size)==expected[name]),'NSIS member length differs');names[name]=size;folded.add(name.casefold())
    # 7-Zip may omit the final solid member size; exact bytes checked below.
    need(set(names)==set(expected)and sum(v==''for v in names.values())<=1 and(''not in names.values()or next(reversed(names))==next(k for k,v in names.items()if v=='')),'NSIS member list mismatch');return names
def verify_installer(installer,seven,nsisdir,data,work):
    ordinary_file(installer);pe(installer.read_bytes(),0x14c,2,True);plugins={n:ordinary_file(nsisdir/p).read_bytes()for n,p in PLUGINS.items()};need(sum(len(b)for b in (data|plugins).values())<=LIMIT,'NSIS expected payload exceeds bound');s=run([seven,'l','-slt','-sccUTF-8',installer],cwd=work).decode('utf-8').replace('\r\n','\n');listing(s,data,plugins,installer.stat().st_size)
    with tempfile.TemporaryDirectory(prefix='cut-nsis-inert-',dir=work)as td:
        root=Path(td);run([seven,'x','-y','-bb0','-sccUTF-8','-o'+str(root),installer],cwd=work);files={};stack=[root]
        while stack:
            for p in stack.pop().iterdir():
                if ordinary(p,True):stack.append(p)
                else:
                    ordinary_file(p);n=p.relative_to(root).as_posix();need(n not in files and len(files)<len(data)+len(plugins),'unexpected extracted path');files[n]=p
        expected=data|plugins;need(set(files)==set(expected)and all(p.stat().st_size==len(expected[n])and p.read_bytes()==expected[n]for n,p in files.items()),'NSIS extracted payload differs from ZIP/local NSIS resources')
    return {n:sha_bytes(v)for n,v in sorted(plugins.items())}
def validate_preprocessed_policy(text,mode):
    rows=[x.strip()for x in text.splitlines()];create=[x for x in rows if x.lower().startswith('createshortcut ')];remove=[x for x in rows if x.lower().startswith('delete ')and '$SMPROGRAMS'in x];names=list(SHORTCUTS)[:{'ordinary':1,'trim':2,'experimental':4}[mode]];expected=['CreateShortCut "$SMPROGRAMS\\'+n+'" "$INSTDIR\\CUT.exe"'+(' "'+SHORTCUTS[n]+'"'if SHORTCUTS[n]else '')for n in names]
    need(create==expected and remove==['Delete "$SMPROGRAMS\\'+n+'"'for n in names],'shortcut compile branch changed');need([x for x in rows if x.lower().startswith('requestexecutionlevel ')]==['RequestExecutionLevel user']and 'InstallDir "$LOCALAPPDATA\\Programs\\Geminert6\\CUT-dev"'in rows and 'IfFileExists "$INSTDIR\\." refuse_install install_new'in rows and set(x for x in rows if x.lower().startswith('setshellvarcontext '))=={'SetShellVarContext current'},'per-user first-install contract changed');need(not any(re.match(r'(?i)^(?:RMDir\s+/r|DeleteRegKey\s+HKLM|WriteReg\w+\s+HKLM|Exec(?:Wait|Shell)?\s+)',x)for x in rows),'broad removal, system registry or automatic execution')
    if mode=='experimental':need(all('IfFileExists "$SMPROGRAMS\\'+n+'" refuse_existing'in rows for n in names)and any(x.startswith('EnumRegValue $0 HKCU ')for x in rows),'experimental no-overwrite guard missing')
    return len(create)
def preprocess_shortcuts(nsis,nsisdir,work):
    counts={};env={**os.environ,'NSISDIR':str(nsisdir)}
    with tempfile.TemporaryDirectory(prefix='cut-nsis-preprocess-',dir=work)as td:
        root=Path(td);ins=root/'install.nsh';rem=root/'remove.nsh';ins.write_text('; inert fixture\n');rem.write_text('; inert fixture\n');result=root/'never-built.exe'
        for mode,flags in [('ordinary',[]),('trim',['-DCUT_ENABLE_WINDOWS_TRIM_PILOT']),('experimental',['-NOCONFIG','-DCUT_ENABLE_WINDOWS_EXPERIMENTAL_ROOMS'])]:
            args=[nsis,'-PPO',*flags,'-DRESULT='+str(result),'-DINSTALL_LIST='+str(ins),'-DREMOVE_LIST='+str(rem),ROOT/'packaging'/'installer.nsi'];raw=run(args,env=env);text=raw.decode('utf-16'if raw.startswith((b'\xff\xfe',b'\xfe\xff'))else 'utf-8',errors='replace');counts[mode]=validate_preprocessed_policy(text,mode);need(not result.exists(),'preprocess unexpectedly generated installer')
    return counts
def checked_tool_receipts(go,nsis,nsisdir,seven,hosted):
    go=ordinary_file(go);nsis=ordinary_file(nsis);seven=ordinary_file(seven);need(ancestry(nsisdir)and ordinary(nsisdir,True),'ordinary NSIS resources required');env={**os.environ,'GOTOOLCHAIN':'local','GOPROXY':'off','NSISDIR':str(nsisdir),'GOENV':'off'}
    for k in ('GOFLAGS','GOROOT','GOAMD64','GOARM64'):env.pop(k,None)
    need(run([go,'env','GOVERSION'],env=env).strip()==GO_VERSION.encode(),'Go version differs');goroot=Path(run([go,'env','GOROOT'],env=env).decode().strip());need(ordinary(goroot,True)and ancestry(goroot),'Go resource root differs');need(run([nsis,'/VERSION'if hosted else '-VERSION'],cwd=nsisdir,env=env).strip()==(b'v3.11'if hosted else b'v3.11-1'),'reviewed NSIS version unavailable');v=run([seven,'i'],cwd=seven.parent).decode('utf-8',errors='strict');need(re.search(r'(?m)^7-Zip 25\.01 \(x64\)',v),'reviewed preinstalled 7-Zip version unavailable');lib=ordinary_file(seven.parent/('7z.dll'if hosted else '7z.so'));resources={'NSIS.exe':nsis,'NSIS-stub':ordinary_file(nsisdir/'Stubs'/'lzma-x86-unicode'),'7z':seven,'7z-library':lib,'Go':go};resources.update({n:ordinary_file(nsisdir/p)for n,p in PLUGINS.items()});pins={n:digest(p)for n,p in resources.items()}
    if not hosted:need(pins['NSIS.exe']=='b945886428f881b04a504e95a5e008188e8de59ecc25fc89636710fdd98bd1bc'and pins['7z']=='244096cca12b8ec2b1330573071a53550f2369da8f2687af183f41ebdf52a9f5'and pins['7z-library']=='35f80d9c8770b11e2f80065a26239bb405fbb9b68b53c795ed9bb8ee53734457','unreviewed local snapshot')
    return goroot,resources,pins
def hosted_paths():
    need(sys.platform=='win32'and platform.machine().lower()in ('amd64','x86_64')and sys.version_info[:2]==(3,12),'native Windows x64 CPython 3.12 required');e=os.environ;need(e.get('GITHUB_ACTIONS')=='true'and e.get('RUNNER_ENVIRONMENT')=='github-hosted'and e.get('RUNNER_OS')=='Windows'and e.get('RUNNER_ARCH')=='X64'and e.get('GITHUB_EVENT_NAME')=='workflow_dispatch'and e.get('GITHUB_REPOSITORY')==OWNER+'/CUT'and all(e.get(k)==OWNER for k in ('GITHUB_REPOSITORY_OWNER','GITHUB_ACTOR','GITHUB_TRIGGERING_ACTOR')),'owner-manual public hosted build only');j=unique_json(ordinary_file(Path(e['GITHUB_EVENT_PATH']),4<<20).read_bytes());need(j['repository']['private']is False and j['inputs']['targets']=='windows-experimental-build','wrong dispatch mode')
    def known(csidl):
        b=ctypes.create_unicode_buffer(260);need(ctypes.windll.shell32.SHGetFolderPathW(None,csidl,None,0,b)==0,'known folder unavailable');return Path(b.value)
    folders=[known(0x26),known(0x2a)];nsis=next((p/'NSIS'/'makensis.exe'for p in folders if ordinary(p/'NSIS'/'makensis.exe')and ancestry(p/'NSIS'/'makensis.exe')),None);seven=next((p/'7-Zip'/'7z.exe'for p in folders if ordinary(p/'7-Zip'/'7z.exe')and ancestry(p/'7-Zip'/'7z.exe')),None);name=shutil.which('go.exe');need(name and nsis and seven,'required preinstalled NSIS/7-Zip or setup-go compiler missing; no installation attempted');return Path(name).resolve(strict=True),nsis,nsis.parent,seven,Path(e['RUNNER_TEMP'])/'cut-windows-unsigned-experimental-build',e.get('GITHUB_SHA','')
def build_only(go,nsis,nsisdir,seven,out,commit,hosted):
    need(COMMIT.fullmatch(commit)and ancestry(out)and not os.path.lexists(out)and ordinary(out.parent,True),'exact commit and fresh ordinary output required');before,count=exact_source(REPO,commit);goroot,resources,pins=checked_tool_receipts(go,nsis,nsisdir,seven,hosted);source=BUILDER.source_inventory();shortcuts=preprocess_shortcuts(nsis,nsisdir,out.parent)
    run([sys.executable,'-B','-s',ROOT/'packaging'/'build_desktop.py','--target','windows-amd64','--go',go,'--out',out,'--makensis',nsis,'--nsis-dir',nsisdir,'--include-windows-experimental-shortcuts'],timeout=600);need(ordinary(out,True)and set(p.name for p in out.iterdir())=={PORTABLE,INSTALLER,'SHA256SUMS.txt'},'unexpected output path');portable=ordinary_file(out/PORTABLE,LIMIT);installer=ordinary_file(out/INSTALLER);sums=ordinary_file(out/'SHA256SUMS.txt',4096);hashes={p.name:{'bytes':p.stat().st_size,'sha256':digest(p)}for p in (portable,installer)};need(sums.read_text(encoding='utf-8')==''.join(hashes[n]['sha256']+'  '+n+'\n'for n in (PORTABLE,INSTALLER)),'package checksum manifest differs');data=verify_portable(portable,source,goroot);plugins=verify_installer(installer,seven,nsisdir,data,out.parent)
    need(exact_source(REPO,commit)==(before,count)and BUILDER.source_inventory()==source and {n:digest(p)for n,p in resources.items()}==pins and all(digest(out/n)==v['sha256']for n,v in hashes.items()),'source/tools/package changed');proof={'scope':'UNSIGNED EXPERIMENTAL build-only; no installed/native UI/signing/hardware/release certification','checkout':commit,'publicSourceManifestSHA256':before,'trackedSourceFiles':count,'host':'Windows hosted build-only'if hosted else 'Linux local cross-build rehearsal','go':GO_VERSION,'localToolSHA256':pins,'verifiedPayloadFiles':len(data),'verifiedNSISInternalResources':plugins,'files':hashes,'experimentalShortcutArgs':ARGS,'compileBranchShortcutCounts':shortcuts,'codecBinariesBundled':False,'installerExecuted':False,'uninstallerExecuted':False,'launcherExecuted':False,'hostExecuted':False,'signed':False}
    with(out/RECEIPT).open('x',encoding='utf-8',newline='\n')as f:json.dump(proof,f,sort_keys=True,indent=2);f.write('\n')
    print(json.dumps(proof,sort_keys=True),flush=True);print('PASS exact unsigned experimental Windows BUILD ONLY; ZIP and independent NSIS extraction verified; no generated executable run or installed.',flush=True)
def main():
    p=argparse.ArgumentParser();p.add_argument('--local-rehearsal',action='store_true')
    for n in ('go','nsis','nsisdir','seven','out'):p.add_argument('--'+n,type=Path)
    p.add_argument('--commit');a=p.parse_args()
    if a.local_rehearsal:
        need(sys.platform=='linux'and all((a.go,a.nsis,a.nsisdir,a.seven,a.out,a.commit)),'explicit preprovisioned Linux rehearsal files required');values=a.go,a.nsis,a.nsisdir,a.seven,a.out,a.commit
    else:need(not any((a.go,a.nsis,a.nsisdir,a.seven,a.out,a.commit)),'hosted mode accepts no tool/output overrides');values=hosted_paths()
    build_only(*values,hosted=not a.local_rehearsal)
if __name__=='__main__':
    try:main()
    except Exception as e:print('FAIL CLOSED experimental build: '+(str(e)if isinstance(e,Refusal)else type(e).__name__),file=sys.stderr);sys.exit(1)
