#!/usr/bin/env python3
"""Fail-closed public aggregate from a disposable CUT Android CI job."""
from __future__ import annotations
import argparse
import hashlib
import json
import pathlib
import re
import sys

sys.path.insert(0,str(pathlib.Path(__file__).resolve().parent.parent))
from qualification_summary import REQUIRED,FAILURE_CATEGORIES,GATE_STEPS,safe_failure_context

PHASES=("source","kvm","tools","build","sign","fixture-media","boot","instrumentation","source-after")
CHECKS=tuple(REQUIRED)


def is_sha(v):
    return isinstance(v,str) and re.fullmatch(r"[a-f0-9]{64}",v) is not None


def safe_json(path):
    try:
        if path.is_file() and path.stat().st_size<=4<<20:
            v=json.loads(path.read_text())
            if isinstance(v,dict):return v
    except (OSError,ValueError):pass
    return {}



def gate_diagnostics(work):
    # Read only controlled filenames, phase names, statuses and category enums.
    # A missing/malformed trace is diagnostic-unavailable, not passing evidence.
    phases={p:"not-observed" for p in GATE_STEPS}
    trace=work/"qualification/steps.tsv";valid=False
    try:
        if trace.is_file() and not trace.is_symlink() and trace.stat().st_size<=4096:
            rows=trace.read_text(encoding="ascii").splitlines()
            expected_index=0;pending=None;failed=False
            valid=bool(rows)
            for row in rows:
                fields=row.split("\t")
                if len(fields)!=2 or failed:valid=False;break
                step,state=fields
                if state=="started" and pending is None and expected_index<len(GATE_STEPS) and step==GATE_STEPS[expected_index]:
                    phases[step]="started";pending=step
                elif pending==step and state in ("passed","failed"):
                    phases[step]=state;pending=None;expected_index+=1;failed=state=="failed"
                else:valid=False;break
    except (OSError,UnicodeError):valid=False
    if not valid:phases={p:"not-observed" for p in GATE_STEPS}
    raw=safe_json(work/"qualification/qualification.json")
    if raw.get("failureCategory") is None:raw=safe_json(work/"qualification/failure-category.json")
    value=raw.get("failureCategory")
    category=value if isinstance(value,str) and value in FAILURE_CATEGORIES else "unavailable"
    return {"traceValid":valid,"steps":phases,"failureCategory":category,"failureContext":safe_failure_context(raw.get("failureContext"))}

def observed_gate(qualification,identity,signed):
    checks=qualification.get("checks")
    found={name:"passed" if isinstance(checks,dict) and checks.get(name)=="passed" else "not-observed" for name in CHECKS}
    identity_ok=(type(identity.get("androidApi")) is int and identity["androidApi"]==34 and
        is_sha(signed.get("appSha256")) and is_sha(signed.get("testSha256")) and
        identity.get("appSha256")==signed["appSha256"] and identity.get("testSha256")==signed["testSha256"])
    code=qualification.get("resultCode")
    exit_value=qualification.get("instrumentExit")
    ok=(identity_ok and isinstance(checks,dict) and set(checks)==set(CHECKS) and all(v=="passed" for v in found.values()) and
        type(exit_value) is int and exit_value==0 and code=="-1" and qualification.get("explicitFailure") is False and qualification.get("passed") is True)
    return {"checks":found,"observedCount":sum(v=="passed" for v in found.values()),
            "instrumentExit":exit_value if type(exit_value) is int and -255<=exit_value<=255 else None,
            "resultCode":code if isinstance(code,str) and bool(re.fullmatch(r"-?\d{1,4}",code)) else None,
            "explicitFailure":qualification.get("explicitFailure") is True,
            "matchedApi34AndApkDigests":identity_ok,"passed":ok}


def approved_signing(v):
    return (is_sha(v.get("appSha256")) and is_sha(v.get("testSha256")) and
            v.get("sameDisposableSigner") is True and v.get("signatureSchemes")==["v2","v3"] and
            v.get("minSdk")==28 and v.get("targetSdk")==36 and
            v.get("appAbis")==["arm64-v8a","x86_64"] and v.get("nativeLoadAlignmentAtLeast16384") is True and
            v.get("zipAlignmentVerified") is True and v.get("noDeclaredAppOrTestPermissions") is True and
            v.get("instrumentationRunner")=="org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification")


def status_rows(path):
    result={p:"not-run" for p in PHASES}
    if not path.is_file():return result
    for line in path.read_text().splitlines():
        fields=line.split("\t")
        if len(fields)!=2 or fields[0] not in PHASES or fields[1] not in ("passed","failed"):
            return {p:"failed" for p in PHASES}
        phase,value=fields
        # A failed occurrence is sticky; duplicates cannot turn failure green.
        if result[phase]!="failed":result[phase]=value
    return result


def source_evidence(work):
    before=safe_json(work/"source-before.json");after=safe_json(work/"source-after.json");ids=safe_json(work/"source-identity.json")
    commit=ids.get("commit");tree=ids.get("tree");archive=ids.get("archiveSha256")
    c=before.get("fileCount");h=before.get("manifestSha256");rows=before.get("files")
    rows_ok=isinstance(rows,list) and type(c) is int and c>0 and len(rows)==c
    if rows_ok:
        seen=set()
        for row in rows:
            if not isinstance(row,dict) or set(row)!={"path","size","mode","sha256"}:
                rows_ok=False;break
            path=row["path"]
            if (not isinstance(path,str) or path in seen or not path.startswith(("Geminert6-CUT/","Geminert6-Suite-Format/")) or
                ".." in pathlib.PurePosixPath(path).parts or type(row["size"]) is not int or row["size"]<0 or
                type(row["mode"]) is not int or not 0<=row["mode"]<=0o777 or not is_sha(row["sha256"])):
                rows_ok=False;break
            seen.add(path)
        rows_ok=rows_ok and hashlib.sha256(json.dumps(rows,sort_keys=True,separators=(",",":")).encode()).hexdigest()==h
    ok=(rows_ok and is_sha(h) and before==after and
        isinstance(commit,str) and bool(re.fullmatch(r"[a-f0-9]{40}",commit)) and
        isinstance(tree,str) and bool(re.fullmatch(r"[a-f0-9]{40}",tree)) and is_sha(archive))
    return {"commit":commit if isinstance(commit,str) and re.fullmatch(r"[a-f0-9]{40}",commit) else None,
            "tree":tree if isinstance(tree,str) and re.fullmatch(r"[a-f0-9]{40}",tree) else None,
            "archiveSha256":archive if is_sha(archive) else None,
            "manifestSha256":h if is_sha(h) else None,"fileCount":c if type(c) is int and c>=0 else None,
            "sourceBytesAndModesUnchanged":ok}


def tool_evidence(work,lock):
    actual=safe_json(work/"tools.json")
    l=json.loads(lock.read_text())
    locksha=hashlib.sha256(lock.read_bytes()).hexdigest()
    expected={"lockSha256":locksha,"go":l["goVersion"],"jdk":l["jdkVersion"],"xMobile":l["xMobile"],
        "androidPlatform":l["androidPlatform"],"androidBuildTools":l["androidBuildTools"],
        "androidPlatformTools":l["androidPlatformTools"],"androidNDK":l["androidNDK"],
        "emulatorPin":l["emulator"],"systemImagePin":l["systemImage"]}
    ff=actual.get("fixtureFFmpeg")
    valid_ff=isinstance(ff,str) and bool(re.fullmatch(r"[A-Za-z0-9.+~:_-]{1,120}",ff))
    return {**expected,"fixtureFFmpeg":ff if valid_ff else None,"actualPinsVerified":valid_ff and all(actual.get(k)==v for k,v in expected.items())}


def boot_evidence(work,lock):
    d=safe_json(work/"boot.json");expected=json.loads(lock.read_text())["emulator"]
    ok=(d.get("emulator")==expected and d.get("guestApi")==34 and d.get("guestAbi")=="x86_64" and
        d.get("kernelQemu") is True and d.get("kvmUsable") is True and d.get("onlyOwnedGuest") is True)
    return {"emulator":expected,"guestApi":34 if d.get("guestApi")==34 else None,
            "guestAbi":"x86_64" if d.get("guestAbi")=="x86_64" else None,
            "kernelQemu":d.get("kernelQemu") is True,"kvmUsable":d.get("kvmUsable") is True,
            "onlyOwnedGuest":d.get("onlyOwnedGuest") is True,"passed":ok}


def fixture_evidence(work):
    v=safe_json(work/"fixtures.json");rows=v.get("fixtures")
    expected={"silent.mp4":(0,0,0),"tone.mp4":(153600,2,48000)}
    safe={};ok=v.get("passed") is True and isinstance(rows,dict) and set(rows)==set(expected)
    for n,(samples,channels,rate) in expected.items():
        row=rows.get(n,{}) if isinstance(rows,dict) else {}
        if not isinstance(row,dict):row={}
        valid=(is_sha(row.get("sha256")) and row.get("videoFrames")==96 and row.get("fps")==30 and
               row.get("width")==1280 and row.get("height")==720 and row.get("progressive") is True and
               row.get("color")=="bt709-limited-8bit" and row.get("audioSamples")==samples and
               row.get("audioChannels")==channels and row.get("sampleRate")==rate and row.get("actualDecodedProfileVerified") is True)
        ok=ok and valid
        safe[n]={"sha256":row.get("sha256") if is_sha(row.get("sha256")) else None,
                 "frames":96 if valid else None,"audioSamples":samples if valid else None,"actualProfileVerified":valid}
    return {"fixtures":safe,"passed":ok}


def aggregate(work,exit_code,lock):
    phases=status_rows(work/"results.tsv")
    sign=safe_json(work/"signing.json")
    gate=observed_gate(safe_json(work/"qualification/qualification.json"),safe_json(work/"qualification/identity.json"),sign)
    source=source_evidence(work);tools=tool_evidence(work,lock);boot=boot_evidence(work,lock);fixture=fixture_evidence(work)
    signature=approved_signing(sign)
    diagnostics=gate_diagnostics(work)
    passed=(exit_code==0 and all(v=="passed" for v in phases.values()) and gate["passed"] and signature and
            source["sourceBytesAndModesUnchanged"] and tools["actualPinsVerified"] and boot["passed"] and fixture["passed"])
    # The only retained public file has controlled keys/values. Never attach
    # test output text, PIDs, host/user paths, keys, cert text or guest data.
    return {"scope":"CUT actual disposable Android API34 x86_64 KVM qualification; not physical device / SAF / signing / accessibility certification",
        "runner":"standard public GitHub-hosted Ubuntu 24.04 x86_64","phases":phases,
        "source":source,"tools":tools,"guest":boot,"fixtureMedia":fixture,"signatureVerified":signature,
        "appSha256":sign.get("appSha256") if is_sha(sign.get("appSha256")) else None,
        "testSha256":sign.get("testSha256") if is_sha(sign.get("testSha256")) else None,
        "qualification":gate,"qualificationDiagnostics":diagnostics,"passed":passed}


def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--work",type=pathlib.Path,required=True);p.add_argument("--out",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True);p.add_argument("--lock",type=pathlib.Path,default=pathlib.Path(__file__).resolve().parent/"pins.json");a=p.parse_args()
    data=aggregate(a.work,a.exit_code,a.lock)
    with a.out.open("x") as f:json.dump(data,f,sort_keys=True,indent=2);f.write("\n")
    print("Actual native Android qualification aggregate:", "PASS" if data["passed"] else "FAIL", "; observed markers:",data["qualification"]["observedCount"])
    d=data["qualificationDiagnostics"]
    for phase in GATE_STEPS:
        print("Android qualification step:",phase,d["steps"][phase])
    print("Android qualification failure category:",d["failureCategory"])
    if d["failureContext"] is not None: print("Android qualification bounded failure context:",json.dumps(d["failureContext"],sort_keys=True))
    return 0 if data["passed"] else 1

if __name__=="__main__":sys.exit(main())
