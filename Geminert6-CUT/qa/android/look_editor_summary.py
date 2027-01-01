"""Fail-closed ordered guest evidence for the editable paired color lab."""
import argparse,json,pathlib
from high_profile_summary import FAILURES,MAX_LOG
STAGES=("opt-in","paired-source","picker-validation","typed-grade-reopen","cancel-render","bypass-readback","stale-grade-refusal","half-render-reopen","verified-save-readback","source-preserved","cleanup")
PREFIX="CUT_LOOK_UI_V1 "
READBACK={ "bypass-readback":0,"verified-save-readback":50 }
FALSE=("realSystemPickerQualified","ordinaryEditorQualified","hardwareQualified","physicalDeviceQualified","uhd240Qualified","threeDimensionalLutQualified")
def expected():
    marks=["lane=SOFTWARE_ONLY","picker=synthetic-result"]
    for phase in STAGES:
        if phase in READBACK:marks.append(f"readback strength={READBACK[phase]} frames=40 colorComponents=3840 stereoPairs=64000 channels=2")
        marks.append("stage="+phase+" result=passed")
    return marks+["overall=passed","instrument-code=-1"]
def summarize(text,rc):
    rows=[]
    for line in text.splitlines():
        line=line.strip()
        for key in ("INSTRUMENTATION_STATUS: stream=","INSTRUMENTATION_RESULT: stream="):
            if line.startswith(key):line=line[len(key):].strip();break
        if line.startswith("CUT_"):rows.append(line[len(PREFIX):] if line.startswith(PREFIX) else "wrong-runner")
        elif line.startswith("INSTRUMENTATION_CODE:"):rows.append("instrument-code="+line.split(":",1)[1].strip())
    want=expected();n=0
    while n<min(len(want),len(rows)) and want[n]==rows[n]:n+=1
    st={s:"passed" if "stage="+s+" result=passed" in want[:n] else "not-observed" for s in STAGES}
    pending=[s for s in STAGES if st[s]!="passed"]
    if pending and n<len(rows) and rows[n]=="stage="+pending[0]+" result=failed":st[pending[0]]="failed"
    complete=rows==want
    verified={str(v):{"frames":40,"colorComponents":3840,"stereoPairs":64000,"channels":2} for s,v in READBACK.items() if st[s]=="passed"}
    return {"passed":type(rc) is int and rc==0 and complete and not FAILURES.search(text),"stages":st,"readbacks":verified,
            "lane":"SOFTWARE_ONLY" if n else "not-observed","picker":"synthetic-result" if n>=2 else "not-observed",
            "completeOrderedEvidence":complete,"explicitFailure":bool(FAILURES.search(text)),"instrumentExit":rc if type(rc) is int and -255<=rc<=255 else None,
            "resultCode":"-1" if rows and rows[-1]=="instrument-code=-1" else None,**dict.fromkeys(FALSE,False)}
def success(v):
    good=summarize("\n".join(PREFIX+x if not x.startswith("instrument-code=") else "INSTRUMENTATION_CODE: -1" for x in expected()),0)
    return json.dumps(v,sort_keys=True)==json.dumps(good,sort_keys=True)
def sanitized(v):
    if success(v):return dict(v)
    fail=summarize("",None)
    if type(v) is dict and type(v.get("stages")) is dict:
        for s in STAGES:
            seen=v["stages"].get(s)
            if seen=="passed":fail["stages"][s]="passed"
            elif seen=="failed":fail["stages"][s]="failed";break
            else:break
    return fail
def main():
    p=argparse.ArgumentParser();p.add_argument("--log",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True);p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    try:
        if not a.log.is_file() or a.log.is_symlink() or a.log.stat().st_size>MAX_LOG:raise ValueError()
        v=summarize(a.log.read_text(errors="replace"),a.exit_code)
    except(ValueError,OSError):v=summarize("",None)
    with a.out.open("x") as f:json.dump(v,f,indent=2);f.write("\n")
    print("Editable paired look software gate:","PASS" if v["passed"] else "NOT QUALIFIED");return not v["passed"]
if __name__=="__main__":raise SystemExit(main())
