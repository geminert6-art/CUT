#!/usr/bin/env python3
"""Bounded cleanup of only this job's private runner scratch and Go modcache."""
from __future__ import annotations
import argparse
import json
import os
import pathlib
import re
import shutil
import stat
import subprocess
import sys


def require(ok):
    if not ok:raise ValueError("unverified cleanup scope")


def validate_work(work,runner_temp):
    # The outer reviewed shell alone creates this exact mode-0700 mktemp child.
    require(work.is_absolute() and runner_temp.is_absolute())
    require(re.fullmatch(r"cut-android-ci\.[A-Za-z0-9]{8}",work.name) is not None)
    require(work.parent.resolve()==runner_temp.resolve() and work.resolve().parent==runner_temp.resolve())
    mode=work.lstat()
    require(stat.S_ISDIR(mode.st_mode) and mode.st_uid==os.getuid() and mode.st_mode&0o077==0)
    return work


def owned_path(work,parts,*,file=False):
    current=work
    for i,part in enumerate(parts):
        current=current/part
        try: st=current.lstat()
        except FileNotFoundError:return None
        require(st.st_uid==os.getuid())
        if i==len(parts)-1 and file:
            require(stat.S_ISREG(st.st_mode) and os.access(current,os.X_OK))
        else:
            require(stat.S_ISDIR(st.st_mode))
    return current


def clear_module_cache(work,runner_temp):
    work=validate_work(work,runner_temp)
    # Never use the global GOMODCACHE/GOPATH, inherited GOENV, another tool
    # cache or anything outside the one freshly provisioned job toolchain.
    cache=owned_path(work,("tools","gopath","pkg","mod"))
    if cache is None:return
    go=owned_path(work,("tools","go","bin","go"),file=True)
    require(go is not None)
    gopath=work/"tools/gopath"
    env={"HOME":str(work/"home"),"TMPDIR":str(work/"tmp"),"PATH":"/usr/bin:/bin",
         "GOROOT":str(work/"tools/go"),"GOPATH":str(gopath),"GOMODCACHE":str(cache),
         "GOCACHE":str(work/"tools/gocache"),"GOTOOLCHAIN":"local",
         "GOENV":"off","GOWORK":"off","GOPROXY":"off","GOSUMDB":"off"}
    result=subprocess.run([str(go),"clean","-modcache"],env=env,cwd=work,
                          stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,
                          stderr=subprocess.DEVNULL,timeout=120,check=False)
    require(result.returncode==0 and not cache.exists() and not cache.is_symlink())


def remove_work(work,runner_temp):
    validate_work(work,runner_temp)
    # fd-based rmtree must never traverse a symlink out of the owned tree.
    require(shutil.rmtree.avoids_symlink_attacks)
    shutil.rmtree(work)
    require(not work.exists() and not work.is_symlink())


def finish_summary(path,status):
    # Exactly the fresh structured aggregate, not a raw workspace artifact.
    require(status in ("passed","failed") and path.name=="summary.json")
    require(path.parent.name=="cut-android-summary" and not path.parent.is_symlink())
    st=path.lstat()
    require(stat.S_ISREG(st.st_mode) and st.st_uid==os.getuid() and st.st_size<=4<<20)
    data=json.loads(path.read_text(encoding="utf-8"))
    require(isinstance(data,dict) and type(data.get("passed")) is bool and "cleanup" not in data)
    data["cleanup"]=status
    if status=="failed":
        data["passed"]=False
        # R0 has no per-profile fields. The separate high-profile report must
        # also retract its qualification flags if private cleanup fails.
        gate=data.get("qualification")
        if isinstance(gate,dict) and "720p30Qualified" in gate and "2160p240Qualified" in gate:
            gate["720p30Qualified"]=False;gate["2160p240Qualified"]=False;gate["passed"]=False
        if isinstance(gate,dict) and "720p30SoftwareOnlyQualified" in gate:
            gate["720p30SoftwareOnlyQualified"]=False;gate["hardwareQualified"]=False;gate["passed"]=False
        if isinstance(gate,dict) and "softwareOnlyUiQualified" in gate:
            gate["softwareOnlyUiQualified"]=False;gate["syntheticContentResolverQualified"]=False;gate["hardwareQualified"]=False;gate["passed"]=False
        if isinstance(gate,dict) and "pairedEditorSoftwareQualified" in gate:
            gate["pairedEditorSoftwareQualified"]=False;gate["syntheticPairedContentResolverQualified"]=False;gate["passed"]=False
        if isinstance(gate,dict) and "pairedCube3dEditorQualified" in gate:
            gate["pairedCube3dEditorQualified"]=False;gate["typed3dEditorStrengthQualified"]=False;gate["passed"]=False
        if isinstance(gate,dict) and "pairedCube3dSoftwareQualified" in gate:
            gate["pairedCube3dSoftwareQualified"]=False;gate["typed3dStrengthQualified"]=False;gate["passed"]=False
        if isinstance(gate,dict) and "pairedLookEditorQualified" in gate:
            gate["pairedLookEditorQualified"]=False;gate["typedStrengthQualified"]=False;gate["passed"]=False
        if isinstance(gate,dict) and "pairedOneDimensionalLookQualified" in gate:
            gate["pairedOneDimensionalLookQualified"]=False;gate["passed"]=False
        if isinstance(gate,dict) and "pairedAvSoftwareQualified" in gate:
            gate["pairedAvSoftwareQualified"]=False;gate["passed"]=False
        if isinstance(gate,dict) and "actualSystemFilesColorPilotQualified" in gate:
            gate["actualSystemFilesColorPilotQualified"]=False;gate["passed"]=False
        if isinstance(gate,dict) and "privateOriginalAndVerifiedPlaybackReviewQualified" in gate:
            gate["privateOriginalAndVerifiedPlaybackReviewQualified"]=False;gate["passed"]=False
    temp=path.with_name(".summary-cleanup.pending")
    made=False
    try:
        with temp.open("x",encoding="utf-8") as f:
            made=True
            json.dump(data,f,sort_keys=True,indent=2);f.write("\n")
        temp.replace(path)
    finally:
        if made and temp.exists():temp.unlink()


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("operation",choices=("clear-modcache","remove-work","finish-summary"))
    p.add_argument("target",type=pathlib.Path);p.add_argument("scope")
    a=p.parse_args()
    try:
        if a.operation=="clear-modcache":clear_module_cache(a.target,pathlib.Path(a.scope))
        elif a.operation=="remove-work":remove_work(a.target,pathlib.Path(a.scope))
        else:finish_summary(a.target,a.scope)
        return 0
    except (OSError,ValueError,subprocess.SubprocessError):
        print("Owned private Android CI cleanup operation failed.",file=sys.stderr)
        return 1


if __name__=="__main__":sys.exit(main())
