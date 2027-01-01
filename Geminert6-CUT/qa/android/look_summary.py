"""Bounded, fail-closed evidence for the isolated 720p30 .cube software test."""
import argparse, json, pathlib
from high_profile_summary import FAILURES,MAX_LOG
STAGES=("scope","independent-fixtures","pair-and-trim","reject-and-cancel","actual-render","fresh-color-readback","fresh-stereo-readback","original-preserved","cleanup")
PREFIX="CUT_LOOK_V1 "
MARKS={"fresh-color-readback":"readback frames=40 colorComponents=3840","fresh-stereo-readback":"readback stereoPairs=64000 channels=2"}
FALSE_FIELDS=("ordinaryEditorQualified","hardwareQualified","physicalDeviceQualified","uhd240Qualified","threeDimensionalLutQualified")
def expected():
    lines=["lane=SOFTWARE_ONLY"]
    for stage in STAGES:
        if stage in MARKS:lines.append(MARKS[stage])
        lines.append("stage="+stage+" result=passed")
    return lines+["overall=passed","instrument-code=-1"]
def summarize(text,rc):
    entries=[]
    for raw in text.splitlines():
        line=raw.strip()
        for h in ("INSTRUMENTATION_STATUS: stream=","INSTRUMENTATION_RESULT: stream="):
            if line.startswith(h):line=line[len(h):].strip();break
        if line.startswith("CUT_"):
            entries.append(line[len(PREFIX):] if line.startswith(PREFIX) else "wrong-runner")
        elif line.startswith("INSTRUMENTATION_CODE:"):
            entries.append("instrument-code="+line.split(":",1)[1].strip())
    wanted=expected();i=0
    while i<min(len(entries),len(wanted)) and entries[i]==wanted[i]:i+=1
    prefix=wanted[:i];stages={s:"passed" if "stage="+s+" result=passed" in prefix else "not-observed" for s in STAGES}
    remaining=[s for s in STAGES if stages[s]!="passed"]
    if remaining and i<len(entries) and entries[i]=="stage="+remaining[0]+" result=failed":stages[remaining[0]]="failed"
    color=stages["fresh-color-readback"]=="passed";audio=stages["fresh-stereo-readback"]=="passed"
    return {"passed":type(rc) is int and rc==0 and entries==wanted and not FAILURES.search(text),
            "stages":stages,"frames":40 if color else None,"checkedColorComponents":3840 if color else None,
            "stereoPairs":64000 if audio else None,"lane":"SOFTWARE_ONLY" if i>0 else "not-observed",
            "completeOrderedEvidence":entries==wanted,"explicitFailure":bool(FAILURES.search(text)),
            "instrumentExit":rc if type(rc) is int and -255<=rc<=255 else None,
            "resultCode":"-1" if entries and entries[-1]=="instrument-code=-1" else None,**dict.fromkeys(FALSE_FIELDS,False)}
def successful(v):
    match=summarize("\n".join(PREFIX+x if not x.startswith("instrument-code=") else "INSTRUMENTATION_CODE: -1" for x in expected()),0)
    # JSON equality is type sensitive, including false versus 0, and excludes injected fields.
    return json.dumps(v,sort_keys=True)==json.dumps(match,sort_keys=True)
def sanitize(v):
    if successful(v):return dict(v)
    blank=summarize("",None)
    if type(v) is dict and type(v.get("stages")) is dict:
        for s in STAGES:
            value=v["stages"].get(s)
            if value=="passed":blank["stages"][s]="passed"
            elif value=="failed":blank["stages"][s]="failed";break
            else:break
    return blank
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--log",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True);p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    try:
        if not a.log.is_file() or a.log.is_symlink() or a.log.stat().st_size>MAX_LOG:raise ValueError()
        v=summarize(a.log.read_text(errors="replace"),a.exit_code)
    except (ValueError,OSError):v=summarize("",None)
    with a.out.open("x") as f:json.dump(v,f,indent=2);f.write("\n")
    print("Isolated software look:","PASS" if v["passed"] else "NOT QUALIFIED")
    return not v["passed"]
if __name__=="__main__":raise SystemExit(main())
