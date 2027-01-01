"""Parse one actual instrumentation run. Synthetic host tests of this parser are NOT Android runtime evidence."""
import argparse, json, pathlib, re
from high_profile_summary import FAILURES, MAX_LOG

STAGES=("opt-in","picker-cancel","paired-import","unsupported-preserved","exact-trim","reopen","cancel-render","actual-render","verified-preview","receipt-reopen","source-no-overwrite","failed-save-retains","verified-save","independent-readback","stale-output-refused","cleanup")
HOST=("apk-preflight","guest-preflight","fresh-target","install-app","install-test","runner-registration","capture-instrumentation","native-result","post-apk-sha","record-identity")
PREFIX="CUT_PAIR_UI_V1 "

def summarize(log, rc):
    wanted=["lane=SOFTWARE_ONLY","picker=synthetic-result"]
    for phase in STAGES:
        if phase=="independent-readback": wanted.append("verified frames=40 stereoPairs=64000")
        wanted.append("stage="+phase+" result=passed")
    wanted+=["overall=passed","instrument-code=-1"]
    entries=[]
    for ln in log.splitlines():
        line=ln.strip()
        for header in ("INSTRUMENTATION_STATUS: stream=","INSTRUMENTATION_RESULT: stream="):
            if line.startswith(header):line=line[len(header):].strip();break
        if re.match(r"^CUT_[A-Z0-9_]+_V[0-9]+",line):
            entries.append(line[len(PREFIX):] if line.startswith(PREFIX) else "wrong-runner")
        elif line.startswith("INSTRUMENTATION_CODE:"):
            entries.append("instrument-code="+line.split(":",1)[1].strip())
    n=0
    while n<len(entries) and n<len(wanted) and entries[n]==wanted[n]:n+=1
    marked={p:("passed" if "stage="+p+" result=passed" in wanted[:n] else "not-observed") for p in STAGES}
    if n<len(entries):
        m=re.fullmatch(r"stage=([a-z0-9-]+) result=failed",entries[n])
        if m and m.group(1) in marked and n<len(wanted) and wanted[n]=="stage="+m.group(1)+" result=passed":marked[m.group(1)]="failed"
    observed=("verified frames=40 stereoPairs=64000" in wanted[:n] and marked["independent-readback"]=="passed")
    passed=entries==wanted and type(rc) is int and rc==0 and not FAILURES.search(log)
    return {"passed":bool(passed),"stages":marked,"guestLane":"SOFTWARE_ONLY" if n>=1 else "not-observed",
      "picker":"synthetic-result" if n>=2 else "not-observed","decodedFrames":40 if observed else None,"decodedStereoPairs":64000 if observed else None,
      "realSystemPickerQualified":False,"ordinaryEditorQualified":False,"hardwareQualified":False,"physicalDeviceQualified":False,"uhd240Qualified":False}

def trace_complete(text):
    return text.splitlines()==[a+"\t"+b for a in HOST for b in ("started","passed")]

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--log",required=True,type=pathlib.Path);p.add_argument("--exit-code",required=True,type=int);p.add_argument("--out",required=True,type=pathlib.Path)
    a=p.parse_args()
    try:
        if not a.log.is_file() or a.log.is_symlink() or a.log.stat().st_size>MAX_LOG:raise ValueError()
        report=summarize(a.log.read_text(errors="replace"),a.exit_code)
    except (OSError,ValueError):report=summarize("",-1)
    with a.out.open("x") as f:json.dump(report,f,sort_keys=True,indent=2);f.write("\n")
    print("Paired private UI guest instrumentation:","PASS" if report["passed"] else "NOT QUALIFIED")
    return not report["passed"]
if __name__=="__main__":raise SystemExit(main())
