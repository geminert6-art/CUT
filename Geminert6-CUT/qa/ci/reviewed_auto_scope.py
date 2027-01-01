#!/usr/bin/env python3
"""Fail-closed opt-in push check for two reviewed CUT hosted lanes.

No dispatch API, network, secrets, project mutation or new qualification.
Existing reviewed workflows still perform all actual media gates.
"""
from __future__ import annotations
import argparse,hashlib,json,os,pathlib,re,stat,subprocess,sys
OWNER="geminert6-art"
REPO=OWNER+"/CUT"
BRANCH="ci/high-profile-qualification-20270101"
REF="refs/heads/"+BRANCH
ROOT="Geminert6-CUT/qa/ci/requests/"
LANES={
    "color-pilot-files":("CUT_QA_MODE","Linux","cut-reviewed-android-auto.yml",ROOT+"android-color-pilot-files.request"),
    "windows":("CUT_CI_TARGET","Windows","cut-reviewed-windows-auto.yml",ROOT+"windows.request"),
}
SHA=re.compile(r"[0-9a-f]{40}")
MANIFEST="PUBLIC-SOURCE-SHA256SUMS.txt"
MAX_EVENT=4<<20
MAX_MANIFEST=1<<20
class Refused(ValueError):pass

def need(ok):
    if not ok:raise Refused("Reviewed automatic CUT qualification refused")

def unique_object(rows):
    obj={}
    for k,v in rows:
        need(k not in obj);obj[k]=v
    return obj

def load_event(path):
    p=pathlib.Path(path)
    need(p.is_absolute() and not p.is_symlink())
    st=p.stat();need(stat.S_ISREG(st.st_mode) and 0<st.st_size<=MAX_EVENT)
    raw=p.read_bytes();need(len(raw)==st.st_size)
    value=json.loads(raw,object_pairs_hook=unique_object);need(isinstance(value,dict))
    return value

def validate_event(lane,e,event):
    """Exact owner/caller/lane/ref identity, never merely presence of CI."""
    need(lane in LANES)
    mode,runner,wrapper,_=LANES[lane]
    need(all(e.get(k)==v for k,v in {
        "GITHUB_ACTIONS":"true","RUNNER_ENVIRONMENT":"github-hosted",
        "GITHUB_REPOSITORY":REPO,"GITHUB_REPOSITORY_OWNER":OWNER,
        "GITHUB_ACTOR":OWNER,"GITHUB_TRIGGERING_ACTOR":OWNER,
        "GITHUB_EVENT_NAME":"push","GITHUB_REF":REF,
        "GITHUB_WORKFLOW_REF":REPO+"/.github/workflows/"+wrapper+"@"+REF,
        "RUNNER_OS":runner,"RUNNER_ARCH":"X64",mode:lane,
    }.items()))
    if lane=="color-pilot-files":need(e.get("CUT_CI_PUBLIC")=="true")
    after=e.get("GITHUB_SHA","");before=event.get("before","")
    need(isinstance(after,str) and SHA.fullmatch(after) and isinstance(before,str) and SHA.fullmatch(before))
    need(before!="0"*40 and after!="0"*40 and before!=after)
    need(event.get("ref")==REF and event.get("after")==after)
    need(all(event.get(k) is False for k in ("created","deleted","forced")))
    repo=event.get("repository");sender=event.get("sender");head=event.get("head_commit")
    need(isinstance(repo,dict) and repo.get("full_name")==REPO and repo.get("private") is False)
    owner=repo.get("owner")
    need(isinstance(owner,dict) and owner.get("login")==OWNER)
    need(isinstance(sender,dict) and sender.get("login")==OWNER and isinstance(head,dict) and head.get("id")==after)
    return before,after

def git(root,*args,limit=MAX_MANIFEST):
    env=dict(os.environ,GIT_OPTIONAL_LOCKS="0")
    p=subprocess.run(["git","--no-replace-objects","-C",str(root),*args],
        stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,env=env,timeout=30,check=False)
    need(p.returncode==0 and len(p.stdout)<=limit)
    return p.stdout

def path_name(raw):
    try:s=raw.decode("utf-8",errors="strict")
    except UnicodeError:raise Refused("Reviewed automatic CUT qualification refused") from None
    p=pathlib.PurePosixPath(s)
    need(s==p.as_posix() and s and bool(p.parts) and not p.is_absolute() and ".." not in p.parts
         and "." not in p.parts and "\\" not in s and ":" not in s and not any(ord(c)<32 or ord(c)==127 for c in s))
    need(p.parts[0]!=".git")
    return s

def verify_marker(root,lane,before,after):
    _,_,_,marker=LANES[lane]
    need(git(root,"rev-parse","HEAD").strip()==after.encode("ascii"))
    need(git(root,"rev-list","--parents","-n","1",after).strip()==(after+" "+before).encode("ascii"))
    # Platform path filter is not evidence of the final changed marker.
    changed=git(root,"diff","--name-status","--no-renames",before,after,"--",marker)
    need(changed in (("A\t"+marker+"\n").encode("ascii"),("M\t"+marker+"\n").encode("ascii")))
    item=git(root,"ls-tree","-z",after,"--",marker,limit=1024)
    need(re.fullmatch(rb"100644 blob [a-f0-9]{40}\t"+re.escape(marker.encode("ascii"))+b"\0",item) is not None)
    body=git(root,"show",after+":"+marker,limit=256)
    pattern=b"CUT reviewed automatic CI v1\nlane="+lane.encode("ascii")+b"\nrequest=[0-9a-f]{32}\n"
    need(re.fullmatch(pattern,body) is not None)
    # One actual reviewed source update, not a marker-only re-run.
    names=[path_name(p) for p in git(root,"diff","--name-only","-z","--no-renames",before,after).split(b"\0") if p]
    need(marker in names and any(x.startswith(("Geminert6-CUT/","Geminert6-Suite-Format/")) and not x.startswith(ROOT) for x in names))
    return marker

def verify_manifest(root,after):
    """All committed pathnames and raw checkout bytes, no partial list."""
    tracked={}
    for rec in git(root,"ls-tree","-r","-z",after,limit=4<<20).split(b"\0"):
        if not rec:continue
        m=re.fullmatch(rb"(100644|100755) blob ([a-f0-9]{40})\t(.+)",rec)
        need(m is not None);name=path_name(m.group(3));need(name not in tracked);tracked[name]=m.group(1)
    need(MANIFEST in tracked and tracked[MANIFEST]==b"100644")
    manifest=git(root,"show",after+":"+MANIFEST,limit=MAX_MANIFEST)
    p=root/MANIFEST;need(not p.is_symlink() and p.is_file() and p.stat().st_size==len(manifest) and p.read_bytes()==manifest)
    need(manifest.endswith(b"\n"))
    expected={}
    for line in manifest.splitlines():
        m=re.fullmatch(rb"([0-9a-f]{64})  (.+)",line)
        need(m is not None);name=path_name(m.group(2))
        need(name!=MANIFEST and name not in expected);expected[name]=m.group(1).decode("ascii")
    need(list(expected)==sorted(expected) and set(expected)==set(tracked)-{MANIFEST})
    for name,wanted in expected.items():
        f=root.joinpath(*pathlib.PurePosixPath(name).parts)
        need(f.is_file() and not f.is_symlink() and f.resolve().is_relative_to(root))
        st=f.stat();need(stat.S_ISREG(st.st_mode) and st.st_size<=128<<20)
        digest=hashlib.sha256()
        with f.open("rb") as stream:
            for chunk in iter(lambda:stream.read(131072),b""):digest.update(chunk)
        need(digest.hexdigest()==wanted)
    return len(expected)

def check_push(lane,e,*,full=False):
    event=load_event(e.get("GITHUB_EVENT_PATH",""));before,after=validate_event(lane,e,event)
    root=pathlib.Path(e.get("GITHUB_WORKSPACE",""))
    need(root.is_absolute() and root.is_dir() and not root.is_symlink());root=root.resolve()
    need(pathlib.Path(git(root,"rev-parse","--show-toplevel").decode("utf-8").strip()).resolve()==root)
    need(not git(root,"status","--porcelain","-z","--untracked-files=all"))
    verify_marker(root,lane,before,after)
    if full:verify_manifest(root,after)
    return True

def authorized_push(lane,e=None,*,full=False):
    try:return check_push(lane,os.environ if e is None else e,full=full)
    except (OSError,ValueError,TypeError,UnicodeError,subprocess.SubprocessError):return False

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("lane",choices=tuple(LANES));p.add_argument("--full",action="store_true");a=p.parse_args()
    if not authorized_push(a.lane,full=a.full):
        print("Reviewed automatic CUT qualification refused.",file=sys.stderr);return 1
    print("Reviewed automatic CUT qualification identity verified.");return 0
if __name__=="__main__":raise SystemExit(main())
