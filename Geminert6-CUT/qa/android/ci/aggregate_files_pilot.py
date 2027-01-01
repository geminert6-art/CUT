"""Strict aggregate-only evidence for the real system Files pilot lane."""
import argparse,json,pathlib,sys
from aggregate import boot_evidence,is_sha,safe_json,source_evidence,status_rows,tool_evidence
from aggregate_paired_editor import CI_PHASES,exact_phase_evidence
TESTS=pathlib.Path(__file__).resolve().parents[3]/"platform/android/pilot/tests"
sys.path.insert(0,str(TESTS))
from files_guest_summary import STAGES,sanitize_diagnostic
from seed_owned_documents import STAGES as SEED_STAGES
from registration_summary import qualified as registration_qualified,sanitized as registration_sanitized
# These names identify only fixed synthetic documents, never published as paths.
DOCS=("look-source.mp4","amber-print.cube","crossmix.cube","bad-domain.cube")
OUTPUTS={"cut-pilot-1d-half.mp4":("1D",50),"cut-pilot-1d-full.mp4":("1D",100),"cut-pilot-3d-half.mp4":("3D",50),"cut-pilot-3d-full.mp4":("3D",100)}
HOST=("apk-preflight","guest-preflight","actual-system-documentsui","fresh-target","seed-only-owned-documents","install-app","install-test","registration","actual-files-ui","exact-local-readback","identity","cleanup-owned-documents")
RUNNER="org.geminert6.cut.colorpilot.qualification/org.geminert6.cut.colorpilot.qualification.FilesQualification"
def exact(a,b):return json.dumps(a,sort_keys=True)==json.dumps(b,sort_keys=True)
def signing(s):
    return is_sha(s.get("appSha256")) and is_sha(s.get("testSha256")) and s["appSha256"]!=s["testSha256"] and exact(s,{
      "appSha256":s["appSha256"],"testSha256":s["testSha256"],"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"privatePilotAppVerified":True,
      "testOnlyRunner":RUNNER,"noDeclaredAppOrTestPermissions":True,"noEmbeddedFixtureProviderOrMedia":True,"appAbis":["arm64-v8a","x86_64"],"minSdk":28,"targetSdk":36})
def refs(v):
    d=v.get("documents")
    if not isinstance(d,dict) or set(d)!=set(DOCS) or not all(is_sha(x) for x in d.values()) or len(set(d.values()))!=4:return False
    return exact(v,{"passed":True,"documents":d,"sourceProfile":{"actualDecodedProfileVerified":True,"audioChannels":2,"audioSamples":153600,
      "color":"bt709-limited-8bit","fps":30,"height":720,"progressive":True,"sampleRate":48000,"sha256":d[DOCS[0]],"videoFrames":96,"width":1280},
      "referenceCount":4,"framesPerReference":40,"componentsPerReference":3840,"stereoPairs":64000})
def qualified_guest(g):
    return exact(g,{"passed":True,"observedStages":list(STAGES),"actualDocumentsUi":True,"firstFailedStage":None,"failureDiagnostic":None})
def output_proof(v):
    rows=v.get("outputs")
    if not isinstance(rows,dict) or set(rows)!=set(OUTPUTS):return False
    hashes=[]
    for k,(kind,strength) in OUTPUTS.items():
        r=rows[k]
        if not isinstance(r,dict) or not is_sha(r.get("sha256")) or not exact(r,{"sha256":r["sha256"],"frames":40,"components":3840,"stereoPairs":64000,"channels":2,"exactClock":True,"wrongStrengthAndOrdinalRejected":True,"kind":kind,"strength":strength}):return False
        hashes.append(r["sha256"])
    return len(set(hashes))==4 and exact(v,{"passed":True,"sourceDocumentsUnchanged":True,"outputs":rows})
def safe_trace(path,stages=HOST):
    states={p:"not-observed" for p in stages}
    try:
        if not path.is_file() or path.is_symlink() or path.stat().st_size>4096:return states
        rows=path.read_text().splitlines();i=0
        for pair in range(0,len(rows),2):
            if i>=len(stages) or rows[pair]!=stages[i]+"\tstarted":return dict.fromkeys(stages,"not-observed")
            states[stages[i]]="started"
            if pair+1>=len(rows):break
            v=rows[pair+1]
            if v==stages[i]+"\tpassed":states[stages[i]]="passed";i+=1
            elif v==stages[i]+"\tfailed" and pair+2==len(rows):states[stages[i]]="failed";break
            else:return dict.fromkeys(stages,"not-observed")
    except (OSError,UnicodeError):return dict.fromkeys(stages,"not-observed")
    return states
def aggregate(w,rc,lock):
    s=safe_json(w/"signing.json");sig=signing(s)
    src=source_evidence(w);tools=tool_evidence(w,lock);boot=boot_evidence(w,lock)
    fixture=refs(safe_json(w/"files-fixture.json"));guest=safe_json(w/"qualification/qualification.json")
    proof=safe_json(w/"qualification/output-proof.json");outputs=output_proof(proof)
    identity=safe_json(w/"qualification/identity.json")
    registration=safe_json(w/"qualification/registration.json");registered=registration_qualified(registration)
    match=sig and exact(identity,{"androidApi":34,"mode":"color-pilot-files","appSha256":s["appSha256"],"testSha256":s["testSha256"],"installedAndPostApkDigestsVerified":True})
    hosts=exact_phase_evidence(w/"qualification/steps.tsv",[p+"\t"+state for p in HOST for state in ("started","passed")])
    phases=exact_phase_evidence(w/"results.tsv",[p+"\tpassed" for p in CI_PHASES])
    seed=exact_phase_evidence(w/"qualification/seed-steps.tsv",[p+"\t"+state for p in SEED_STAGES for state in ("started","passed")])
    ok=bool(type(rc) is int and rc==0 and sig and fixture and outputs and match and qualified_guest(guest) and hosts and phases and seed and registered
          and src["sourceBytesAndModesUnchanged"] and tools["actualPinsVerified"] and boot["passed"])
    gstage=guest.get("observedStages");gstage=gstage if isinstance(gstage,list) and gstage==list(STAGES[:len(gstage)]) else []
    fail=guest.get("firstFailedStage");fail=fail if fail in STAGES else None
    diagnostic=sanitize_diagnostic(guest.get("failureDiagnostic"),fail) if not ok else None
    safe_rows=[]
    if outputs:
        for k in OUTPUTS:
            row=proof["outputs"][k];safe_rows.append(dict(row))
    return {"scope":"Explicit separate Color Pilot on fresh disposable API34 x86_64 software emulator, actual system DocumentsUI chooser and create-document, strictly bounded paired 720p30 local synthetic media; not a physical phone, hardware, UHD or ordinary release.",
      "passed":ok,"source":src,"tools":tools,"guest":boot,"signatureVerified":sig,"independentFourReferencesVerified":fixture,
      "appSha256":s.get("appSha256") if is_sha(s.get("appSha256")) else None,"testSha256":s.get("testSha256") if is_sha(s.get("testSha256")) else None,
      "phases":status_rows(w/"results.tsv"),"hostDiagnostics":safe_trace(w/"qualification/steps.tsv"),"completeOrderedHostTrace":hosts,"completeOrderedCiStages":phases,
      "seedDiagnostics":safe_trace(w/"qualification/seed-steps.tsv",SEED_STAGES),"completeOwnedSeedTrace":seed,
      "registrationDiagnostics":registration_sanitized(registration),"exactInstrumentationRegistrationVerified":registered,
      "qualification":{"passed":ok,"actualSystemFilesColorPilotQualified":ok,"observedStages":gstage,"firstFailedStage":fail,"failureDiagnostic":diagnostic,"independentColorAudioReadbacks":safe_rows,
        "sourceDocumentsUnchanged":outputs,"privateOriginalAndVerifiedPlaybackReviewQualified":ok,"installedAndPostApkDigestsVerified":bool(match),"physicalDeviceQualified":False,"hardwareQualified":False,"ordinaryReleaseQualified":False,"uhdQualified":False}}
def main():
    p=argparse.ArgumentParser();p.add_argument("--work",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True)
    p.add_argument("--out",type=pathlib.Path,required=True);p.add_argument("--lock",type=pathlib.Path,default=pathlib.Path(__file__).resolve().parent/"pins.json");a=p.parse_args()
    result=aggregate(a.work,a.exit_code,a.lock)
    with a.out.open("x") as f:json.dump(result,f,sort_keys=True,indent=2);f.write("\n")
    print("Actual system Files Color Pilot:", "PASS" if result["passed"] else "NOT QUALIFIED")
    return not result["passed"]
if __name__=="__main__":raise SystemExit(main())
