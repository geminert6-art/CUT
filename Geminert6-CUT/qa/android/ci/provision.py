#!/usr/bin/env python3
"""Pinned official CUT Android CI tools, extracted only in an empty private root.

Run only from the reviewed public hosted-runner recipe. --check-lock performs
static validation without network access. No sdkmanager updater or credentials.
"""
from __future__ import annotations
import argparse
from contextlib import contextmanager
import hashlib
import json
import os
import pathlib
import platform
import re
import subprocess
import sys
import tempfile

HERE=pathlib.Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parents[1]/"ci"))
from reviewed_auto_scope import authorized_push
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


# Public diagnostics report only these literal reviewed operation names and
# outcomes; no exception contents, paths, stdout, stderr, URLs or credentials.
TRACE_STEPS = {"lock","hosted-guard","fresh-root","go-version","jdk-version",
               "emulator-layout","xmobile-install","gomobile-verify","gobind-verify",
               "fixture-presence","fixture-apt-update","fixture-apt-install",
               "fixture-system-package","fixture-ffmpeg-version","fixture-ffprobe-version",
               "fixture-encoders","fixture-path","report"}
TRACE_STEPS.update(f"{name}-{op}" for name in EXPECTED
                   for op in ("download","size","sha256","sha1","extract","layout"))
TRACE_STEPS.update(f"{name}-properties" for name in
                   ("android-platform","android-build-tools","android-platform-tools",
                    "android-ndk","android-api34-image"))
TRACE_STATES = {"started","passed","failed"}


class Trace:
    def __init__(self,path):
        self.path=path

    def write(self,step,state):
        if step not in TRACE_STEPS or state not in TRACE_STATES:
            raise RuntimeError("unapproved tooling trace field")
        with self.path.open("a",encoding="ascii") as f:
            f.write(f"{step} {state}\n")

    @contextmanager
    def step(self,step):
        self.write(step,"started")
        try:
            yield
        except BaseException:
            self.write(step,"failed")
            raise
        else:
            self.write(step,"passed")


def show_trace(path):
    # The private trace is separate from all command logs. Reject any malformed,
    # unbounded, duplicate, overlapping or unrecognized row in its entirety.
    try:
        if path.is_symlink() or not path.is_file() or path.stat().st_size>8192:
            raise ValueError("trace unavailable")
        rows=path.read_text(encoding="ascii").splitlines()
        seen=set(); pending=None; failed=False
        if not rows:raise ValueError("empty trace")
        for row in rows:
            fields=row.split(" ")
            if len(fields)!=2 or fields[0] not in TRACE_STEPS or fields[1] not in TRACE_STATES or failed:
                raise ValueError("unknown trace field")
            step,state=fields
            if state=="started":
                if pending is not None or step in seen:raise ValueError("invalid trace ordering")
                pending=step;seen.add(step)
            else:
                if step!=pending:raise ValueError("invalid trace completion")
                pending=None;failed=state=="failed"
        # Leave a terminal started row visible if a subprocess was interrupted.
        for row in rows:print("Android tooling:",row)
    except (OSError,UnicodeError,ValueError):
        print("Android tooling: bounded diagnostics unavailable")
        return False
    return True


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



# The exact Google x86_64-34_r04.zip archive pin was independently downloaded
# and checked against all three existing size/SHA256/SHA1 constraints. Its
# embedded x86_64/source.properties reports Pkg.Revision=2 (not 4). Require
# those exact metadata bytes plus the actual target identity. Do not infer a
# source.properties revision from the archive filename.
API34_IMAGE_PROPERTIES_SHA256 = "6190262d3fc559151f9bb28977c4e69166e60ad6f10935b03d7296fc36af5d65"


def verify_api34_image_properties(path):
    require(path.is_file() and not path.is_symlink() and path.stat().st_size==319,
            "unexpected verified API34 system image metadata layout")
    raw=path.read_bytes()
    require(hashlib.sha256(raw).hexdigest()==API34_IMAGE_PROPERTIES_SHA256,
            "verified API34 system image metadata SHA256 mismatch")
    props={}
    for line in raw.decode("ascii").splitlines():
        key,sep,value=line.partition("=")
        require(sep=="=" and key and key not in props,"malformed API34 system image metadata")
        props[key]=value
    expected={"Pkg.Revision":"2","AndroidVersion.ApiLevel":"34","AndroidVersion.ExtensionLevel":"7",
              "AndroidVersion.IsBaseSdk":"true","SystemImage.Abi":"x86_64","SystemImage.TagId":"default"}
    require(all(props.get(k)==v for k,v in expected.items()),"actual API34 system image identity mismatch")

def command(args, *, env=None, cwd=None, timeout=900, capture=False):
    result=subprocess.run(args,stdout=subprocess.PIPE if capture else subprocess.DEVNULL,stderr=subprocess.PIPE if capture else subprocess.DEVNULL,env=env,cwd=cwd,timeout=timeout,check=False,text=True)
    require(result.returncode==0,"pinned tool operation failed: "+pathlib.Path(args[0]).name)
    return (result.stdout or "")+(result.stderr or "") if capture else ""


def install(a, root, trace):
    name=a["name"]
    dest=root/a["dest"]
    require(not dest.exists() and not dest.is_symlink(),"existing unmanaged tool destination")
    dest.parent.mkdir(parents=True,exist_ok=True)
    # Exact old verified archive origins, sizes and digests are unchanged.
    with tempfile.TemporaryDirectory(prefix="download-",dir=root) as td:
        td=pathlib.Path(td); p=td/a["file"]; extract=td/"extract";extract.mkdir()
        with trace.step(name+"-download"):
            command(["curl","-fLsS","--retry","2","--max-time","900","--proto","=https","--proto-redir","=https",a["url"],"-o",str(p)],timeout=960)
        with trace.step(name+"-size"):
            require(p.stat().st_size==a["bytes"],"pinned download size mismatch")
        with trace.step(name+"-sha256"):
            require(digest(p,"sha256")==a["sha256"],"pinned SHA256 mismatch")
        if "googleSha1" in a:
            with trace.step(name+"-sha1"):
                require(digest(p,"sha1")==a["googleSha1"],"Google SHA1 mismatch")
        with trace.step(name+"-extract"):
            if a["format"]=="tgz":command(["tar","-xzf",str(p),"-C",str(extract)])
            else:command(["unzip","-q",str(p),"-d",str(extract)])
        with trace.step(name+"-layout"):
            roots=[x for x in extract.iterdir() if x.name!="__MACOSX"]
            require(len(roots)==1 and roots[0].is_dir() and not roots[0].is_symlink(),"unexpected verified archive layout")
            roots[0].rename(dest)


# Explicit standard Ubuntu signed repositories and literal package only.
# This is a synthetic qualification fixture dependency, not CUT runtime, not
# an alternative SDK or FFmpeg binary download. Keep compilation pins unchanged.
UBUNTU_FIXTURE_SOURCES = """deb [arch=amd64 signed-by=/usr/share/keyrings/ubuntu-archive-keyring.gpg] https://archive.ubuntu.com/ubuntu noble main universe
deb [arch=amd64 signed-by=/usr/share/keyrings/ubuntu-archive-keyring.gpg] https://archive.ubuntu.com/ubuntu noble-updates main universe
deb [arch=amd64 signed-by=/usr/share/keyrings/ubuntu-archive-keyring.gpg] https://security.ubuntu.com/ubuntu noble-security main universe
"""


def fixture_package(root,trace):
    ff=pathlib.Path("/usr/bin/ffmpeg")
    probe=pathlib.Path("/usr/bin/ffprobe")
    with trace.step("fixture-presence"):
        require(hosted_guard(),"fixture provisioning requires authorized hosted job")
        missing=not all(p.is_file() and os.access(p,os.X_OK) for p in (ff,probe))
    if missing:
        sources=root/"fixture-ubuntu.list"
        with trace.step("fixture-apt-update"):
            require(pathlib.Path("/usr/share/keyrings/ubuntu-archive-keyring.gpg").is_file(),"Ubuntu archive signing keyring missing")
            with sources.open("x",encoding="ascii") as f:f.write(UBUNTU_FIXTURE_SOURCES)
            apt=["sudo","-n","apt-get","-o",f"Dir::Etc::sourcelist={sources}",
                 "-o","Dir::Etc::sourceparts=-","-o","Acquire::AllowInsecureRepositories=false",
                 "-o","Acquire::AllowDowngradeToInsecureRepositories=false",
                 "-o","APT::Get::AllowUnauthenticated=false"]
            command([*apt,"update"],timeout=240)
        with trace.step("fixture-apt-install"):
            command([*apt,"install","-y","--no-install-recommends","--no-remove","ffmpeg"],timeout=360)
    with trace.step("fixture-system-package"):
        require(all(p.is_file() and os.access(p,os.X_OK) for p in (ff,probe)),"Ubuntu system fixture binaries unavailable")
        owners=command(["/usr/bin/dpkg-query","-S",str(ff),str(probe)],capture=True,timeout=30)
        for p in (ff,probe):
            require(re.search(r"^ffmpeg(?::amd64)?: "+re.escape(str(p))+r"$",owners,re.M) is not None,
                    "fixture binary not from Ubuntu ffmpeg package")
    with trace.step("fixture-ffmpeg-version"):
        raw=command([str(ff),"-version"],capture=True,timeout=15)
        version=re.search(r"^ffmpeg version ([A-Za-z0-9.+~:_-]{1,120})\s",raw,re.M)
        require(version is not None,"cannot identify fixture FFmpeg version")
    with trace.step("fixture-ffprobe-version"):
        raw=command([str(probe),"-version"],capture=True,timeout=15)
        probe_version=re.search(r"^ffprobe version ([A-Za-z0-9.+~:_-]{1,120})\s",raw,re.M)
        require(probe_version is not None and probe_version.group(1)==version.group(1),"FFprobe version differs from FFmpeg")
    with trace.step("fixture-encoders"):
        encoders=command([str(ff),"-hide_banner","-encoders"],capture=True,timeout=15)
        require(re.search(r"^\s*V\S*\s+libx264\s",encoders,re.M) is not None and re.search(r"^\s*A\S*\s+aac\s",encoders,re.M) is not None,
                "separately installed FFmpeg fixture encoders missing")
    with trace.step("fixture-path"):
        # Make the exact verified system binaries the first PATH entry in the
        # later fixture generator and verifier; no unrelated tool substitution.
        bin_dir=root/"fixture-bin"
        bin_dir.mkdir()
        (bin_dir/"ffmpeg").symlink_to(ff)
        (bin_dir/"ffprobe").symlink_to(probe)
    return version.group(1)


def hosted_guard():
    return (os.environ.get("GITHUB_ACTIONS")=="true" and
            os.environ.get("RUNNER_ENVIRONMENT")=="github-hosted" and
            os.environ.get("GITHUB_REPOSITORY","").lower()=="geminert6-art/cut" and
            os.environ.get("CUT_CI_PUBLIC")=="true" and
            os.environ.get("GITHUB_ACTOR")==os.environ.get("GITHUB_REPOSITORY_OWNER") and
            bool(os.environ.get("GITHUB_ACTOR")) and
            (os.environ.get("GITHUB_EVENT_NAME")=="workflow_dispatch" or authorized_push("color-pilot-files")) and
            os.environ.get("RUNNER_OS")=="Linux" and os.environ.get("RUNNER_ARCH")=="X64" and
            platform.system()=="Linux" and platform.machine()=="x86_64")


def main():
    p=argparse.ArgumentParser(description=__doc__)
    modes=p.add_mutually_exclusive_group()
    modes.add_argument("--check-lock",action="store_true")
    modes.add_argument("--show-diagnostics",type=pathlib.Path)
    p.add_argument("--root",type=pathlib.Path);p.add_argument("--report",type=pathlib.Path)
    p.add_argument("--diagnostics",type=pathlib.Path)
    args=p.parse_args()
    if args.show_diagnostics is not None:
        return 0 if show_trace(args.show_diagnostics) else 1
    if args.check_lock:
        _,locksha=read_lock()
        print("Static toolchain lock PASS:",locksha);return
    require(args.root is not None and args.report is not None and args.diagnostics is not None,"explicit private tool/report/trace locations required")
    # Exclusive creation; do not write preexisting files. Guard first, before
    # even creating the trace, and recheck under the traced operation.
    require(hosted_guard(),"refusing provisioning outside authorized public GitHub-hosted x86_64 CUT job")
    with args.diagnostics.open("x",encoding="ascii"):pass
    trace=Trace(args.diagnostics)
    with trace.step("hosted-guard"):
        require(hosted_guard() and pathlib.Path("/etc/os-release").is_file() and
                re.search(r'^ID=ubuntu$',pathlib.Path("/etc/os-release").read_text(),re.M) is not None and
                re.search(r'^VERSION_ID="24\.04"$',pathlib.Path("/etc/os-release").read_text(),re.M) is not None,
                "expected Ubuntu 24.04 hosted job")
    with trace.step("lock"):
        lock,locksha=read_lock()
    with trace.step("fresh-root"):
        root=args.root.resolve()
        require(not root.exists() and not args.root.is_symlink(),"tool root must be fresh")
        root.mkdir(mode=0o700)
    # Check the one runner-native fixture dependency early. On missing system
    # tools, only install the signed Ubuntu package (no alternate archive).
    ff_version=fixture_package(root,trace)
    for a in lock["archives"]:install(a,root,trace)
    sdk=root/"android-sdk";jdk=root/"jdk";go=root/"go/bin/go"
    with trace.step("go-version"):
        require(lock["goVersion"] in command([str(go),"version"],capture=True,timeout=30),"actual Go version mismatch")
    with trace.step("jdk-version"):
        require('version "'+lock["jdkVersion"]+'"' in command([str(jdk/"bin/java"),"-version"],capture=True,timeout=30),"actual JDK version mismatch")
    for name,rel,prop in [
        ("android-platform","platforms/android-36/source.properties",r"^AndroidVersion.ApiLevel\s*=\s*36\s*$"),
        ("android-build-tools","build-tools/36.0.0/source.properties",r"^Pkg.Revision\s*=\s*36\.0\.0\s*$"),
        ("android-platform-tools","platform-tools/source.properties",r"^Pkg.Revision\s*=\s*37\.0\.4\s*$"),
        ("android-ndk","ndk/28.2.13676358/source.properties",r"^Pkg.Revision\s*=\s*28\.2\.13676358\s*$"),
    ]:
        with trace.step(name+"-properties"):
            require(re.search(prop,(sdk/rel).read_text(),re.M) is not None,"actual Android tool property mismatch")
    with trace.step("android-api34-image-properties"):
        verify_api34_image_properties(sdk/"system-images/android-34/default/x86_64/source.properties")
    with trace.step("emulator-layout"):
        require((sdk/"emulator/emulator").is_file() and (sdk/"system-images/android-34/default/x86_64/system.img").stat().st_size>0,"official emulator/system image missing")
    env={**os.environ,"GOTOOLCHAIN":"local","GOWORK":"off","GOENV":"off",
         "GOPATH":str(root/"gopath"),"GOMODCACHE":str(root/"gopath/pkg/mod"),"GOCACHE":str(root/"gocache"),
         "GOPROXY":"https://proxy.golang.org","GOSUMDB":"sum.golang.org",
         "GOPRIVATE":"","GONOSUMDB":"","GONOPROXY":"","GOINSECURE":"",
         "GOFLAGS":"-buildvcs=false","PATH":str(root/"go/bin")+":"+os.environ["PATH"]}
    version=lock["xMobile"]
    with trace.step("xmobile-install"):
        command([str(go),"install","golang.org/x/mobile/cmd/gomobile@"+version,"golang.org/x/mobile/cmd/gobind@"+version],env=env,cwd=root,timeout=900)
    for tool in ("gomobile","gobind"):
        with trace.step(tool+"-verify"):
            path=root/"gopath/bin"/tool
            require(path.is_file() and os.access(path,os.X_OK),"pinned x/mobile tool missing")
            info=command([str(go),"version","-m",str(path)],capture=True,timeout=30)
            require(re.search(r"\bmod\s+golang\.org/x/mobile\s+"+re.escape(version)+r"\s",info) is not None,"x/mobile executable module pin mismatch")
    summary={"lockSha256":locksha,"go":lock["goVersion"],"jdk":lock["jdkVersion"],"xMobile":lock["xMobile"],
             "androidPlatform":lock["androidPlatform"],"androidBuildTools":lock["androidBuildTools"],
             "androidPlatformTools":lock["androidPlatformTools"],"androidNDK":lock["androidNDK"],
             "emulatorPin":lock["emulator"],"systemImagePin":lock["systemImage"],
             "fixtureFFmpeg":ff_version,"fixtureFFmpegPin":"Ubuntu system package, version recorded; not a CUT runtime dependency"}
    with trace.step("report"):
        with args.report.open("x") as f:json.dump(summary,f,sort_keys=True,indent=2);f.write("\n")
    print("All pinned Android build/emulator tools installed and verified.",flush=True)

if __name__=="__main__":
    try:sys.exit(main())
    except (OSError,ValueError,KeyError,RuntimeError,subprocess.SubprocessError) as e:
        # No host paths, dependency download output, or credential data.
        if isinstance(e,RuntimeError):print(str(e),file=sys.stderr)
        else:print("Android CI tool provisioning failed.",file=sys.stderr)
        sys.exit(1)
