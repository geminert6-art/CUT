#!/usr/bin/env python3
"""Pinned official CUT Android CI tools, extracted only in an empty private root.

Run only from the reviewed public hosted-runner recipe. --check-lock performs
static validation without network access. No sdkmanager updater or credentials.
"""
from __future__ import annotations
import argparse
import hashlib
import json
import os
import pathlib
import platform
import re
import shutil
import subprocess
import sys
import tempfile

HERE=pathlib.Path(__file__).resolve().parent
LOCK=HERE/"pins.json"
EXPECTED={
    "go":("go","tgz"),
    "jdk":("jdk","tgz"),
    "android-platform":("android-sdk/platforms/android-36","zip"),
    "android-build-tools":("android-sdk/build-tools/36.0.0","zip"),
    "android-platform-tools":("android-sdk/platform-tools","zip"),
    "android-ndk":("android-sdk/ndk/28.2.13676358","zip"),
    "android-emulator":("android-sdk/emulator","zip"),
    "android-api34-image":("android-sdk/system-images/android-34/default/x86_64","zip"),
}


def require(ok, message):
    if not ok: raise RuntimeError(message)


def read_lock():
    b=LOCK.read_bytes();v=json.loads(b)
    require(v["schema"]==1 and v["platform"]=="linux/amd64","invalid toolchain lock scope")
    require(v["goVersion"]=="go1.27.5" and v["jdkVersion"]=="21.0.13.1" and
            v["xMobile"]=="v0.0.0-20261210021432-8278c22f72ca","unexpected build tool pin")
    require(len(v["archives"])==len(EXPECTED),"unexpected pinned tool count")
    seen=set()
    for a in v["archives"]:
        name=a["name"]
        require(name not in seen and name in EXPECTED,"unexpected or duplicate tool")
        seen.add(name)
        require((a["dest"],a["format"])==EXPECTED[name],"unexpected install target/layout")
        require(re.fullmatch(r"[A-Za-z0-9._+-]+",a["file"]) is not None,"invalid archive name")
        require(re.fullmatch(r"[a-f0-9]{64}",a["sha256"]) is not None and type(a["bytes"]) is int and 0<a["bytes"]<=2<<30,"invalid SHA/size")
        require(a["url"].startswith(("https://dl.google.com/android/repository/","https://dl.google.com/go/","https://github.com/adoptium/temurin21-binaries/releases/download/")),"not an approved official download origin")
        if name.startswith("android-"):require(re.fullmatch(r"[a-f0-9]{40}",a.get("googleSha1","")) is not None,"missing Google SHA1 check")
    return v,hashlib.sha256(b).hexdigest()


def digest(path, alg):
    h=hashlib.new(alg)
    with path.open("rb") as f:
        for chunk in iter(lambda:f.read(1<<20),b""):h.update(chunk)
    return h.hexdigest()


def command(args, *, env=None, cwd=None, timeout=900, capture=False):
    result=subprocess.run(args,stdout=subprocess.PIPE if capture else subprocess.DEVNULL,stderr=subprocess.PIPE if capture else subprocess.DEVNULL,env=env,cwd=cwd,timeout=timeout,check=False,text=True)
    require(result.returncode==0,"pinned tool operation failed: "+pathlib.Path(args[0]).name)
    return (result.stdout or "")+(result.stderr or "") if capture else ""


def install(a, root):
    dest=root/a["dest"]
    require(not dest.exists() and not dest.is_symlink(),"existing unmanaged tool destination")
    dest.parent.mkdir(parents=True,exist_ok=True)
    # The entire archive must match reviewed bytes and digests before extract.
    with tempfile.TemporaryDirectory(prefix="download-",dir=root) as td:
        td=pathlib.Path(td); p=td/a["file"]; extract=td/"extract";extract.mkdir()
        command(["curl","-fLsS","--retry","2","--max-time","900","--proto","=https","--proto-redir","=https",a["url"],"-o",str(p)],timeout=960)
        require(p.stat().st_size==a["bytes"] and digest(p,"sha256")==a["sha256"],"pinned download size/SHA256 mismatch: "+a["name"])
        if "googleSha1" in a:require(digest(p,"sha1")==a["googleSha1"],"Google SHA1 mismatch: "+a["name"])
        if a["format"]=="tgz":command(["tar","-xzf",str(p),"-C",str(extract)])
        else:command(["unzip","-q",str(p),"-d",str(extract)])
        roots=[x for x in extract.iterdir() if x.name!="__MACOSX"]
        require(len(roots)==1 and roots[0].is_dir() and not roots[0].is_symlink(),"unexpected verified archive layout: "+a["name"])
        roots[0].rename(dest)
    # Download archive and temp extraction dir are removed only in our own root.
    print("Pinned archive installed:",a["name"],flush=True)


def hosted_guard():
    return (os.environ.get("GITHUB_ACTIONS")=="true" and
            os.environ.get("RUNNER_ENVIRONMENT")=="github-hosted" and
            os.environ.get("GITHUB_REPOSITORY","").lower()=="geminert6-art/cut" and
            os.environ.get("CUT_CI_PUBLIC")=="true" and
            os.environ.get("GITHUB_ACTOR")==os.environ.get("GITHUB_REPOSITORY_OWNER") and
            bool(os.environ.get("GITHUB_ACTOR")) and
            platform.system()=="Linux" and platform.machine()=="x86_64")


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--check-lock",action="store_true")
    p.add_argument("--root",type=pathlib.Path);p.add_argument("--report",type=pathlib.Path)
    args=p.parse_args()
    lock,locksha=read_lock()
    if args.check_lock:
        print("Static toolchain lock PASS:",locksha);return
    require(hosted_guard(),"refusing provisioning outside authorized public GitHub-hosted x86_64 CUT job")
    require(args.root is not None and args.report is not None,"explicit private tool/report locations required")
    root=args.root.resolve()
    require(not root.exists() and not args.root.is_symlink(),"tool root must be fresh")
    root.mkdir(mode=0o700)
    for a in lock["archives"]:install(a,root)
    sdk=root/"android-sdk";jdk=root/"jdk";go=root/"go/bin/go"
    require(lock["goVersion"] in command([str(go),"version"],capture=True,timeout=30),"actual Go version mismatch")
    require('version "'+lock["jdkVersion"]+'"' in command([str(jdk/"bin/java"),"-version"],capture=True,timeout=30),"actual JDK version mismatch")
    for rel,prop in [
        ("platforms/android-36/source.properties",r"^AndroidVersion.ApiLevel\s*=\s*36\s*$"),
        ("build-tools/36.0.0/source.properties",r"^Pkg.Revision\s*=\s*36\.0\.0\s*$"),
        ("platform-tools/source.properties",r"^Pkg.Revision\s*=\s*37\.0\.4\s*$"),
        ("ndk/28.2.13676358/source.properties",r"^Pkg.Revision\s*=\s*28\.2\.13676358\s*$"),
        ("system-images/android-34/default/x86_64/source.properties",r"^Pkg.Revision\s*=\s*4(?:\.0)?\s*$"),
    ]:require(re.search(prop,(sdk/rel).read_text(),re.M) is not None,"actual Android tool property mismatch")
    require((sdk/"emulator/emulator").is_file() and (sdk/"system-images/android-34/default/x86_64/system.img").stat().st_size>0,"official emulator/system image missing")
    env={**os.environ,"GOTOOLCHAIN":"local","GOWORK":"off","GOENV":"off",
         "GOPATH":str(root/"gopath"),"GOCACHE":str(root/"gocache"),
         "GOPROXY":"https://proxy.golang.org","GOSUMDB":"sum.golang.org",
         "GOPRIVATE":"","GONOSUMDB":"","GONOPROXY":"","GOINSECURE":"",
         "GOFLAGS":"-buildvcs=false","PATH":str(root/"go/bin")+":"+os.environ["PATH"]}
    version=lock["xMobile"]
    command([str(go),"install","golang.org/x/mobile/cmd/gomobile@"+version,"golang.org/x/mobile/cmd/gobind@"+version],env=env,cwd=root,timeout=900)
    for tool in ("gomobile","gobind"):
        p=root/"gopath/bin"/tool
        require(p.is_file() and os.access(p,os.X_OK),"pinned x/mobile tool missing")
        info=command([str(go),"version","-m",str(p)],capture=True,timeout=30)
        require(re.search(r"\bmod\s+golang\.org/x/mobile\s+"+re.escape(version)+r"\s",info) is not None,"x/mobile executable module pin mismatch")
    ff=shutil.which("ffmpeg")
    require(ff is not None,"hosted runner fixture FFmpeg unavailable")
    raw=command([ff,"-version"],capture=True,timeout=15)
    version=re.search(r"^ffmpeg version ([A-Za-z0-9.+~:_-]{1,120})\s",raw,re.M)
    require(version is not None,"cannot identify fixture FFmpeg version")
    encoders=command([ff,"-hide_banner","-encoders"],capture=True,timeout=15)
    require(re.search(r"^\s*V\S*\s+libx264\s",encoders,re.M) is not None and re.search(r"^\s*A\S*\s+aac\s",encoders,re.M) is not None,
            "separately installed FFmpeg fixture encoders missing")
    summary={"lockSha256":locksha,"go":lock["goVersion"],"jdk":lock["jdkVersion"],"xMobile":lock["xMobile"],
             "androidPlatform":lock["androidPlatform"],"androidBuildTools":lock["androidBuildTools"],
             "androidPlatformTools":lock["androidPlatformTools"],"androidNDK":lock["androidNDK"],
             "emulatorPin":lock["emulator"],"systemImagePin":lock["systemImage"],
             "fixtureFFmpeg":version.group(1),"fixtureFFmpegPin":"hosted-runner-provided, version recorded; not a CUT runtime dependency"}
    with args.report.open("x") as f:json.dump(summary,f,sort_keys=True,indent=2);f.write("\n")
    print("All pinned Android build/emulator tools installed and verified.",flush=True)

if __name__=="__main__":
    try:main()
    except (OSError,ValueError,KeyError,RuntimeError,subprocess.SubprocessError) as e:
        # No host paths, dependency download output, or credential data.
        if isinstance(e,RuntimeError):print(str(e),file=sys.stderr)
        else:print("Android CI tool provisioning failed.",file=sys.stderr)
        sys.exit(1)
