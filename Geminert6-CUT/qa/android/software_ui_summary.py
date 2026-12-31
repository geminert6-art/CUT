#!/usr/bin/env python3
"""Strict fixed-vocabulary evidence for actual software-only Activity execution.
Synthetic document results are explicitly not system picker qualification."""
from __future__ import annotations
import argparse
import json
import pathlib
import re
import sys
from high_profile_summary import FAILURES,MAX_LOG

STAGES=("qa-build","activity-launch","audio-refusal","silent-import","exact-trim","project-reopen",
        "private-preview","native-render","receipt-reopen","failed-save-retains","verified-save","private-output-cleanup")

def blank():
    return {"lane":"not-observed","picker":"not-observed","stages":{k:"not-observed" for k in STAGES},
            "overallMarker":"not-observed","markersValid":False,"resultCode":None,"instrumentExit":None,
            "explicitFailure":False,"passed":False,"hardwareQualified":False,"systemPickerQualified":False}

def valid_stages(stages):
    if not isinstance(stages,dict) or set(stages)!=set(STAGES):return False
    values=[stages[k] for k in STAGES]
    if values==["passed"]*len(STAGES):return True
    if values.count("failed")!=1:return False
    i=values.index("failed")
    return values[:i]==["passed"]*i and values[i+1:]==["not-observed"]*(len(STAGES)-i-1)

def semantic_valid(v):
    if not isinstance(v,dict) or set(v)!=set(blank()):return False
    if v["lane"]!="SOFTWARE_ONLY" or v["picker"]!="synthetic-result" or v["hardwareQualified"] is not False or v["systemPickerQualified"] is not False:return False
    if not valid_stages(v["stages"]):return False
    complete=all(v["stages"][k]=="passed" for k in STAGES)
    expected=complete and v["resultCode"]=="-1" and v["instrumentExit"]==0 and v["explicitFailure"] is False
    return (v["markersValid"] is True and v["overallMarker"]==("passed" if complete else "failed")
        and v["resultCode"]==("-1" if complete else "0") and type(v["instrumentExit"]) is int and -255<=v["instrumentExit"]<=255
        and type(v["explicitFailure"]) is bool and type(v["passed"]) is bool and v["passed"]==expected)

def summarize(text,code):
    data=blank();valid=True;index=0;codes=[];terminal=False
    data["explicitFailure"]=bool(FAILURES.search(text))
    data["instrumentExit"]=code if type(code) is int and -255<=code<=255 else None
    for original in text.splitlines():
        line=original.strip()
        if re.fullmatch(r"INSTRUMENTATION_CODE: -?\d{1,4}",line):
            codes.append(line.split()[-1]);continue
        for p in ("INSTRUMENTATION_STATUS: stream=","INSTRUMENTATION_RESULT: stream="):
            if line.startswith(p):line=line[len(p):].strip();break
        if line.startswith(("CUT_HP_V1","CUT_SW_V1")):valid=False;continue
        if not line.startswith("CUT_UI_V1"):continue
        if data["overallMarker"]!="not-observed":valid=False;continue
        if line=="CUT_UI_V1 lane=SOFTWARE_ONLY" and data["lane"]=="not-observed" and index==0 and data["picker"]=="not-observed":
            data["lane"]="SOFTWARE_ONLY";continue
        if line=="CUT_UI_V1 picker=synthetic-result" and data["lane"]=="SOFTWARE_ONLY" and data["picker"]=="not-observed" and index==0:
            data["picker"]="synthetic-result";continue
        stage=re.fullmatch(r"CUT_UI_V1 stage=([a-z0-9-]+) result=(passed|failed)",line)
        overall=re.fullmatch(r"CUT_UI_V1 overall=(passed|failed)",line)
        if stage and data["picker"]=="synthetic-result" and not terminal and index<len(STAGES) and stage.group(1)==STAGES[index]:
            result=stage.group(2);data["stages"][STAGES[index]]=result;index+=1;terminal=result=="failed";continue
        if overall and data["picker"]=="synthetic-result" and (terminal or index==len(STAGES)):
            data["overallMarker"]=overall.group(1);continue
        valid=False
    complete=all(data["stages"][k]=="passed" for k in STAGES)
    data["resultCode"]=codes[0] if len(codes)==1 and codes[0] in ("-1","0") else None
    data["markersValid"]=bool(valid and data["lane"]=="SOFTWARE_ONLY" and data["picker"]=="synthetic-result" and
        valid_stages(data["stages"]) and data["overallMarker"]==("passed" if complete else "failed") and len(codes)==1)
    data["passed"]=bool(data["markersValid"] and complete and data["resultCode"]=="-1" and code==0 and not data["explicitFailure"])
    if not semantic_valid(data):data["markersValid"]=False;data["passed"]=False
    return data

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--log",type=pathlib.Path,required=True)
    p.add_argument("--exit-code",type=int,required=True);p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    try:
        if not a.log.is_file() or a.log.is_symlink() or a.log.stat().st_size>MAX_LOG:raise ValueError("unbounded log")
        data=summarize(a.log.read_text(errors="replace"),a.exit_code)
    except (OSError,ValueError):data=summarize("",a.exit_code)
    with a.out.open("x") as f:json.dump(data,f,sort_keys=True,indent=2);f.write("\n")
    print("Software-only UI instrumentation:", "PASS" if data["passed"] else "NOT QUALIFIED")
    for stage in STAGES:print(stage,data["stages"][stage])
    return 0 if data["passed"] else 1

if __name__=="__main__":sys.exit(main())
