#!/usr/bin/env python3
"""Bounded aggregate for the owner-dispatched synthetic 2h software test.
The actual Go test and all independent proof checks are authoritative.
No raw child process output or media is published.
"""
import json, math, os, re, stat, sys
from decimal import Decimal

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
    fd=os.open(path,os.O_RDONLY|os.O_NOFOLLOW|os.O_NONBLOCK)
    with os.fdopen(fd,"rb") as f:
        st=os.fstat(f.fileno())
        if not stat.S_ISREG(st.st_mode) or st.st_size>MAX_LOG:
            raise ValueError("bounded synthetic log missing or exceeded")
        data=f.read(MAX_LOG+1)
        if len(data)>MAX_LOG or len(data)!=st.st_size:
            raise ValueError("bounded synthetic log missing or exceeded")
    return data.decode("utf-8",errors="replace")

def passed(events, names):
    if not events or not all(isinstance(x,dict) and x.get("Package")==PACKAGE and
                             x.get("Action") in ("start","run","output","pass") and
                             ("Test" not in x or x.get("Test") in names)
                             for x in events):
        raise ValueError("invalid structured test evidence")
    if sum(x.get("Action")=="start" and "Test" not in x for x in events)!=1:
        raise ValueError("missing package pass")
    for n in names:
        seq=[x.get("Action") for x in events if x.get("Test")==n]
        if seq.count("run")!=1 or seq.count("pass")!=1 or seq[0]!="run" or seq[-1]!="pass":
            raise ValueError("missing actual pass event: "+n)
    if sum(x.get("Action")=="pass" and "Test" not in x for x in events)!=1 or events[-1].get("Action")!="pass" or "Test" in events[-1]:
        raise ValueError("missing package pass")

def duration_ms(s):
    # The Go time.Duration.String output is bounded, positive and canonical
    # for these multi-second tests. Emit only numeric milliseconds.
    if len(s)>32:
        raise ValueError("missing verified output receipt")
    m=re.fullmatch(r"(?:(\d{1,2})h)?(?:(\d{1,2})m)?(\d{1,4}(?:\.\d{1,9})?)s",s)
    if not m:
        raise ValueError("missing verified output receipt")
    h,mn,sec=int(m[1] or 0),int(m[2] or 0),Decimal(m[3])
    if h>0 or (mn>=60) or ((m[1] or m[2]) and sec>=60):
        raise ValueError("missing verified output receipt")
    total=Decimal(h*3600+mn*60)+sec
    if not 1<=total<=2700:
        raise ValueError("missing verified output receipt")
    return int(total*1000)

def long_summary(events, commit):
    passed(events,(LONG,))
    raw="".join(x.get("Output","") for x in events if x.get("Test")==LONG and x.get("Action")=="output")
    lines=[m[1] for line in raw.splitlines() if (m:=re.fullmatch(r"\s*long_media_qualification_test\.go:\d+: (.*)",line))]
    def one(prefix,pattern):
        candidates=[line for line in lines if line.startswith(prefix)]
        if len(candidates)!=1 or not (m:=re.fullmatch(pattern,candidates[0])):
            raise ValueError("missing exact final/phase proof marker")
        return m
    one("hour admitted exact",r"hour admitted exact 216000 frames / 345600000 stereo sample pairs, zero PCM staging bytes, 1382400000 repeat mix work pairs, 503316480 reserved bytes; starting real export")
    phases={"source-verification":1,"encode-clips":1,"mux":1,
            "verify-presented-frames":216000,"verify-stored-frames":216000,
            "verify-selected-audio":1,"stream-encode-replay-audio":345600000,"verify-final-av":1}
    previous={}
    phase_order=list(phases)
    last_index=-1
    terminal={name:0 for name in phases}
    for line in [x for x in lines if x.startswith("hour phase ")]:
        m=re.fullmatch(r"hour phase ([a-z-]+) (\d+)/(\d+) elapsed=([0-9hmsµ.n]+)",line)
        if not m or m[1] not in phases:
            raise ValueError("missing exact final/phase proof marker")
        name,n,total=m[1],int(m[2]),int(m[3])
        index=phase_order.index(name)
        if index<last_index or index>last_index+1 or (index>last_index and last_index>=0 and terminal[phase_order[last_index]]!=1):
            raise ValueError("missing exact final/phase proof marker")
        last_index=index
        if total!=phases[name] or not 0<=n<=total or n<=previous.get(name,-1):
            raise ValueError("missing exact final/phase proof marker")
        previous[name]=n
        if n==total:
            terminal[name]+=1
    if any(terminal[name]!=1 for name in phases):
        raise ValueError("missing exact final/phase proof marker")
    sparse=one("hour fixture: exact ",r"hour fixture: exact 1382400044-byte sparse canonical WAV, (\d+) nonzero synthetic stereo pairs, allocated directory bytes (\d+); starting source setup")
    if int(sparse[1])<10_000_000 or not 0<int(sparse[2])<=80*2**20:
        raise ValueError("nontrivial synthetic audio missing")
    guard=one("hour guard:",r'hour guard: sampled physical peak (\d+) bytes, logical peak (\d+) bytes, minimum same-volume free (\d+) bytes, process tree RSS (\d+) bytes \(max (\d+) descendant processes\), duplicate source PCM=false mixed PCM=false, guard=""')
    phys,logical,free,rss,_=map(int,guard.groups())
    if not (0<phys<=650*2**20 and 1382400044<=logical<=2**31 and free>=500*2**20):
        raise ValueError("actual disk proof exceeds bounds")
    final_prefix="ACTUAL 7200 SECONDS 720p30: 216000 independently decoded frames and packets; 345600000 exact stereo presentation pairs, 0 terminal codec pad, independently decoded source and presented PCM match their respective SHA receipts; source files untouched; streamed mix, zero PCM staging; "
    result=one("ACTUAL ",re.escape(final_prefix)+r"final (\d+) bytes SHA ([a-f0-9]{64}), video packet SHA ([a-f0-9]{64}), correlation \[([^]]+)\] RMS ratio \[([^]]+)\], render wall ([0-9hms.]+), complete fixture\+proof wall ([0-9hms.]+)")
    if not 0<int(result[1])<=128*2**20 or not re.fullmatch("[a-f0-9]{40}",commit):
        raise ValueError("missing verified output receipt")
    corr=[float(x) for x in result[4].split()]
    rms=[float(x) for x in result[5].split()]
    if len(corr)!=2 or len(rms)!=2 or not all(math.isfinite(x) and .90<=x<=1.000001 for x in corr) or not all(math.isfinite(x) and .70<=x<=1.30 for x in rms):
        raise ValueError("fidelity proof missing")
    render,complete=duration_ms(result[6]),duration_ms(result[7])
    if render>complete:
        raise ValueError("missing verified output receipt")
    return {"status":"ACTUAL_SYNTHETIC_SOFTWARE_PASS_NOT_NATIVE_CERTIFICATION","commit":commit,
            "durationSeconds":7200,"resolution":"1280x720","fps":30,"frames":216000,
            "videoPackets":216000,"presentedStereoPairs":345600000,"terminalPaddingPairs":0,
            "pcmSpoolBytes":0,"finalBytes":int(result[1]),"finalSHA256":result[2],
            "videoPacketSHA256":result[3],"correlation":corr,"rmsRatio":rms,"physicalPeakBytes":phys,
            "logicalPeakBytes":logical,"minFreeBytes":free,"sampledRSSBytes":rss,
            "renderElapsedMs":render,"fixtureProofElapsedMs":complete}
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
