"""Fail-closed distinct native 3D RGB lattice test gate."""
import argparse,json,pathlib
from high_profile_summary import FAILURES,MAX_LOG
STAGES=("scope","admit-cube","paired-trim","cancel-stale","half-render-readback","full-render-readback","preservation","cleanup")
READBACK={"half-render-readback":50,"full-render-readback":100}
PREFIX="CUT_CUBE3D_V1 "
FALSE=("ordinaryEditorQualified","hardwareQualified","physicalDeviceQualified","uhd240Qualified","realPickerQualified","editable3dUiQualified")
def expected():
    rows=["lane=SOFTWARE_ONLY"]
    for s in STAGES:
        if s in READBACK:rows.append(f"readback strength={READBACK[s]} frames=40 colorComponents=3840 stereoPairs=64000 channels=2")
        rows.append("stage="+s+" result=passed")
    return rows+["overall=passed","instrument-code=-1"]
def summarize(text,rc):
    found=[]
    for raw in text.splitlines():
        line=raw.strip()
        for h in ("INSTRUMENTATION_STATUS: stream=","INSTRUMENTATION_RESULT: stream="):
            if line.startswith(h):line=line[len(h):].strip();break
        if line.startswith("CUT_"):found.append(line[len(PREFIX):] if line.startswith(PREFIX) else "wrong-runner")
        elif line.startswith("INSTRUMENTATION_CODE:"):found.append("instrument-code="+line.split(":",1)[1].strip())
    want=expected();n=0
    while n<min(len(found),len(want)) and found[n]==want[n]:n+=1
    stages={s:"passed" if "stage="+s+" result=passed" in want[:n] else "not-observed" for s in STAGES}
    rest=[s for s in STAGES if stages[s]!="passed"]
    if rest and n<len(found) and found[n]=="stage="+rest[0]+" result=failed":stages[rest[0]]="failed"
    readbacks={str(v):{"frames":40,"colorComponents":3840,"stereoPairs":64000,"channels":2} for s,v in READBACK.items() if stages[s]=="passed"}
    complete=found==want
    return {"passed":type(rc) is int and rc==0 and complete and not FAILURES.search(text),"completeOrderedEvidence":complete,
            "stages":stages,"readbacks":readbacks,"lane":"SOFTWARE_ONLY" if n else "not-observed","explicitFailure":bool(FAILURES.search(text)),
            "instrumentExit":rc if type(rc) is int and -255<=rc<=255 else None,"resultCode":"-1" if found and found[-1]=="instrument-code=-1" else None,
            **dict.fromkeys(FALSE,False)}
def successful(v):
    good=summarize("\n".join(PREFIX+x if not x.startswith("instrument-code=") else "INSTRUMENTATION_CODE: -1" for x in expected()),0)
    return json.dumps(v,sort_keys=True)==json.dumps(good,sort_keys=True)
def sanitized(v):
    if successful(v):return dict(v)
    report=summarize("",None)
    if type(v) is dict and type(v.get("stages")) is dict:
        for s in STAGES:
            value=v["stages"].get(s)
            if value=="passed":report["stages"][s]="passed"
            elif value=="failed":report["stages"][s]="failed";break
            else:break
    return report
def main():
    p=argparse.ArgumentParser();p.add_argument("--log",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True);p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    try:
        if not a.log.is_file() or a.log.is_symlink() or a.log.stat().st_size>MAX_LOG:raise ValueError()
        v=summarize(a.log.read_text(errors="replace"),a.exit_code)
    except(ValueError,OSError):v=summarize("",None)
    with a.out.open("x") as f:json.dump(v,f,indent=2);f.write("\n")
    print("Isolated 3D RGB lattice guest:","PASS" if v["passed"] else "NOT QUALIFIED");return not v["passed"]
if __name__=="__main__":raise SystemExit(main())
