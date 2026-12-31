#!/usr/bin/env python3
"""Fixed-vocabulary evidence for the separate 720p30 software emulator lane."""
from __future__ import annotations
import argparse
import json
import pathlib
import re
import sys
from high_profile_summary import FAILURES,MAX_LOG

STAGES=("fixture","named-software","source-decode","v2-reopen","cancel-refusal",
        "native-render","fresh-output-decode","private-output-cleanup")
RESULTS=("passed","unsupported","failed","not-run")

def empty_case():
    return {"stages":{s:"not-observed" for s in STAGES},"result":"not-observed"}

def valid_case(case,audio):
    if not isinstance(case,dict) or set(case)!={"stages","result"}:return False
    st=case["stages"];result=case["result"]
    if not isinstance(st,dict) or set(st)!=set(STAGES) or result not in RESULTS:return False
    values=[st[k] for k in STAGES]
    if audio=="failed":
        return result=="not-run" and values==["not-observed"]*len(STAGES)
    if audio!="passed":return False
    if result=="passed":return values==["passed"]*len(STAGES)
    if result=="unsupported":return values==["passed","unsupported"]+["not-observed"]*(len(STAGES)-2)
    if result=="not-run":return values==["not-run"]+["not-observed"]*(len(STAGES)-1)
    if result=="failed":
        if values.count("failed")!=1:return False
        i=values.index("failed")
        return values[:i]==["passed"]*i and values[i+1:]==["not-observed"]*(len(STAGES)-i-1)
    return False

def semantic_valid(data):
    keys={"lane","hardwareQualified","audioRejection","cases","overallMarker","markersValid","resultCode",
          "instrumentExit","explicitFailure","passed"}
    if not isinstance(data,dict) or set(data)!=keys:return False
    if data["lane"]!="SOFTWARE_ONLY" or data["hardwareQualified"] is not False:return False
    cases=data["cases"];audio=data["audioRejection"]
    if not isinstance(cases,dict) or set(cases)!={"720p30"} or not valid_case(cases["720p30"],audio):return False
    complete=audio=="passed" and cases["720p30"]["result"]=="passed"
    expected=complete and data["resultCode"]=="-1" and data["instrumentExit"]==0 and data["explicitFailure"] is False
    return (data["markersValid"] is True and data["overallMarker"]==("passed" if complete else "failed")
            and data["resultCode"]==("-1" if complete else "0") and type(data["instrumentExit"]) is int
            and -255<=data["instrumentExit"]<=255 and type(data["explicitFailure"]) is bool
            and type(data["passed"]) is bool and data["passed"]==expected)

def summarize(text,code):
    case=empty_case();audio=overall=lane="not-observed";valid=True;si=0
    codes=[];fault=bool(FAILURES.search(text))
    for original in text.splitlines():
        line=original.strip()
        if re.fullmatch(r"INSTRUMENTATION_CODE: -?\d{1,4}",line):
            codes.append(line.split()[-1]);continue
        for prefix in ("INSTRUMENTATION_STATUS: stream=","INSTRUMENTATION_RESULT: stream="):
            if line.startswith(prefix):line=line[len(prefix):].strip();break
        if line.startswith("CUT_HP_V1"):valid=False;continue
        if not line.startswith("CUT_SW_V1"):continue
        if overall!="not-observed":valid=False;continue
        if line=="CUT_SW_V1 lane=SOFTWARE_ONLY" and lane=="not-observed" and audio=="not-observed":
            lane="SOFTWARE_ONLY";continue
        a=re.fullmatch(r"CUT_SW_V1 audio-rejection=(passed|failed)",line)
        c=re.fullmatch(r"CUT_SW_V1 case=720p30 stage=([a-z0-9-]+) result=(passed|unsupported|failed|not-run)",line)
        v=re.fullmatch(r"CUT_SW_V1 case=720p30 result=(passed|unsupported|failed|not-run)",line)
        o=re.fullmatch(r"CUT_SW_V1 overall=(passed|failed)",line)
        if a and lane=="SOFTWARE_ONLY" and audio=="not-observed" and si==0:audio=a.group(1);continue
        if c and audio=="passed" and case["result"]=="not-observed" and si<len(STAGES) and c.group(1)==STAGES[si] and all(case["stages"][s]=="passed" for s in STAGES[:si]):
            case["stages"][STAGES[si]]=c.group(2);si+=1;continue
        if v and audio in ("passed","failed") and case["result"]=="not-observed":
            case["result"]=v.group(1);valid=valid and valid_case(case,audio);continue
        if o and case["result"]!="not-observed":overall=o.group(1);continue
        valid=False
    complete=audio=="passed" and case["result"]=="passed"
    valid=valid and lane=="SOFTWARE_ONLY" and valid_case(case,audio) and overall==("passed" if complete else "failed") and len(codes)==1
    rc=codes[0] if len(codes)==1 and codes[0] in ("-1","0") else None
    passed=bool(valid and complete and rc=="-1" and code==0 and not fault)
    data={"lane":lane,"hardwareQualified":False,"audioRejection":audio,"cases":{"720p30":case},
          "overallMarker":overall,"markersValid":bool(valid),"resultCode":rc,
          "instrumentExit":code if type(code) is int and -255<=code<=255 else None,"explicitFailure":fault,"passed":passed}
    if not semantic_valid(data):data["markersValid"]=False;data["passed"]=False
    return data

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--log",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True);p.add_argument("--out",type=pathlib.Path,required=True)
    a=p.parse_args()
    try:
        if a.log.is_symlink() or not a.log.is_file() or a.log.stat().st_size>MAX_LOG:raise ValueError("unbounded log")
        data=summarize(a.log.read_text(errors="replace"),a.exit_code)
    except (OSError,ValueError):data=summarize("",a.exit_code)
    with a.out.open("x") as f:json.dump(data,f,sort_keys=True,indent=2);f.write("\n")
    print("Software-only emulator instrumentation:", "PASS" if data["passed"] else "NOT QUALIFIED")
    print("720p30",data["cases"]["720p30"]["result"])
    return 0 if data["passed"] else 1

if __name__=="__main__":sys.exit(main())
