"""Distinct ordered actual editable 3D readbacks and synthetic picker result evidence."""
import argparse,json,pathlib
from high_profile_summary import FAILURES,MAX_LOG
STAGES=("opt-in","paired-source","picker-validation","typed-grade-reopen","cancel-render","half-readback","stale-grade-refusal","full-render-reopen","verified-save-readback","source-preserved","cleanup")
READBACK={"half-readback":50,"verified-save-readback":100}
PREFIX="CUT_CUBE3D_UI_V1 "
FALSE=("ordinaryEditorQualified","hardwareQualified","physicalDeviceQualified","uhd240Qualified","realSystemPickerQualified")
def expected():
    rows=["lane=SOFTWARE_ONLY","picker=synthetic-result"]
    for s in STAGES:
        if s in READBACK:rows.append(f"readback strength={READBACK[s]} frames=40 colorComponents=3840 stereoPairs=64000 channels=2")
        rows.append("stage="+s+" result=passed")
    return rows+["overall=passed","instrument-code=-1"]
def summarize(text,rc):
    observed=[]
    for line in text.splitlines():
        line=line.strip()
        for h in ("INSTRUMENTATION_STATUS: stream=","INSTRUMENTATION_RESULT: stream="):
            if line.startswith(h):line=line[len(h):].strip();break
        if line.startswith("CUT_"):observed.append(line[len(PREFIX):] if line.startswith(PREFIX) else "wrong-runner")
        elif line.startswith("INSTRUMENTATION_CODE:"):observed.append("instrument-code="+line.split(":",1)[1].strip())
    desired=expected();i=0
    while i<min(len(desired),len(observed)) and desired[i]==observed[i]:i+=1
    stages={s:"passed" if "stage="+s+" result=passed" in desired[:i] else "not-observed" for s in STAGES}
    pending=[s for s in STAGES if stages[s]!="passed"]
    if pending and i<len(observed) and observed[i]=="stage="+pending[0]+" result=failed":stages[pending[0]]="failed"
    readbacks={str(k):{"frames":40,"colorComponents":3840,"stereoPairs":64000,"channels":2} for s,k in READBACK.items() if stages[s]=="passed"}
    complete=observed==desired
    return {"passed":bool(type(rc) is int and rc==0 and complete and not FAILURES.search(text)),"stages":stages,"readbacks":readbacks,
            "lane":"SOFTWARE_ONLY" if i>0 else "not-observed","picker":"synthetic-result" if i>=2 else "not-observed",
            "completeOrderedEvidence":complete,"explicitFailure":bool(FAILURES.search(text)),
            "instrumentExit":rc if type(rc) is int and -255<=rc<=255 else None,"resultCode":"-1" if observed and observed[-1]=="instrument-code=-1" else None,**dict.fromkeys(FALSE,False)}
def success(v):
    good=summarize("\n".join(PREFIX+x if not x.startswith("instrument-code=") else "INSTRUMENTATION_CODE: -1" for x in expected()),0)
    return json.dumps(v,sort_keys=True)==json.dumps(good,sort_keys=True)
def sanitized(v):
    if success(v):return dict(v)
    result=summarize("",None)
    if type(v) is dict and type(v.get("stages")) is dict:
        for s in STAGES:
            value=v["stages"].get(s)
            if value=="passed":result["stages"][s]="passed"
            elif value=="failed":result["stages"][s]="failed";break
            else:break
    return result
def main():
    p=argparse.ArgumentParser();p.add_argument("--log",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True);p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    try:
        if not a.log.is_file() or a.log.is_symlink() or a.log.stat().st_size>MAX_LOG:raise ValueError()
        result=summarize(a.log.read_text(errors="replace"),a.exit_code)
    except(ValueError,OSError):result=summarize("",None)
    with a.out.open("x") as f:json.dump(result,f,indent=2);f.write("\n")
    print("Editable 3D guest:","PASS" if result["passed"] else "NOT QUALIFIED");return not result["passed"]
if __name__=="__main__":raise SystemExit(main())
