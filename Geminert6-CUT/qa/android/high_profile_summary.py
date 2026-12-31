#!/usr/bin/env python3
"""Strict bounded aggregate for CUT's separate native high-profile instrumentation."""
from __future__ import annotations
import argparse
import json
import pathlib
import re
import sys

CASES=("720p30","2160p240")
STAGES=("fixture","named-hardware","source-decode","v2-reopen","cancel-refusal",
        "native-render","fresh-output-decode","private-output-cleanup")
RESULTS=("passed","unsupported","failed","not-run")
MAX_LOG=1<<20
FAILURES=re.compile(r"INSTRUMENTATION_FAILED|INSTRUMENTATION_ABORTED|Process crashed|FATAL EXCEPTION|shortMsg=|Error: Unable to find instrumentation",re.I)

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
        return values.count("failed")==1 and all(v=="passed" for v in values[:values.index("failed")]) and all(v=="not-observed" for v in values[values.index("failed")+1:])
    return False

def semantic_valid(data):
    if not isinstance(data,dict) or set(data)!={"audioRejection","cases","overallMarker","markersValid","resultCode","instrumentExit","explicitFailure","passed"}:
        return False
    cases=data["cases"];audio=data["audioRejection"]
    if audio not in ("passed","failed") or not isinstance(cases,dict) or set(cases)!=set(CASES):return False
    if not all(valid_case(cases[k],audio) for k in CASES):return False
    complete=audio=="passed" and all(cases[k]["result"]=="passed" for k in CASES)
    if data["overallMarker"]!=("passed" if complete else "failed"):return False
    expected=complete and data["resultCode"]=="-1" and data["instrumentExit"]==0 and data["explicitFailure"] is False
    return data["markersValid"] is True and type(data["instrumentExit"]) is int and -255<=data["instrumentExit"]<=255 and type(data["explicitFailure"]) is bool and data["resultCode"]==("-1" if complete else "0") and type(data["passed"]) is bool and data["passed"]==expected

def summarize(text,code):
    cases={k:empty_case() for k in CASES}
    audio="not-observed";overall="not-observed";markers=True;ci=0;si=0
    codes=[];fault=bool(FAILURES.search(text))
    for original in text.splitlines():
        line=original.strip()
        if re.fullmatch(r"INSTRUMENTATION_CODE: -?\d{1,4}",line):
            codes.append(line.split()[-1]);continue
        for prefix in ("INSTRUMENTATION_STATUS: stream=","INSTRUMENTATION_RESULT: stream="):
            if line.startswith(prefix):line=line[len(prefix):].strip();break
        if not line.startswith("CUT_HP_V1"):continue
        if overall!="not-observed":markers=False;continue
        a=re.fullmatch(r"CUT_HP_V1 audio-rejection=(passed|failed)",line)
        c=re.fullmatch(r"CUT_HP_V1 case=(720p30|2160p240) stage=([a-z0-9-]+) result=(passed|unsupported|failed|not-run)",line)
        v=re.fullmatch(r"CUT_HP_V1 case=(720p30|2160p240) result=(passed|unsupported|failed|not-run)",line)
        o=re.fullmatch(r"CUT_HP_V1 overall=(passed|failed)",line)
        if a and audio=="not-observed" and ci==0 and si==0:audio=a.group(1);continue
        if c and audio=="passed" and ci<len(CASES) and c.group(1)==CASES[ci] and si<len(STAGES) and c.group(2)==STAGES[si] and all(cases[CASES[ci]]["stages"][s]=="passed" for s in STAGES[:si]):
            cases[CASES[ci]]["stages"][STAGES[si]]=c.group(3);si+=1;continue
        if v and audio in ("passed","failed") and ci<len(CASES) and v.group(1)==CASES[ci]:
            cases[CASES[ci]]["result"]=v.group(2)
            if not valid_case(cases[CASES[ci]],audio):markers=False
            ci+=1;si=0;continue
        if o and ci==len(CASES):overall=o.group(1);continue
        markers=False
    complete=audio=="passed" and all(cases[k]["result"]=="passed" for k in CASES)
    markers=markers and ci==len(CASES) and overall==("passed" if complete else "failed") and len(codes)==1
    rc=codes[0] if len(codes)==1 and codes[0] in ("-1","0") else None
    passed=bool(markers and complete and rc=="-1" and code==0 and not fault)
    data={"audioRejection":audio,"cases":cases,"overallMarker":overall,"markersValid":bool(markers),
          "resultCode":rc,"instrumentExit":code if type(code) is int and -255<=code<=255 else None,
          "explicitFailure":fault,"passed":passed}
    if not semantic_valid(data):data["markersValid"]=False;data["passed"]=False
    return data

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--log",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True);p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    try:
        if a.log.is_symlink() or not a.log.is_file() or a.log.stat().st_size>MAX_LOG:raise ValueError("unbounded log")
        data=summarize(a.log.read_text(errors="replace"),a.exit_code)
    except (OSError,ValueError):data=summarize("",a.exit_code)
    with a.out.open("x") as f:json.dump(data,f,sort_keys=True,indent=2);f.write("\n")
    print("High-profile instrumentation:", "PASS" if data["passed"] else "NOT QUALIFIED")
    for k in CASES:print(k,data["cases"][k]["result"])
    return 0 if data["passed"] else 1
if __name__=="__main__":sys.exit(main())
