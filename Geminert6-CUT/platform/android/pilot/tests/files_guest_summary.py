"""Strict ordered marker parser. Never publish raw log or filenames/URIs."""
import argparse,json,pathlib,re
STAGES=("opt-in","actual-chooser-cancel","local-source","wrong-kind-refused","nonunit-refused","1d-half-save","1d-full-save","3d-half-save","3d-full-save","desk-reopen","cleanup")
PREFIX="CUT_FILES_PILOT_V1 "
def parse(text,rc):
    markers=[];code=[]
    for line in text.splitlines():
        if PREFIX in line:
            if not line.startswith(PREFIX):return {"passed":False,"observedStages":[],"actualDocumentsUi":False}
            markers.append(line[len(PREFIX):])
        if line.startswith("INSTRUMENTATION_CODE:"):
            code.append(line)
    expected=["picker=actual-system-documentsui"]+["stage="+p+" result=passed" for p in STAGES]+["overall=passed"]
    seen=[];failure=None
    if markers and markers[0]==expected[0]:
        for i,p in enumerate(STAGES,1):
            if i>=len(markers):break
            if markers[i]==expected[i]:seen.append(p)
            else:
                if markers[i]=="stage="+p+" result=failed":failure=p
                break
    ok=type(rc) is int and rc==0 and markers==expected and code==["INSTRUMENTATION_CODE: -1"] and not re.search(r"(?m)^INSTRUMENTATION_(FAILED|ABORTED|STATUS_CODE: -[12])",text)
    return {"passed":bool(ok),"observedStages":seen,"actualDocumentsUi":bool(ok),"firstFailedStage":failure}
def main():
    p=argparse.ArgumentParser();p.add_argument("--log",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True)
    p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    if not a.log.is_file() or a.log.is_symlink() or a.log.stat().st_size>1<<20:raise SystemExit("bounded private guest log required")
    result=parse(a.log.read_text(errors="replace"),a.exit_code)
    with a.out.open("x") as f:json.dump(result,f,sort_keys=True)
    return not result["passed"]
if __name__=="__main__":raise SystemExit(main())
