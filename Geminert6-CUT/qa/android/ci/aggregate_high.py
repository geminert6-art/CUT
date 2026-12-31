#!/usr/bin/env python3
"""Owner-dispatched high-profile aggregate, independent of the frozen R0 gate."""
from __future__ import annotations
import argparse
import json
import pathlib
import sys

from aggregate import (approved_signing, boot_evidence, fixture_evidence, gate_diagnostics,
    is_sha, safe_json, source_evidence, status_rows, tool_evidence)
from high_profile_summary import CASES,STAGES,empty_case,semantic_valid
from verify_high_fixture import FIXTURES

HIGH_RUNNER="org.geminert6.cut.qualification/org.geminert6.cut.HighProfileNativeQualification"

def verified_high_fixtures(work,base):
    raw=safe_json(work/"high-fixtures.json")
    rows=raw.get("fixtures");safe={};ok=raw.get("passed") is True and isinstance(rows,dict) and set(rows)==set(FIXTURES)
    for name,(w,h,fps,n,tb,step) in FIXTURES.items():
        v=rows.get(name,{}) if isinstance(rows,dict) else {};v=v if isinstance(v,dict) else {}
        distinct=v.get("distinctFrames")
        row=(is_sha(v.get("sha256")) and v.get("width")==w and v.get("height")==h and v.get("fps")==fps and
            v.get("frames")==n and v.get("timeBaseDenominator")==tb and v.get("frameStep")==step and
            v.get("videoOnly") is True and v.get("color")=="bt709-limited-8bit" and v.get("actualDecodedProfileVerified") is True and
            type(distinct) is int and distinct==n and (v.get("temporalMarkerVerified") is True if name=="high-uhd240.mp4" else v.get("temporalMarkerVerified") is None))
        if name=="silent.mp4":
            row=row and base.get("fixtures",{}).get("silent.mp4",{}).get("sha256")==v.get("sha256")
        safe[name]={"width":w,"height":h,"fps":fps,"frames":n,"timeBaseDenominator":tb,"frameStep":step,
            "sha256":v.get("sha256") if is_sha(v.get("sha256")) else None,
            "distinctFrames":distinct if type(distinct) is int and 0<=distinct<=n else None,"temporalMarkerVerified":(v.get("temporalMarkerVerified") is True if name=="high-uhd240.mp4" else None),"actualDecodedProfileVerified":bool(row)}
        ok=ok and row
    return {"fixtures":safe,"passed":bool(ok)}

def high_gate(qualification,identity,signed):
    identity_ok=(type(identity.get("androidApi")) is int and identity["androidApi"]==34 and
        is_sha(signed.get("appSha256")) and is_sha(signed.get("testSha256")) and
        identity.get("appSha256")==signed["appSha256"] and identity.get("testSha256")==signed["testSha256"] and
        identity.get("mode")=="high-profile" and identity.get("postApkShaVerified") is True)
    sane=semantic_valid(qualification)
    if sane:
        q={k:qualification[k] for k in ("audioRejection","overallMarker","resultCode","instrumentExit","explicitFailure","markersValid")}
        q["cases"]={k:{"result":qualification["cases"][k]["result"],
            "stages":{step:qualification["cases"][k]["stages"][step] for step in STAGES}} for k in CASES}
    else:
        q={"audioRejection":"not-observed","overallMarker":"not-observed","resultCode":None,
            "instrumentExit":None,"explicitFailure":qualification.get("explicitFailure") is True,"markersValid":False,
            "cases":{k:empty_case() for k in CASES}}
    q["matchedApi34AndApkDigests"]=identity_ok
    q["passed"]=bool(sane and identity_ok and qualification["passed"] is True)
    # Valid status from an unmatched guest/unsigned pair is still not qualified.
    q["720p30Qualified"]=bool(sane and identity_ok and q["cases"]["720p30"]["result"]=="passed" and q["instrumentExit"]==0 and not q["explicitFailure"])
    q["2160p240Qualified"]=bool(sane and identity_ok and q["cases"]["2160p240"]["result"]=="passed" and q["instrumentExit"]==0 and not q["explicitFailure"])
    return q

def aggregate_high(work,exit_code,lock):
    phases=status_rows(work/"results.tsv")
    sign=safe_json(work/"signing.json")
    source=source_evidence(work);tools=tool_evidence(work,lock);boot=boot_evidence(work,lock);base=fixture_evidence(work)
    high=verified_high_fixtures(work,base)
    signature=approved_signing(sign) and sign.get("highProfileInstrumentationRunner")==HIGH_RUNNER
    gate=high_gate(safe_json(work/"qualification/qualification.json"),safe_json(work/"qualification/identity.json"),sign)
    prerequisite=bool(signature and source["sourceBytesAndModesUnchanged"] and tools["actualPinsVerified"] and boot["passed"] and base["passed"] and high["passed"])
    if not prerequisite or any(value!="passed" for key,value in phases.items() if key!="instrumentation"):
        gate["720p30Qualified"]=False;gate["2160p240Qualified"]=False;gate["passed"]=False
    passed=bool(exit_code==0 and all(v=="passed" for v in phases.values()) and prerequisite and gate["passed"])
    return {"scope":"CUT separate high-profile native disposable API34 x86_64 guest; synthetic clip trials only, not physical Android device / sustained rendering / full editor / SAF / release signing certification",
        "runner":"standard public GitHub-hosted Ubuntu 24.04 x86_64","phases":phases,"source":source,"tools":tools,
        "guest":boot,"fixtureMedia":base,"highProfileFixtureMedia":high,"signatureVerified":bool(signature),
        "appSha256":sign.get("appSha256") if is_sha(sign.get("appSha256")) else None,
        "testSha256":sign.get("testSha256") if is_sha(sign.get("testSha256")) else None,
        "qualification":gate,"qualificationDiagnostics":gate_diagnostics(work),"passed":passed}

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--work",type=pathlib.Path,required=True);p.add_argument("--out",type=pathlib.Path,required=True)
    p.add_argument("--exit-code",type=int,required=True);p.add_argument("--lock",type=pathlib.Path,default=pathlib.Path(__file__).resolve().parent/"pins.json")
    a=p.parse_args();data=aggregate_high(a.work,a.exit_code,a.lock)
    with a.out.open("x") as f:json.dump(data,f,sort_keys=True,indent=2);f.write("\n")
    print("Native high-profile qualification:", "PASS" if data["passed"] else "NOT QUALIFIED")
    for name in CASES:print(name,data["qualification"]["cases"][name]["result"])
    return 0 if data["passed"] else 1

if __name__=="__main__":sys.exit(main())
