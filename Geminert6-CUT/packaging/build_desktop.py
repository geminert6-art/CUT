#!/usr/bin/env python3
"""Build development Windows installer/portable ZIP or unsigned macOS app ZIP.

Requires reviewed source and local Go compiler; separately installed FFmpeg
is intentionally not distributed. A cross-build is not a target-runtime pass.
"""
from __future__ import annotations
import argparse,hashlib,json,os,plistlib,re,shutil,stat,struct,subprocess,tempfile,zipfile
from pathlib import Path
ROOT=Path(__file__).resolve().parents[1]
SUITE=ROOT.parent/'Geminert6-Suite-Format'
TARGETS={'windows-amd64':('windows','amd64',0x8664),'macos-amd64':('darwin','amd64',0x01000007),'macos-arm64':('darwin','arm64',0x0100000c)}
STATIC={'.html','.js','.mjs','.css','.svg','.json','.png','.webp','.ico','.woff2'}
EXPERIMENTAL_ARGS=['--windows-trim-pilot','--windows-effects-pilot','--windows-linked-pilot']
NSIS_NOTICE_SHA256='d2b03d11801736ff4fda2a1e215a13c324dca7fd76eb948ae7d835000fe339d3'
EXPERIMENTAL_SCOPE='UNSIGNED EXPERIMENTAL Windows build-only candidate; no installed runtime certification'
EXPERIMENTAL_START='Geminert6 CUT — UNSIGNED EXPERIMENTAL Windows build-only candidate\n\nNot a released or certified installer. Default CUT remains unchanged. The optional Trim Pilot, Effects Room and Linked Edit Room shortcuts open distinct narrowly qualified experimental paths, not the ordinary editor. A clean standard non-elevated, non-administrator native Windows x64 account and the matching local pinned Gyan 7.1.1 archive, ffmpeg.exe and ffprobe.exe are required for the experimental rooms. No media tools are bundled. No hardware, UHD/240fps, long project, signing or installed UI claims. Keep the executable and UI directory together. Projects remain separately owned. Do not install on a valuable existing profile or distribute as a release before separate standard-user acceptance.\n\nExplicit launcher arguments:\n--windows-trim-pilot\n--windows-effects-pilot\n--windows-linked-pilot\n'

def sha(p:Path)->str:
    h=hashlib.sha256()
    with p.open('rb') as f:
        for x in iter(lambda:f.read(1<<20),b''):h.update(x)
    return h.hexdigest()

def regular(src:Path)->bool:return src.is_file() and not src.is_symlink()
# A small, explicit allowlist of production Go-embedded assets. A new
# embed pattern must be reviewed here; do not silently accept wildcards,
# arbitrary paths or linked files under a packaging root.
EMBED_HOUSE={f'uihost/{room}/{name}' for room,names in {
    'trimassets':('index.html','trim.js','trim.css'),
    'effectsassets':('index.html','trim.js','trim.css'),
    'linkedassets':('index.html','trim.js','trim.css'),
    'styledassets':('index.html','trim.js','trim.css'),
    'stoppedlab':('index.html','lab.js','lab.css'),
}.items() for name in names}
FONT_DIR='captions/raster/assets/'
FONT_NOTICES={
    'DejaVuSans.ttf':('LICENSE-DejaVu.txt','LICENSE-DejaVu-Sans-TTF.txt'),
    'DejaVuSans-Bold.ttf':('LICENSE-DejaVu.txt','LICENSE-DejaVu-Sans-TTF.txt'),
    'DejaVuSerif.ttf':('LICENSE-DejaVu.txt','LICENSE-DejaVu-Serif-Mono-TTF.txt'),
    'DejaVuSansMono.ttf':('LICENSE-DejaVu.txt','LICENSE-DejaVu-Serif-Mono-TTF.txt'),
}
FONT_NOTICE_NAMES={n for names in FONT_NOTICES.values() for n in names}
FONT_PIN_SHA256={
    'DejaVuSans-Bold.ttf':'a4c5bc453ca281d90ea079e596da7ae0dfeb5777497c29ec254e76d97ff6f890',
    'DejaVuSans.ttf':'57f73e11f51999432bf7ab22ce55b6f945d5eca1bf824404cfa9ec2e3718c84e',
    'DejaVuSansMono.ttf':'54bf827eb99404e8f430c330ad30f063334f637eba0109b6a18d4f566a8e9dd8',
    'DejaVuSerif.ttf':'8cb29f7db250ebb2551a6ce2c1e0bfd5a0eb520e9e233370db0493e82e1f36f7',
    'LICENSE-DejaVu-Sans-TTF.txt':'5fe93f9ee914fc7c4f0cfc73b7b0e972167f1b8f89ba57f9ad55d6013eb8a8ac',
    'LICENSE-DejaVu-Serif-Mono-TTF.txt':'69391f203c35b9b67b3ef4ebf4dc1cd69f4741c2d08fad8e5b7eecb6a950eaee',
    'LICENSE-DejaVu.txt':'63d3ba759d12804c5b31a9d5940d855c1820d1f5999e6b0872eb1c7ff045fbc9',
}

EMBED_ALLOW=EMBED_HOUSE|{FONT_DIR+n for n in set(FONT_NOTICES)|FONT_NOTICE_NAMES}
EMBED_TOKEN=re.compile(r'[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*')

def include_rel(rel):
    return not any(x.startswith('.') or x in ('node_modules','dist','out','evidence','__pycache__') for x in rel.parts)

def pinned_embed_path(base,rel):
    # No external, linked or non-regular file even when only an ancestor is
    # a symlink. Use the exact explicit path, not an implicit glob or lookup.
    if rel.is_absolute() or not include_rel(rel) or not rel.parts or '..' in rel.parts:
        raise RuntimeError('unqualified embedded source path')
    current=base
    for part in rel.parts:
        current=current/part
        if current.is_symlink():raise RuntimeError('linked embedded source refused: '+rel.as_posix())
    if not regular(current) or current.stat().st_size<=0:
        raise RuntimeError('missing or empty embedded source: '+rel.as_posix())
    return current

def source_embedding(base,prefix):
    embedded={}
    for go in sorted(base.rglob('*.go')):
        rel=go.relative_to(base)
        if not regular(go) or not include_rel(rel) or go.name.endswith('_test.go'):continue
        for line in go.read_text(encoding='utf-8').splitlines():
            line=line.strip()
            if not line.startswith('//go:embed'):continue
            if not line.startswith('//go:embed '):raise RuntimeError('unreviewed embed directive')
            patterns=line[len('//go:embed '):].split()
            if not patterns:raise RuntimeError('empty embed directive')
            for token in patterns:
                if not EMBED_TOKEN.fullmatch(token):raise RuntimeError('unreviewed embed pattern: '+token)
                target=rel.parent/Path(token)
                key=target.as_posix()
                if prefix!='CUT' or key not in EMBED_ALLOW:
                    raise RuntimeError('unreviewed embedded source: '+key)
                item=pinned_embed_path(base,target)
                if key.startswith(FONT_DIR):
                    expected=FONT_PIN_SHA256[key[len(FONT_DIR):]]
                    if sha(item)!=expected:raise RuntimeError('embedded font or notice digest differs: '+key)
                embedded[key]=item
    return dict(sorted(embedded.items()))

def font_notices(base,embedded):
    notices={}
    for key in embedded:
        if not key.startswith(FONT_DIR):continue
        font=key[len(FONT_DIR):]
        for name in FONT_NOTICES.get(font,()):
            item=pinned_embed_path(base,Path(FONT_DIR+name))
            if sha(item)!=FONT_PIN_SHA256[name]:raise RuntimeError('font notice digest differs: '+name)
            notices[name]=item
        if font in FONT_NOTICE_NAMES:
            notices[font]=pinned_embed_path(base,Path(FONT_DIR+font))
    return dict(sorted(notices.items()))

def source_inventory():
    inventory={}
    for prefix,base in [('CUT',ROOT),('Suite-Format',SUITE)]:
        for p in sorted(base.rglob('*')):
            if not regular(p):continue
            rel=p.relative_to(base)
            if not include_rel(rel):continue
            if p.suffix in ('.go','.mod','.sum','.work') or p.name in ('LICENSE','NOTICE') or (prefix=='CUT' and rel.parts[0]=='packaging' and (p.suffix in ('.py','.nsi') or rel.as_posix()=='packaging/NSIS-3.11-NOTICES.txt')) or (prefix=='CUT' and rel.parts[0]=='ui' and p.suffix in STATIC and not any('.test.' in x for x in rel.parts)):
                inventory[prefix+'/'+rel.as_posix()]=sha(p)
        embedded=source_embedding(base,prefix)
        for key,p in embedded.items():inventory[prefix+'/'+key]=sha(p)
        if prefix=='CUT':
            for name,p in font_notices(base,embedded).items():inventory[prefix+'/'+FONT_DIR+name]=sha(p)
    if not inventory or 'CUT/go.work' not in inventory or 'CUT/ui/index.html' not in inventory:raise RuntimeError('complete tested source and reviewed suite sibling required')
    return dict(sorted(inventory.items()))

def copy_font_notices(dest:Path):
    # The renderer embeds the original fonts. Ship their original notice
    # files verbatim, even when the license text is not embedded in Go.
    embedded=source_embedding(ROOT,'CUT')
    notices=font_notices(ROOT,embedded)
    font_names=sorted(key[len(FONT_DIR):] for key in embedded if key.startswith(FONT_DIR) and key[len(FONT_DIR):] in FONT_NOTICES)
    if not font_names:return
    target=dest/'licenses'/'captions'
    target.mkdir(parents=True,exist_ok=False)
    lines=['CUT third-party assets: bundled unmodified DejaVu caption faces.','Full original notice files are supplied below. Fonts are embedded in the caption renderer.','No FFmpeg or ffprobe binaries are distributed.', '', 'Embedded fonts:']
    for name in font_names:lines.append(f'{sha(embedded[FONT_DIR+name])}  {name}')
    lines+=['','Included notice files:']
    for name,p in notices.items():
        out=target/name
        shutil.copyfile(p,out)
        if sha(out)!=sha(p):raise RuntimeError('font notice copy changed')
        lines.append(f'{sha(out)}  licenses/captions/{name}')
    (dest/'THIRD-PARTY-NOTICES.txt').write_text('\n'.join(lines)+'\n',encoding='utf-8',newline='\n')

def copy_ui(dest:Path):
    count=0;root=ROOT/'ui'
    for p in sorted(root.rglob('*')):
        if p.is_dir():continue
        rel=p.relative_to(root)
        if not regular(p) or p.suffix not in STATIC or any(x.startswith('.') or x in ('node_modules','dist','out','evidence','tests') or '.test.' in x or '.spec.' in x for x in rel.parts):continue
        target=dest/rel;target.parent.mkdir(parents=True,exist_ok=True);shutil.copyfile(p,target);count+=1
    if count<5 or not (dest/'index.html').is_file() or not (dest/'app.js').is_file():raise RuntimeError('real editor UI required')

def archcheck(path:Path,osname,machine):
    b=path.read_bytes()
    if osname=='windows':
        if len(b)<96 or b[:2]!=b'MZ':raise RuntimeError('not a PE binary')
        offset=struct.unpack_from('<I',b,60)[0]
        if b[offset:offset+4]!=b'PE\0\0' or struct.unpack_from('<H',b,offset+4)[0]!=machine:raise RuntimeError('PE architecture mismatch')
    elif len(b)<32 or b[:4]!=b'\xcf\xfa\xed\xfe' or struct.unpack_from('<I',b,4)[0]!=machine:raise RuntimeError('Mach-O architecture mismatch')

def run(args,env=None):subprocess.run([str(x) for x in args],cwd=ROOT,env=env,check=True,timeout=600)

def payload_manifest(dest:Path):return {p.relative_to(dest).as_posix():{'bytes':p.stat().st_size,'sha256':sha(p)} for p in sorted(dest.rglob('*')) if regular(p)}

def zip_tree(tree:Path,archive:Path):
    with zipfile.ZipFile(archive,'x',compression=zipfile.ZIP_DEFLATED,compresslevel=9) as z:
        for p in sorted(tree.rglob('*')):
            if p.is_dir():continue
            if not regular(p):raise RuntimeError('unexpected packaged link or file')
            rel=p.relative_to(tree).as_posix();i=zipfile.ZipInfo(rel,(1980,1,1,0,0,0));i.create_system=3;i.external_attr=(stat.S_IFREG|stat.S_IMODE(p.stat().st_mode))<<16;i.compress_type=zipfile.ZIP_DEFLATED;z.writestr(i,p.read_bytes(),compresslevel=9)
    with zipfile.ZipFile(archive) as z:
        if z.testzip() is not None:raise RuntimeError('archive CRC error')
        expected=payload_manifest(tree)
        if set(z.namelist())!=set(expected):raise RuntimeError('archive contents mismatch')
        for n,v in expected.items():
            if hashlib.sha256(z.read(n)).hexdigest()!=v['sha256']:raise RuntimeError('archive digest changed')

def nsis_lists(payload:Path,install:Path,remove:Path):
    # Generate explicit owned-file entries, not an unrestricted recursive uninstall.
    entries=[];deletions=[];dirs=set()
    for p in sorted(payload.rglob('*')):
        if not regular(p):continue
        rel=p.relative_to(payload);part=rel.as_posix();absolute=str(p.resolve())
        if not re.fullmatch(r'[A-Za-z0-9_./ -]+',part) or any(c in absolute for c in ('"','$','\n','\r')):raise RuntimeError('unsupported staged filename')
        folder='$INSTDIR' if rel.parent==Path('.') else '$INSTDIR\\'+str(rel.parent).replace('/','\\')
        entries+=['SetOutPath "'+folder+'"','File "'+absolute+'"']
        if part not in ('CUT.exe','cutdesk.exe'):
            deletions.append('Delete "$INSTDIR\\'+part.replace('/','\\')+'"')
        for d in rel.parents:
            if d!=Path('.'):dirs.add(d)
    for d in sorted(dirs,key=lambda x:len(x.parts),reverse=True):deletions.append('RMDir "$INSTDIR\\'+str(d).replace('/','\\')+'"')
    install.write_text('\n'.join(entries)+'\n');remove.write_text('\n'.join(deletions)+'\n')

def main():
    ap=argparse.ArgumentParser();ap.add_argument('--target',choices=TARGETS,required=True);ap.add_argument('--go',type=Path,required=True);ap.add_argument('--out',type=Path,required=True);ap.add_argument('--makensis',type=Path);ap.add_argument('--nsis-dir',type=Path);modes=ap.add_mutually_exclusive_group();modes.add_argument('--include-windows-trim-shortcut',action='store_true',help='private Windows x64 native qualification installer only');modes.add_argument('--include-windows-experimental-shortcuts',action='store_true',help='explicit unsigned experimental Windows build-only qualification installer');a=ap.parse_args()
    if (a.include_windows_trim_shortcut or a.include_windows_experimental_shortcuts) and (a.target!='windows-amd64' or not a.makensis):ap.error('separate experimental shortcuts require an explicit Windows x64 installer build')
    a.out=a.out.resolve();go=a.go.resolve(strict=True)
    if a.out.exists() or not a.out.parent.is_dir():raise RuntimeError('choose new output directory under existing parent')
    osname,arch,machine=TARGETS[a.target];env={**os.environ,'GOTOOLCHAIN':'local','GOWORK':str(ROOT/'go.work'),'GOPROXY':'off','GOENV':'off','GOOS':osname,'GOARCH':arch,'CGO_ENABLED':'0'}
    for name in ('GOFLAGS','GOROOT','GOAMD64','GOARM64'):env.pop(name,None)
    version=subprocess.check_output([str(go),'env','GOVERSION'],cwd=ROOT,env=env,text=True).strip()
    goroot=Path(subprocess.check_output([str(go),'env','GOROOT'],cwd=ROOT,env=env,text=True).strip())
    before=source_inventory()
    with tempfile.TemporaryDirectory(prefix='cut-desktop-stage-',dir=a.out.parent) as td:
        stage=Path(td);tree=stage/'tree';tree.mkdir();payload=tree/'CUT' if osname=='windows' else tree/'CUT.app'/'Contents'/'MacOS';payload.mkdir(parents=True)
        launch=payload/('CUT.exe' if osname=='windows' else 'CUT');host=payload/('cutdesk.exe' if osname=='windows' else 'cutdesk')
        for path,pkg in ((host,'./uihost'),(launch,'./cmd/cut-launcher')):
            flags=['build','-buildvcs=false','-trimpath','-mod=readonly','-o',path]
            if path==launch and osname=='windows':flags.append('-ldflags=-H=windowsgui')
            run([go,*flags,pkg],env);archcheck(path,osname,machine);path.chmod(0o755)
        copy_ui(payload/'ui')
        shutil.copyfile(ROOT/'LICENSE',payload/'LICENSE.txt');shutil.copyfile(ROOT/'NOTICE',payload/'NOTICE.txt');shutil.copyfile(SUITE/'LICENSE',payload/'Suite-Format-LICENSE.txt');shutil.copyfile(goroot/'LICENSE',payload/'Go-LICENSE.txt');shutil.copyfile(goroot/'PATENTS',payload/'Go-PATENTS.txt')
        copy_font_notices(payload)
        (payload/'START-HERE.txt').write_text('Geminert6 CUT — unsigned development build\n\nInstall FFmpeg and ffprobe separately; no binaries or codecs are bundled. Keep the executable and UI directory together. Start CUT. Projects remain in your local application support directory, separate from this app. Use Quit CUT in the editor when closing it. The packaging process only proves cross-compilation; it does not certify native operation or signing.\n')
        if a.include_windows_experimental_shortcuts:
            (payload/'START-HERE.txt').write_text(EXPERIMENTAL_START,encoding='utf-8',newline='\n')
            nsis_notice=pinned_embed_path(ROOT,Path('packaging/NSIS-3.11-NOTICES.txt'))
            if sha(nsis_notice)!=NSIS_NOTICE_SHA256:raise RuntimeError('reviewed NSIS license notice changed')
            shutil.copyfile(nsis_notice,payload/'NSIS-3.11-NOTICES.txt')
        if osname=='darwin':
            (payload.parent/'Info.plist').write_bytes(plistlib.dumps({'CFBundleName':'CUT','CFBundleDisplayName':'CUT Development','CFBundleIdentifier':'art.geminert6.cut.development','CFBundleVersion':'1','CFBundleShortVersionString':'0.1.0','CFBundlePackageType':'APPL','CFBundleExecutable':'CUT','LSMinimumSystemVersion':'12.0','NSHighResolutionCapable':True}))
        if source_inventory()!=before:raise RuntimeError('source changed during build; freeze and retry')
        manifest={'scope':'unsigned development source cross-build; target runtime not verified','target':a.target,'go':version,'source':before,'payload':payload_manifest(tree),'externalDependencies':['FFmpeg','FFprobe','local browser'],'codecBinariesBundled':False}
        label='development'
        if a.include_windows_experimental_shortcuts:
            label='UNSIGNED-EXPERIMENTAL';manifest['scope']=EXPERIMENTAL_SCOPE;manifest['experimentalShortcutArgs']=EXPERIMENTAL_ARGS
        (payload/'BUILD-MANIFEST.json').write_text(json.dumps(manifest,sort_keys=True,indent=2)+'\n')
        archive=stage/f'CUT-{a.target}-{label}.zip';zip_tree(tree,archive);outputs=[archive]
        if osname=='windows' and a.makensis:
            if not a.nsis_dir:raise RuntimeError('explicit NSIS directory required')
            ins,rem=stage/'install.nsh',stage/'remove.nsh';nsis_lists(payload,ins,rem);exe=stage/f'CUT-windows-amd64-{label}-setup.exe';nenv={**os.environ,'NSISDIR':str(a.nsis_dir.resolve(strict=True))}
            extra=(['-NOCONFIG','-DCUT_ENABLE_WINDOWS_EXPERIMENTAL_ROOMS'] if a.include_windows_experimental_shortcuts else ['-DCUT_ENABLE_WINDOWS_TRIM_PILOT'] if a.include_windows_trim_shortcut else [])
            run([a.makensis.resolve(strict=True),'-V2',*extra,f'-DRESULT={exe}',f'-DINSTALL_LIST={ins}',f'-DREMOVE_LIST={rem}',ROOT/'packaging/installer.nsi'],nenv)
            if not regular(exe) or exe.read_bytes()[:2]!=b'MZ':raise RuntimeError('NSIS failed to produce Windows installer')
            outputs.append(exe)
        a.out.mkdir();sums=[]
        for p in outputs:
            sums.append(sha(p)+'  '+p.name);shutil.move(p,a.out/p.name)
        (a.out/'SHA256SUMS.txt').write_text('\n'.join(sums)+'\n');print('\n'.join(sums));print('Development packages built; native runtime, signing and release approval remain independent.')
if __name__=='__main__':main()
