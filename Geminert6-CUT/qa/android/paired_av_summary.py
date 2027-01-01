#!/usr/bin/env python3
"""Parse only the fixed schema for the hidden native software-pair test runner."""
import argparse
import json
import pathlib
import re
import sys
from high_profile_summary import FAILURES,MAX_LOG

STAGES=("qa-build","fixture","pair-admit","exact-reopen","cancel-stale","actual-render",
        "independent-audio","unsupported-input","preservation","cleanup")

def blank():
    return {"lane":"not-observed","stages":{s:"not-observed" for s in STAGES},
            "overallMarker":"not-observed","markersValid":False,"resultCode":None,"instrumentExit":None,
            "explicitFailure":False,"passed":False,"hardwareQualified":False,"physicalDeviceQualified":False,
            "ordinaryEditorQualified":False,"uhd240Qualified":False}

def shape(stages):
    if type(stages) is not dict or set(stages)!=set(STAGES):return False
    values=[stages[k] for k in STAGES]
    if values==["passed"]*len(STAGES):return True
    if values.count("failed")!=1:return False
    n=values.index("failed")
    return values==["passed"]*n+["failed"]+["not-observed"]*(len(values)-1-n)

def semantic_valid(v):
    if type(v) is not dict or set(v)!=set(blank()) or not shape(v["stages"]):return False
    if any(v[k] is not False for k in ("hardwareQualified","physicalDeviceQualified","ordinaryEditorQualified","uhd240Qualified")):return False
    complete=all(v["stages"][s]=="passed" for s in STAGES)
    return (v["lane"]=="SOFTWARE_ONLY" and v["markersValid"] is True
        and type(v["instrumentExit"]) is int and -255<=v["instrumentExit"]<=255
        and v["overallMarker"]==("passed" if complete else "failed") and v["resultCode"]==("-1" if complete else "0")
        and type(v["explicitFailure"]) is bool and type(v["passed"]) is bool
        and v["passed"]==(complete and v["instrumentExit"]==0 and not v["explicitFailure"]))

def summarize(text,rc):
    data=blank()
    data["instrumentExit"]=rc if type(rc) is int and -255<=rc<=255 else None
    data["explicitFailure"]=bool(FAILURES.search(text))
    valid=True;index=0;failed=False;codes=[]
    for line in text.splitlines():
        line=line.strip()
        if line.startswith("INSTRUMENTATION_CODE:"):
            codes.append(line.removeprefix("INSTRUMENTATION_CODE:").strip())
            if data["overallMarker"]=="not-observed":valid=False
            continue
        for prefix in ("INSTRUMENTATION_STATUS: stream=","INSTRUMENTATION_RESULT: stream="):
            if line.startswith(prefix):line=line[len(prefix):].strip();break
        if re.match(r"^CUT_[A-Z0-9_]+_V[0-9]+",line) and not line.startswith("CUT_PAIR_V1"):valid=False;continue
        if not line.startswith("CUT_PAIR_V1"):continue
        if data["overallMarker"]!="not-observed" or codes:valid=False;continue
        if line=="CUT_PAIR_V1 lane=SOFTWARE_ONLY" and not index and data["lane"]=="not-observed":
            data["lane"]="SOFTWARE_ONLY";continue
        st=re.fullmatch(r"CUT_PAIR_V1 stage=([a-z0-9-]+) result=(passed|failed)",line)
        ov=re.fullmatch(r"CUT_PAIR_V1 overall=(passed|failed)",line)
        if data["lane"]=="SOFTWARE_ONLY" and st and not failed and index<len(STAGES) and st.group(1)==STAGES[index]:
            data["stages"][STAGES[index]]=st.group(2);index+=1;failed=st.group(2)=="failed";continue
        if data["lane"]=="SOFTWARE_ONLY" and ov and (failed or index==len(STAGES)):
            data["overallMarker"]=ov.group(1);continue
        valid=False
    data["resultCode"]=codes[0] if len(codes)==1 and codes[0] in ("-1","0") else None
    data["markersValid"]=valid
    data["passed"]=bool(valid and index==len(STAGES) and not failed and data["overallMarker"]=="passed" and data["resultCode"]=="-1" and rc==0 and not data["explicitFailure"])
    if not semantic_valid(data):data["markersValid"]=False;data["passed"]=False
    return data

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--log",type=pathlib.Path,required=True)
    p.add_argument("--exit-code",type=int,required=True);p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    try:
        if not a.log.is_file() or a.log.is_symlink() or a.log.stat().st_size>MAX_LOG:raise ValueError("bounded regular log required")
        report=summarize(a.log.read_text(errors="replace"),a.exit_code)
    except (OSError,ValueError):report=summarize("",a.exit_code)
    with a.out.open("x") as f:json.dump(report,f,sort_keys=True,indent=2);f.write("\n")
    print("Isolated software-pair instrumentation:","PASS" if report["passed"] else "NOT QUALIFIED")
    for s in STAGES:print(s,report["stages"][s])
    return 0 if report["passed"] else 1
if __name__=="__main__":sys.exit(main())
