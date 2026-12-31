#!/usr/bin/env python3
"""Independent software-only emulator development evidence. Never hardware qualification."""
from __future__ import annotations
import argparse
import json
import pathlib
import sys
from aggregate import (approved_signing,boot_evidence,fixture_evidence,gate_diagnostics,
    is_sha,safe_json,source_evidence,status_rows,tool_evidence)
from software_profile_summary import STAGES,empty_case,semantic_valid
SOFTWARE_RUNNER="org.geminert6.cut.qualification/org.geminert6.cut.SoftwareOnlyNativeQualification"

def software_gate(qualification,identity,signed):
    identity_ok=(type(identity.get("androidApi")) is int and identity["androidApi"]==34
        and is_sha(signed.get("appSha256")) and is_sha(signed.get("testSha256"))
        and identity.get("appSha256")==signed["appSha256"] and identity.get("testSha256")==signed["testSha256"]
        and identity.get("mode")=="software-only" and identity.get("postApkShaVerified") is True
        and signed.get("softwareOnlyInstrumentationRunner")==SOFTWARE_RUNNER)
    sane=semantic_valid(qualification)
    if sane:
        q={k:qualification[k] for k in ("lane","audioRejection","overallMarker","resultCode","instrumentExit","explicitFailure","markersValid")}
        case=qualification["cases"]["720p30"]
        q["cases"]={"720p30":{"result":case["result"],"stages":{s:case["stages"][s] for s in STAGES}}}
    else:
        q={"lane":"not-observed","audioRejection":"not-observed","overallMarker":"not-observed","resultCode":None,
           "instrumentExit":None,"explicitFailure":qualification.get("explicitFailure") is True,"markersValid":False,
           "cases":{"720p30":empty_case()}}
    q["matchedApi34AndApkDigests"]=identity_ok
    q["hardwareQualified"]=False
    q["passed"]=bool(sane and identity_ok and qualification["passed"] is True)
    q["720p30SoftwareOnlyQualified"]=q["passed"]
    return q

def aggregate_software(work,exit_code,lock):
    phases=status_rows(work/"results.tsv")
    sign=safe_json(work/"signing.json")
    source=source_evidence(work);tools=tool_evidence(work,lock);boot=boot_evidence(work,lock);fixture=fixture_evidence(work)
    signature=approved_signing(sign) and sign.get("softwareOnlyInstrumentationRunner")==SOFTWARE_RUNNER
    gate=software_gate(safe_json(work/"qualification/qualification.json"),safe_json(work/"qualification/identity.json"),sign)
    prerequisite=bool(signature and source["sourceBytesAndModesUnchanged"] and tools["actualPinsVerified"] and boot["passed"] and fixture["passed"])
    passed=bool(exit_code==0 and all(v=="passed" for v in phases.values()) and prerequisite and gate["passed"])
    if not passed:gate["passed"]=False;gate["720p30SoftwareOnlyQualified"]=False
    return {"scope":"CUT SOFTWARE_ONLY 720p30 disposable API34 x86_64 emulator synthetic development trial; not hardware, physical device, UHD, sustained rendering, full editor, SAF or release signing certification",
        "runner":"standard public GitHub-hosted Ubuntu 24.04 x86_64","phases":phases,"source":source,"tools":tools,
        "guest":boot,"fixtureMedia":fixture,"signatureVerified":bool(signature),
        "appSha256":sign.get("appSha256") if is_sha(sign.get("appSha256")) else None,
        "testSha256":sign.get("testSha256") if is_sha(sign.get("testSha256")) else None,
        "qualification":gate,"qualificationDiagnostics":gate_diagnostics(work),"passed":passed}

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--work",type=pathlib.Path,required=True);p.add_argument("--out",type=pathlib.Path,required=True)
    p.add_argument("--exit-code",type=int,required=True);p.add_argument("--lock",type=pathlib.Path,default=pathlib.Path(__file__).resolve().parent/"pins.json")
    a=p.parse_args();data=aggregate_software(a.work,a.exit_code,a.lock)
    with a.out.open("x") as f:json.dump(data,f,sort_keys=True,indent=2);f.write("\n")
    print("Software-only 720p30 emulator qualification:", "PASS" if data["passed"] else "NOT QUALIFIED")
    print("Hardware qualified: false")
    print("720p30",data["qualification"]["cases"]["720p30"]["result"])
    return 0 if data["passed"] else 1

if __name__=="__main__":sys.exit(main())
