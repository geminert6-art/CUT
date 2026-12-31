#!/usr/bin/env python3
"""Strict disposable software-only UI aggregate. No real picker or hardware claims."""
from __future__ import annotations
import argparse
import json
import pathlib
import sys
from aggregate import (approved_signing,boot_evidence,fixture_evidence,gate_diagnostics,
    is_sha,safe_json,source_evidence,status_rows,tool_evidence)
from software_ui_summary import STAGES,blank,semantic_valid

UI_RUNNER="org.geminert6.cut.qualification/org.geminert6.cut.SoftwareUiEditorQualification"

def ui_gate(qualification,identity,signed):
    matched=(type(identity.get("androidApi")) is int and identity["androidApi"]==34
        and is_sha(signed.get("appSha256")) and is_sha(signed.get("testSha256"))
        and identity.get("appSha256")==signed["appSha256"] and identity.get("testSha256")==signed["testSha256"]
        and identity.get("mode")=="software-ui" and identity.get("postApkShaVerified") is True
        and signed.get("softwareUiInstrumentationRunner")==UI_RUNNER
        and signed.get("softwareUiQaBuild") is True and signed.get("softwareUiFixtureProviderPrivate") is True)
    sane=semantic_valid(qualification)
    q={k:qualification[k] for k in blank()} if sane else blank()
    if sane:q["stages"]={k:qualification["stages"][k] for k in STAGES}
    else:q["explicitFailure"]=qualification.get("explicitFailure") is True
    q["matchedApi34AndApkDigests"]=matched
    q["passed"]=bool(sane and matched and qualification["passed"] is True)
    q["softwareOnlyUiQualified"]=q["passed"]
    q["syntheticContentResolverQualified"]=q["passed"]
    q["hardwareQualified"]=False;q["systemPickerQualified"]=False
    return q

def aggregate_ui(work,exit_code,lock):
    phases=status_rows(work/"results.tsv");sign=safe_json(work/"signing.json")
    source=source_evidence(work);tools=tool_evidence(work,lock);boot=boot_evidence(work,lock);fixture=fixture_evidence(work)
    signature=approved_signing(sign) and sign.get("softwareUiInstrumentationRunner")==UI_RUNNER and sign.get("softwareUiQaBuild") is True and sign.get("softwareUiFixtureProviderPrivate") is True
    gate=ui_gate(safe_json(work/"qualification/qualification.json"),safe_json(work/"qualification/identity.json"),sign)
    prereq=bool(signature and source["sourceBytesAndModesUnchanged"] and tools["actualPinsVerified"] and boot["passed"] and fixture["passed"])
    passed=bool(exit_code==0 and all(v=="passed" for v in phases.values()) and prereq and gate["passed"])
    if not passed:
        gate["passed"]=False;gate["softwareOnlyUiQualified"]=False;gate["syntheticContentResolverQualified"]=False
    return {"scope":"CUT actual SOFTWARE_ONLY experimental 720p30 Activity; synthetic picker-result and private ContentResolver flow on disposable API34 x86_64 guest; not system DocumentsUI, user media, hardware, AV, UHD, release signing or physical device qualification",
        "runner":"standard public GitHub-hosted Ubuntu 24.04 x86_64","phases":phases,"source":source,"tools":tools,
        "guest":boot,"fixtureMedia":fixture,"signatureVerified":bool(signature),
        "appSha256":sign.get("appSha256") if is_sha(sign.get("appSha256")) else None,
        "testSha256":sign.get("testSha256") if is_sha(sign.get("testSha256")) else None,
        "qualification":gate,"qualificationDiagnostics":gate_diagnostics(work),"passed":passed}

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--work",type=pathlib.Path,required=True);p.add_argument("--out",type=pathlib.Path,required=True)
    p.add_argument("--exit-code",type=int,required=True);p.add_argument("--lock",type=pathlib.Path,default=pathlib.Path(__file__).resolve().parent/"pins.json")
    a=p.parse_args();data=aggregate_ui(a.work,a.exit_code,a.lock)
    with a.out.open("x") as f:json.dump(data,f,sort_keys=True,indent=2);f.write("\n")
    print("Software-only Android editor UI qualification:", "PASS" if data["passed"] else "NOT QUALIFIED")
    print("Hardware qualified: false; system DocumentsUI picker qualified: false")
    return 0 if data["passed"] else 1

if __name__=="__main__":sys.exit(main())
