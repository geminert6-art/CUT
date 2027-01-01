#!/usr/bin/env python3
"""Aggregate-only evidence for isolated synthetic V2 AVC/AAC sample-aligned trim."""
import argparse
import json
import pathlib
import sys
from aggregate import (approved_signing,boot_evidence,fixture_evidence,gate_diagnostics,is_sha,
    safe_json,source_evidence,status_rows,tool_evidence)
from paired_av_summary import STAGES,blank,semantic_valid
from qualification_summary import GATE_STEPS

PAIR_RUNNER="org.geminert6.cut.qualification/org.geminert6.cut.PairedAvQualification"

def paired_sign(sign):
    return (sign.get("pairedAvQaBuild") is True and sign.get("pairedAvInstrumentationRunner")==PAIR_RUNNER
        and sign.get("softwareUiQaBuild") is False and sign.get("softwareUiFixtureProviderPrivate") is False)

def pair_gate(qualification,identity,sign):
    matched=(type(identity.get("androidApi")) is int and identity["androidApi"]==34
        and is_sha(sign.get("appSha256")) and is_sha(sign.get("testSha256"))
        and identity.get("appSha256")==sign["appSha256"] and identity.get("testSha256")==sign["testSha256"]
        and identity.get("mode")=="software-pair" and identity.get("postApkShaVerified") is True and paired_sign(sign))
    valid=semantic_valid(qualification)
    q={k:qualification[k] for k in blank()} if valid else blank()
    if valid:q["stages"]={s:qualification["stages"][s] for s in STAGES}
    else:q["explicitFailure"]=qualification.get("explicitFailure") is True
    q["matchedApi34AndApkDigests"]=matched
    q["passed"]=bool(matched and valid and qualification.get("passed") is True)
    q["pairedAvSoftwareQualified"]=q["passed"]
    return q

def aggregate_pair(work,exit_code,lock):
    phases=status_rows(work/"results.tsv");sign=safe_json(work/"signing.json")
    source=source_evidence(work);tools=tool_evidence(work,lock);boot=boot_evidence(work,lock);fixture=fixture_evidence(work)
    evidence=safe_json(work/"paired-fixture.json")
    pair_fixture=(set(evidence)=={"actualReferenceVerified","testSha256"} and evidence["actualReferenceVerified"] is True and
        is_sha(evidence["testSha256"]) and evidence["testSha256"]==sign.get("testSha256"))
    signature=approved_signing(sign) and paired_sign(sign)
    gate=pair_gate(safe_json(work/"qualification/qualification.json"),safe_json(work/"qualification/identity.json"),sign)
    # A guest marker is insufficient without a full, correctly ordered trace
    # from the wrapper that installed and invoked this exact pair of APKs.
    diagnostic=gate_diagnostics(work)
    host_complete=(diagnostic["traceValid"] is True and
        diagnostic["steps"]==dict.fromkeys(GATE_STEPS,"passed"))
    passed=bool(exit_code==0 and host_complete and all(v=="passed" for v in phases.values()) and signature and pair_fixture and
        source["sourceBytesAndModesUnchanged"] and tools["actualPinsVerified"] and boot["passed"] and fixture["passed"] and gate["passed"])
    if not passed:gate["passed"]=False;gate["pairedAvSoftwareQualified"]=False
    return {"scope":"CUT hidden software-pair V2 engine, synthetic 1280x720/30 AVC + 48 kHz stereo AAC, [8,48) of 96 frames: 40 frames and 64000 stereo sample pairs; not UI, hardware, UHD, physical device, signing, or endurance qualification",
        "runner":"standard public GitHub-hosted Ubuntu 24.04 x86_64","phases":phases,"source":source,"tools":tools,"guest":boot,
        "fixtureMedia":fixture,"separatePairedReferenceVerified":bool(pair_fixture),"signatureVerified":bool(signature),
        "appSha256":sign.get("appSha256") if is_sha(sign.get("appSha256")) else None,
        "testSha256":sign.get("testSha256") if is_sha(sign.get("testSha256")) else None,
        "qualification":gate,"qualificationDiagnostics":diagnostic,"passed":passed}

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--work",type=pathlib.Path,required=True);p.add_argument("--out",type=pathlib.Path,required=True)
    p.add_argument("--exit-code",type=int,required=True);p.add_argument("--lock",type=pathlib.Path,default=pathlib.Path(__file__).resolve().parent/"pins.json")
    a=p.parse_args();v=aggregate_pair(a.work,a.exit_code,a.lock)
    with a.out.open("x") as f:json.dump(v,f,sort_keys=True,indent=2);f.write("\n")
    print("Isolated software-pair V2 engine:","PASS" if v["passed"] else "NOT QUALIFIED")
    return 0 if v["passed"] else 1
if __name__=="__main__":sys.exit(main())
