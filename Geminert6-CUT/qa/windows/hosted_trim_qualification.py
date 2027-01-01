"""Owner-dispatched, disposable GitHub-hosted standard-token Windows QA only.

Never creates an account, elevates/impersonates a token, weakens an ACL, installs
on a developer's PC, republishes binaries, or removes existing project data.
A normal elevated hosted image refuses before media/installer provisioning.
"""
import argparse
import ctypes
import hashlib
import json
import os
import platform
import re
import shutil
import subprocess
import sys
import urllib.parse
import urllib.request
import zipfile
from pathlib import Path

from installed_trim_inventory import ancestry, ordinary, digest

CUT=Path(__file__).resolve().parents[2]
REPO=CUT.parent
OWNER="geminert6-art"
FFMPEG_SHA="d760e1b3574402ed18b4865851f87d87e73965a982e6453212df8621fed1c508"
HEX=re.compile(r"[a-f0-9]{64}\Z")
PYTHON_WHEELS=(("playwright","1.62.0","py3-none-win_amd64"),
               ("greenlet","3.5.5",None),
               ("pyee","13.0.1","py3-none-any"),
               ("typing-extensions","4.16.0","py3-none-any"))

class Refusal(Exception):pass
def check(v,msg):
    if not v:raise Refusal(msg)
def collect(args,timeout=60,cwd=REPO,env=None):
    return subprocess.run([str(x)for x in args],cwd=cwd,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=timeout,check=False)
def exact_source(root,expected_commit,tracked=None):
    if tracked is None:
        rev=collect(["git","rev-parse","HEAD"],cwd=root)
        check(rev.returncode==0 and rev.stdout.decode().strip()==expected_commit,"checkout is not the dispatched SHA")
        entries=collect(["git","ls-files","-z"],cwd=root)
        check(entries.returncode==0,"tracked source inventory unavailable")
        tracked=set(entries.stdout.decode("utf-8").split("\0"))-{""}
        status=collect(["git","status","--porcelain","--untracked-files=all","--ignored"],cwd=root)
        check(status.returncode==0 and not status.stdout.strip(),"checkout has changed or unexpected files")
    manifest=root/"PUBLIC-SOURCE-SHA256SUMS.txt"
    check(ordinary(manifest) and manifest.stat().st_size<1<<20,"source manifest unavailable")
    data={}
    for line in manifest.read_text(encoding="utf-8").splitlines():
        fields=line.split("  ",1)
        check(len(fields)==2 and HEX.fullmatch(fields[0]) and fields[1] not in data,"ambiguous source manifest")
        sha,name=fields
        check(name!="PUBLIC-SOURCE-SHA256SUMS.txt" and not Path(name).is_absolute() and all(x not in ("",".","..")for x in name.split("/")) and not any(c in name for c in "\\:\r\n"),"unexpected source inventory path")
        data[name]=sha
    check(set(data)==tracked-{"PUBLIC-SOURCE-SHA256SUMS.txt"},"incomplete exact tracked source manifest")
    for name,sha in data.items():
        p=root/name
        check(ancestry(p) and ordinary(p) and digest(p)==sha,"tracked source bytes differ")
    return digest(manifest),len(data)
def standard_preflight():
    check(os.environ.get("GITHUB_ACTIONS")=="true" and os.environ.get("RUNNER_ENVIRONMENT")=="github-hosted" and os.environ.get("RUNNER_OS")=="Windows" and os.environ.get("RUNNER_ARCH")=="X64","requires a standard disposable GitHub-hosted Windows x64 runner")
    check(os.environ.get("GITHUB_EVENT_NAME")=="workflow_dispatch" and os.environ.get("GITHUB_REPOSITORY")==OWNER+"/CUT" and os.environ.get("GITHUB_REPOSITORY_OWNER")==OWNER and os.environ.get("GITHUB_ACTOR")==OWNER and os.environ.get("GITHUB_TRIGGERING_ACTOR")==OWNER,"requires the repository owner's manual public dispatch")
    event=Path(os.environ["GITHUB_EVENT_PATH"])
    check(ordinary(event) and event.stat().st_size<4<<20 and json.loads(event.read_text(encoding="utf-8"))["repository"]["private"] is False,"private or unknown workflow repository refused")
    check(sys.platform=="win32" and platform.machine().lower()in ("amd64","x86_64") and sys.implementation.name=="cpython" and (3,11)<=sys.version_info[:2]<=(3,13),"native x64 CPython 3.11–3.13 required")
    k=ctypes.WinDLL("kernel32",use_last_error=True);a=ctypes.WinDLL("advapi32",use_last_error=True)
    proc=k.GetCurrentProcess;proc.restype=ctypes.c_void_p
    wow=k.IsWow64Process2;wow.argtypes=(ctypes.c_void_p,ctypes.POINTER(ctypes.c_uint16),ctypes.POINTER(ctypes.c_uint16));wow.restype=ctypes.c_int
    m,n=ctypes.c_uint16(),ctypes.c_uint16()
    check(wow(proc(),ctypes.byref(m),ctypes.byref(n)) and m.value==0 and n.value==0x8664,"emulated Windows execution is not qualified")
    op=a.OpenProcessToken;op.argtypes=(ctypes.c_void_p,ctypes.c_uint32,ctypes.POINTER(ctypes.c_void_p));op.restype=ctypes.c_int
    info=a.GetTokenInformation;info.argtypes=(ctypes.c_void_p,ctypes.c_int,ctypes.c_void_p,ctypes.c_uint32,ctypes.POINTER(ctypes.c_uint32));info.restype=ctypes.c_int
    close=k.CloseHandle;close.argtypes=(ctypes.c_void_p,);close.restype=ctypes.c_int
    token=ctypes.c_void_p();check(op(proc(),0x8,ctypes.byref(token)),"cannot verify current Windows token")
    try:
        elevated,size=ctypes.c_uint32(),ctypes.c_uint32()
        check(info(token,20,ctypes.byref(elevated),ctypes.sizeof(elevated),ctypes.byref(size)) and size.value==ctypes.sizeof(elevated) and elevated.value==0 and not ctypes.windll.shell32.IsUserAnAdmin(),"hosted runner is elevated or standard token unavailable; stopping before provisioning. Use the separately approved standard disposable Windows VM recipe.")
    finally:close(token)
    def known(id):
        b=ctypes.create_unicode_buffer(260);r=ctypes.windll.shell32.SHGetFolderPathW(None,id,None,0,b)
        check(r==0,"Windows known folder unavailable");return Path(b.value)
    local=known(0x1c);check(ancestry(local) and ordinary(local,True),"ordinary OS LocalAppData unavailable")
    r0=local/"Geminert6"/"CUT"/"projects";pilot=local/"Geminert6-CUT-Windows-Trim-Pilot-v1";installed=local/"Programs"/"Geminert6"/"CUT-dev"
    check(not any(os.path.lexists(p)for p in (r0,pilot,installed)),"existing installed or project data; use a fresh disposable profile")
    rid=os.environ.get("GITHUB_RUN_ID","");attempt=os.environ.get("GITHUB_RUN_ATTEMPT","")
    check(rid.isdecimal() and attempt.isdecimal() and len(rid)<30 and len(attempt)<8,"unexpected workflow identity")
    work=local/("Geminert6-CUT-Trim-Qualification-"+rid+"-"+attempt)
    check(not os.path.lexists(work),"qualification staging already exists")
    folders=[]
    for id in (0x2a,0x26):
        try:folders.append(known(id))
        except Refusal:pass
    nsis=next((x/"NSIS"/"makensis.exe"for x in folders if ordinary(x/"NSIS"/"makensis.exe") and ancestry(x/"NSIS"/"makensis.exe")),None)
    edge=next((x/"Microsoft"/"Edge"/"Application"/"msedge.exe" for x in folders if ordinary(x/"Microsoft"/"Edge"/"Application"/"msedge.exe") and ancestry(x/"Microsoft"/"Edge"/"Application"/"msedge.exe")),None)
    check(nsis is not None and edge is not None,"approved installed NSIS and OS-resolved Edge required; no browser or system package bootstrap")
    v=collect([nsis,"/VERSION"],cwd=nsis.parent);check(v.returncode==0 and v.stdout.strip()==b"v3.11","reviewed NSIS 3.11 not installed")
    sha=os.environ.get("GITHUB_SHA","")
    check(re.fullmatch(r"[a-f0-9]{40}",sha),"unexpected dispatched revision")
    source_sha,count=exact_source(REPO,sha)
    print("PASS hosted standard-token/source preflight: exact commit "+sha+", "+str(count)+" tracked files, source manifest "+source_sha,flush=True)
    return work,nsis,edge,sha,source_sha
def allowed(url,hosts):
    u=urllib.parse.urlsplit(url)
    return u.scheme=="https" and u.hostname in hosts and u.port in (None,443) and not u.username and not u.password and not u.fragment
def get_url(url,hosts):
    check(allowed(url,hosts),"unexpected publisher URL")
    class SafeRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self,req,fp,code,msg,headers,newurl):
            check(allowed(newurl,hosts),"unexpected publisher redirect")
            return super().redirect_request(req,fp,code,msg,headers,newurl)
    opener=urllib.request.build_opener(SafeRedirect)
    return opener.open(urllib.request.Request(url,headers={"User-Agent":"CUT qualification (pinned public dependencies)"}),timeout=90)
def stream_download(url,hosts,path,maximum,expected,size=None):
    check(HEX.fullmatch(expected),"publisher hash unavailable")
    h=hashlib.sha256();written=0
    with get_url(url,hosts) as src,path.open("xb") as dst:
        for block in iter(lambda:src.read(1<<20),b""):
            written+=len(block);check(written<=maximum,"publisher download exceeds bound");h.update(block);dst.write(block)
    check(written>0 and (size is None or written==size) and h.hexdigest()==expected,"publisher digest or length differs")
def wheel_spec(data,name,version,tag):
    check(data["info"]["name"].lower().replace("_","-")==name and data["info"]["version"]==version,"unexpected package metadata")
    files=[f for f in data["urls"] if f.get("packagetype")=="bdist_wheel" and not f.get("yanked") and f["filename"].endswith("-"+tag+".whl")]
    check(len(files)==1,"exact reviewed-version Windows wheel unavailable")
    f=files[0];filename=f["filename"];url=f["url"];sha=f["digests"]["sha256"];size=f["size"]
    check(re.fullmatch(r"[A-Za-z0-9_.-]+\.whl",filename) and filename.startswith(name.replace("-","_")+"-"+version+"-") and allowed(url,{"files.pythonhosted.org"}) and urllib.parse.urlsplit(url).path.endswith("/"+filename) and HEX.fullmatch(sha) and type(size) is int and 0<size<=100<<20,"invalid official wheel receipt")
    return filename,url,sha,size
def provision_browser_qa(work):
    # Test-only pinned releases, official index metadata SHA-256 verified
    # before an offline, no-source-build installation into a new target.
    # The installed Microsoft Edge is used; no Playwright browser download.
    wheel_dir=work/"wheels";wheel_dir.mkdir()
    target=work/"qa-python";target.mkdir()
    requirements=[];wheel_receipts={}
    cp="cp"+str(sys.version_info.major)+str(sys.version_info.minor)
    for name,version,tag in PYTHON_WHEELS:
        if tag is None:tag=cp+"-"+cp+"-win_amd64"
        with get_url("https://pypi.org/pypi/"+name+"/"+version+"/json",{"pypi.org"})as response:
            raw=response.read((2<<20)+1);check(len(raw)<=2<<20,"package metadata exceeds bound")
        filename,url,sha,size=wheel_spec(json.loads(raw),name,version,tag)
        stream_download(url,{"files.pythonhosted.org"},wheel_dir/filename,100<<20,sha,size)
        requirements.append(name+"=="+version+" --hash=sha256:"+sha)
        wheel_receipts[name]={"version":version,"wheelSHA256":sha}
    req=work/"qa-requirements.txt";req.write_text("\n".join(requirements)+"\n",encoding="utf-8")
    proc=collect([sys.executable,"-m","pip","--isolated","--disable-pip-version-check","--no-input","install","--no-index","--no-deps","--only-binary=:all:","--require-hashes","--find-links",wheel_dir,"--target",target,"-r",req],cwd=work,timeout=240)
    check(proc.returncode==0,"offline pinned QA Python package installation failed")
    env={**os.environ,"PYTHONPATH":str(target),"PYTHONNOUSERSITE":"1","PYTHONDONTWRITEBYTECODE":"1"}
    code="import importlib.metadata as m;from playwright.sync_api import sync_playwright;assert all(m.version(n)==v for n,v in "+repr([(n,v)for n,v,_ in PYTHON_WHEELS])+")"
    check(collect([sys.executable,"-s","-c",code],cwd=work,env=env).returncode==0,"pinned QA Python import/version gate failed")
    print("Provisioned official test-only Python wheels (version and verified publisher metadata SHA-256): "+json.dumps(wheel_receipts,sort_keys=True),flush=True)
    return env
def provision_media(work):
    archive=work/"ffmpeg-7.1.1-full_build.zip";bin_dir=work/"media-bin";bin_dir.mkdir()
    url="https://github.com/GyanD/codexffmpeg/releases/download/7.1.1/ffmpeg-7.1.1-full_build.zip"
    stream_download(url,{"github.com","release-assets.githubusercontent.com","objects.githubusercontent.com"},archive,512<<20,FFMPEG_SHA)
    with zipfile.ZipFile(archive) as z:
        for name in ("ffmpeg.exe","ffprobe.exe"):
            member=z.getinfo("ffmpeg-7.1.1-full_build/bin/"+name)
            check(0<member.file_size<=512<<20,"unexpected pinned media member")
            with z.open(member) as src,(bin_dir/name).open("xb")as dst:shutil.copyfileobj(src,dst,1<<20)
    return archive,bin_dir/"ffmpeg.exe",bin_dir/"ffprobe.exe"
def build_and_qualify(work,nsis,edge,commit,source_sha):
    go_name=shutil.which("go.exe");check(go_name is not None,"reviewed Go toolchain setup missing")
    go=Path(go_name).resolve(strict=True);check(ordinary(go) and ancestry(go),"ordinary Go executable required")
    v=collect([go,"env","GOVERSION"]);check(v.returncode==0 and v.stdout.strip()==b"go1.27.5","reviewed Go 1.27.5 required")
    nsis_sha=digest(nsis);edge_sha=digest(edge)
    work.mkdir(exist_ok=False)
    env=provision_browser_qa(work)
    archive,ff,fp=provision_media(work)
    out=work/"exact-build"
    b=collect([sys.executable,CUT/"packaging"/"build_desktop.py","--target","windows-amd64","--go",go,"--out",out,"--makensis",nsis,"--nsis-dir",nsis.parent,"--include-windows-trim-shortcut"],cwd=CUT,timeout=600)
    check(b.returncode==0,"fresh reviewed source installer packaging failed")
    portable=out/"CUT-windows-amd64-development.zip";installer=out/"CUT-windows-amd64-development-setup.exe"
    pins={portable.name:digest(portable),installer.name:digest(installer)}
    actual=dict((name,sha)for sha,name in (l.split("  ",1)for l in (out/"SHA256SUMS.txt").read_text(encoding="utf-8").splitlines()))
    check(actual==pins and digest(nsis)==nsis_sha and exact_source(REPO,commit)[0]==source_sha,"build-output provenance or source changed")
    print("Fresh private build pins: "+json.dumps({"commit":commit,"sourceManifestSHA256":source_sha,"nsis311SHA256":nsis_sha,"edgeSHA256":edge_sha,"portableSHA256":pins[portable.name],"installerSHA256":pins[installer.name]},sort_keys=True),flush=True)
    # Only the just-built exact installer, silently in this fresh standard
    # hosted account. RequestExecutionLevel=user in the reviewed NSIS source.
    check(digest(installer)==pins[installer.name] and collect([installer,"/S"],cwd=work,timeout=180).returncode==0,"private per-user qualification installation failed")
    # Installed-host QA independently compares installed files with the
    # same approved archive, source inventory, signed Edge and exact pins.
    check(exact_source(REPO,commit)[0]==source_sha,"source changed after install")
    result=collect([sys.executable,"-s",CUT/"qa"/"windows"/"qualify_installed_trim.py","--disposable-account","--archive",archive,"--ffmpeg",ff,"--ffprobe",fp,"--browser",edge,"--edge-sha256",edge_sha,"--build-archive",portable,"--build-archive-sha256",pins[portable.name],"--installer",installer,"--installer-sha256",pins[installer.name]],cwd=CUT,env=env,timeout=600)
    # Qualification script prints only sanitized receipt/errors. Do not echo
    # raw subprocess stderr or browser traces.
    if result.returncode!=0:
        trace=[line for line in result.stderr.decode("utf-8",errors="replace").splitlines() if re.fullmatch(r"FAIL installed trim: [A-Za-z0-9 .,;:_()-]{1,240}",line)]
        if len(trace)==1:print(trace[0],file=sys.stderr,flush=True)
        raise Refusal("installed-host qualification refused or failed; no native UI/release claim")
    lines=result.stdout.decode("utf-8").splitlines()
    prefix="PASS installed Windows x64 trim HOST only:"
    receipts=[json.loads(line)for line in lines if line.startswith("{")]
    with zipfile.ZipFile(portable)as z:payload=json.loads(z.read("CUT/BUILD-MANIFEST.json"))["payload"]
    check(len(receipts)==1 and receipts[0]=={"verifiedPayloadFiles":len(payload),"buildArchiveSHA256":pins[portable.name],"installerSHA256":pins[installer.name],"hostSHA256":payload["CUT/cutdesk.exe"]["sha256"],"launcherSHA256":payload["CUT/CUT.exe"]["sha256"],"generatedUninstallerExecuted":False},"installed-host inventory receipt missing or mismatched")
    check(sum(l.startswith(prefix)for l in lines)==1 and sum(l.startswith("Live neighboring loopback origin:")for l in lines)==2 and sum(l.startswith("New host/browser session:")for l in lines)==1,"missing installed-host/session/cold reopen terminal receipt")
    print(json.dumps(receipts[0],sort_keys=True),flush=True)
    for line in lines:
        if line.startswith((prefix,"Live neighboring loopback origin:","New host/browser session:")):print(line,flush=True)
    print("PASS exact installed-host gate only; no launcher, Start Menu click, signing, distribution or physical-device certification. No artifact uploaded.",flush=True)
def main():
    ap=argparse.ArgumentParser();ap.add_argument("--preflight",action="store_true");args=ap.parse_args()
    values=standard_preflight()
    if not args.preflight:build_and_qualify(*values)
if __name__=="__main__":
    try:main()
    except Refusal as e:
        print("FAIL CLOSED hosted trim: "+str(e),file=sys.stderr);sys.exit(1)
    except Exception as e:
        print("FAIL CLOSED hosted trim: "+type(e).__name__+" (local details omitted)",file=sys.stderr);sys.exit(1)
