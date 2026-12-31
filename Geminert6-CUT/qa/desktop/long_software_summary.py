#!/usr/bin/env python3
"""Bounded aggregate for the owner-dispatched synthetic 2h software test.
The actual Go test and all independent proof checks are authoritative.
No raw child process output or media is published.
"""
import json, math, os, pathlib, re, sys

MAX_LOG = 1 << 20
PACKAGE = "github.com/geminert6-art/cut/streammedia"
PRE = (
    "TestFourHourDirectAVArithmeticAdmission",
    "TestLongSyntheticCheckpointGuards",
    "TestStreamedAVPCMActualSpatialLegacyEquivalence",
)
LONG = "TestOneHourStreamedAVSparseQualification"
KNOWN = (
    "AAC packet PTS/duration/skip evidence differs",
    "selected MP4 stream does not match",
    "selected metadata probe failed",
    "decoded presentation/storage clock differs",
    "decoded audio fidelity gate differs",
    "canonical PCM independent decode differs",
    "hour storage/proof guard",
    "hour reservation unavailable",
    "context deadline exceeded",
    "explicit presentation sample ceiling",
)
def bounded(path):
    p=pathlib.Path(path)
    if not p.is_file() or p.stat().st_size>MAX_LOG:
        raise ValueError("bounded synthetic log missing or exceeded")
    return p.read_text(encoding="utf-8",errors="replace")
def passed(events, names):
    for n in names:
        exact=[x.get("Action") for x in events if x.get("Test")==n]
        if exact.count("pass")!=1 or "skip" in exact or "fail" in exact:
            raise ValueError("missing actual pass event: "+n)
    if sum(x.get("Action")=="pass" and "Test" not in x and x.get("Package")==PACKAGE for x in events)!=1:
        raise ValueError("missing package pass")
    if any(x.get("Action")=="fail" for x in events):
        raise ValueError("unexpected failed synthetic test")
def long_summary(events, commit):
    passed(events,(LONG,))
    log="".join(x.get("Output","") for x in events if x.get("Test")==LONG and x.get("Action")=="output")
    markers=(
        "hour admitted exact 216000 frames / 345600000 stereo sample pairs, zero PCM staging bytes, 1382400000 repeat mix work pairs, 503316480 reserved bytes",
        "hour phase source-verification 1/1","hour phase encode-clips 1/1","hour phase mux 1/1",
        "hour phase verify-presented-frames 216000/216000","hour phase verify-stored-frames 216000/216000",
        "hour phase verify-selected-audio 1/1","hour phase stream-encode-replay-audio 345600000/345600000","hour phase verify-final-av 1/1",
        "ACTUAL 7200 SECONDS 720p30: 216000 independently decoded frames and packets; 345600000 exact stereo presentation pairs, 0 terminal codec pad",
        "independently decoded source and presented PCM match their respective SHA receipts; source files untouched; streamed mix, zero PCM staging",
    )
    if not all(x in log for x in markers):
        raise ValueError("missing exact final/phase proof marker")
    sparse=re.search(r"1382400044-byte sparse canonical WAV, (\d+) nonzero synthetic stereo pairs",log)
    if not sparse or int(sparse[1])<10_000_000:
        raise ValueError("nontrivial synthetic audio missing")
    guard=re.search(r'sampled physical peak (\d+) bytes, logical peak (\d+) bytes, minimum same-volume free (\d+) bytes, process tree RSS (\d+) bytes \(max (\d+) descendant processes\), duplicate source PCM=false mixed PCM=false, guard=""',log)
    if not guard:
        raise ValueError("missing zero-spool/storage proof")
    phys,logical,free,rss,_=map(int,guard.groups())
    if not (0<phys<=650*2**20 and 1382400044<=logical<=2**31 and free>=500*2**20):
        raise ValueError("actual disk proof exceeds bounds")
    result=re.search(r"final (\d+) bytes SHA ([a-f0-9]{64}), video packet SHA ([a-f0-9]{64}), correlation \[([^]]+)\] RMS ratio \[([^]]+)\], render wall ([0-9a-zµ.]+), complete fixture\+proof wall ([0-9a-zµ.]+)",log)
    if not result or not 0<int(result[1])<=128*2**20 or not re.fullmatch("[a-f0-9]{40}",commit):
        raise ValueError("missing verified output receipt")
    corr=[float(x) for x in result[4].split()]
    rms=[float(x) for x in result[5].split()]
    if len(corr)!=2 or len(rms)!=2 or not all(math.isfinite(x) and x>=.90 for x in corr) or not all(math.isfinite(x) and .70<=x<=1.30 for x in rms):
        raise ValueError("fidelity proof missing")
    return {"status":"ACTUAL_SYNTHETIC_SOFTWARE_PASS_NOT_NATIVE_CERTIFICATION","commit":commit,
            "durationSeconds":7200,"resolution":"1280x720","fps":30,"frames":216000,
            "videoPackets":216000,"presentedStereoPairs":345600000,"terminalPaddingPairs":0,
            "pcmSpoolBytes":0,"finalBytes":int(result[1]),"finalSHA256":result[2],
            "videoPacketSHA256":result[3],"correlation":corr,"rmsRatio":rms,"physicalPeakBytes":phys,
            "logicalPeakBytes":logical,"minFreeBytes":free,"sampledRSSBytes":rss,
            "renderElapsed":result[6],"fixtureProofElapsed":result[7]}
def main():
    if len(sys.argv)!=5 or sys.argv[1] not in ("preflight","long"):
        raise SystemExit("expected mode result-json diagnostics return-code")
    mode,out,err,rc=sys.argv[1:]
    try:
        raw,diagnostics=bounded(out),bounded(err)
        if int(rc):
            reason=next((x for x in KNOWN if x in raw or x in diagnostics),"unclassified synthetic qualification failure")
            raise ValueError("actual synthetic test failed: "+reason)
        events=[json.loads(line) for line in raw.splitlines()]
        if not all(isinstance(x,dict) for x in events):
            raise ValueError("invalid structured test evidence")
        if mode=="preflight":
            passed(events,PRE)
            print("Bounded actual streamed A/V, arithmetic and provenance guards PASS")
            return
        summary=long_summary(events,os.environ.get("GITHUB_SHA",""))
        print(json.dumps(summary,sort_keys=True))
        with open(os.environ["GITHUB_STEP_SUMMARY"],"a",encoding="utf-8") as f:
            f.write("### Actual 2h synthetic software qualification (not native hardware)\n\n"+chr(96)*3+"json\n"+json.dumps(summary,indent=2,sort_keys=True)+"\n"+chr(96)*3+"\n")
    except (ValueError,TypeError,KeyError,OSError,OverflowError) as ex:
        # Only our explicit constant categories may be reported. Unexpected
        # JSON/file exceptions do not escape with raw local paths or values.
        msg=str(ex)
        safe=("actual synthetic test failed:","missing actual pass event:","missing package pass",
              "unexpected failed synthetic test","missing exact final/phase proof marker",
              "nontrivial synthetic audio missing","missing zero-spool/storage proof",
              "actual disk proof exceeds bounds","missing verified output receipt",
              "fidelity proof missing","bounded synthetic log missing or exceeded","invalid structured test evidence")
        if not any(msg.startswith(p) for p in safe):
            msg="invalid or unavailable bounded synthetic evidence"
        raise SystemExit(msg) from None
if __name__=="__main__":
    main()
