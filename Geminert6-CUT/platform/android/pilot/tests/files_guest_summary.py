"""Strict ordered marker parser. Never publish raw log or filenames/URIs."""
import argparse,json,pathlib,re
STAGES=("opt-in","actual-chooser-cancel","local-source","original-review","wrong-kind-refused","nonunit-refused","1d-half-review","1d-half-save","1d-full-save","3d-half-save","3d-full-save","desk-reopen","cleanup")
PREFIX="CUT_FILES_PILOT_V1 "
STEPS=("stage-entry","desk-launch","desk-ready","pilot-entry","pilot-confirm","pilot-resume","pilot-enter","pilot-ready","opt-in-controls",
    "picker-button","picker-open","picker-cancel","picker-cancel-return","picker-selection-return","picker-cancel-status","picker-drawer","picker-root","picker-folder","picker-file",
    "source-cancel-controls","source-import-status","source-import-controls","refusal-status","refusal-controls","grade-selected-status","grade-strength",
    "grade-apply","grade-saved-status","grade-saved-controls","grade-reopen-controls","lab-close","render-start","render-cancel","render-cancel-status",
    "render-verified-status","render-controls","render-reopen-status","render-reopen-controls","save-cancel-controls","save-filename","save-click","save-create-return","save-verified-status",
    "saved-controls","desk-reopen-controls","desk-close","review-ready","review-play","review-observed","review-release","review-explicit-stop","review-close-active","review-reopened-controls")
REASONS=("contract","timeout","button-unavailable","button-offscreen","click-not-performed","tree-bound","ambiguous-widget","widget-disappeared","unexpected-exception","ambiguous-directory-list","directory-list-not-observed","ambiguous-document-row","document-row-not-actionable","document-row-not-observed","cancel-unexpected-window","cancel-back-refused","cancel-exhausted","save-replace-action-visible","save-form-visible","root-list-not-observed","root-row-not-observed","ambiguous-root-list","ambiguous-root-row","root-row-not-actionable","root-stale-window","root-click-refused","root-window-changed")
STATUSES=("unavailable","wrong-kind","invalid-one-d","invalid-three-d","document-refused","authority-refused","provider-unverified","grant-refused",
    "protected-contract-refused","curve-classifier-refused","other-stop","picker-cancelled","source-imported","validated-one-d","validated-three-d",
    "validating-curve","importing","saving-grade","grade-saved","rendering","cancelling","render-verified","recovered-output","recovered-grade","publishing",
    "output-saved","ready","other","review-ready","review-checking","review-preparing","review-starting","review-advancing","review-completed",
    "review-timeout","review-private-unavailable","review-unavailable","review-surface-unavailable","review-unsupported","review-decoder-unavailable",
    "review-progress-not-observed","review-prepare-refused","review-interrupted","review-identity-changed")
WINDOWS=("unavailable","none","documentsui","target","other")
def sanitize_diagnostic(value,stage):
    if not isinstance(value,dict) or set(value)!={"stage","step","reason","status","window"}:return None
    if stage not in STAGES or value["stage"]!=stage or value["step"] not in STEPS or value["reason"] not in REASONS or value["status"] not in STATUSES or value["window"] not in WINDOWS:return None
    return {key:value[key] for key in ("stage","step","reason","status","window")}
def decode_diagnostic(line,stage):
    m=re.fullmatch(r"failure stage=([a-z0-9-]+) step=([a-z0-9-]+) reason=([a-z0-9-]+) status=([a-z0-9-]+) window=([a-z0-9-]+)",line)
    if not m:return None
    return sanitize_diagnostic(dict(zip(("stage","step","reason","status","window"),m.groups())),stage)
def parse(text,rc):
    markers=[];code=[]
    for line in text.splitlines():
        if PREFIX in line:
            if not line.startswith(PREFIX):return {"passed":False,"observedStages":[],"actualDocumentsUi":False,"firstFailedStage":None,"failureDiagnostic":None}
            markers.append(line[len(PREFIX):])
        if line.startswith("INSTRUMENTATION_CODE:"):
            code.append(line)
    expected=["picker=actual-system-documentsui"]+["stage="+p+" result=passed" for p in STAGES]+["overall=passed"]
    seen=[];failure=None;diagnostic=None
    if markers and markers[0]==expected[0]:
        for i,p in enumerate(STAGES,1):
            if i>=len(markers):break
            if markers[i]==expected[i]:seen.append(p)
            else:
                if markers[i]=="stage="+p+" result=failed":
                    failure=p
                    # Exactly one bounded reason after this failed stage and
                    # before the explicit failed terminal marker.
                    if len(markers)==i+3 and markers[-1]=="overall=failed":diagnostic=decode_diagnostic(markers[i+1],p)
                break
    ok=type(rc) is int and rc==0 and markers==expected and code==["INSTRUMENTATION_CODE: -1"] and not re.search(r"(?m)^INSTRUMENTATION_(FAILED|ABORTED|STATUS_CODE: -[12])",text)
    return {"passed":bool(ok),"observedStages":seen,"actualDocumentsUi":bool(ok),"firstFailedStage":failure,"failureDiagnostic":diagnostic}
def main():
    p=argparse.ArgumentParser();p.add_argument("--log",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True)
    p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    if not a.log.is_file() or a.log.is_symlink() or a.log.stat().st_size>1<<20:raise SystemExit("bounded private guest log required")
    result=parse(a.log.read_text(errors="replace"),a.exit_code)
    with a.out.open("x") as f:json.dump(result,f,sort_keys=True)
    return not result["passed"]
if __name__=="__main__":raise SystemExit(main())
