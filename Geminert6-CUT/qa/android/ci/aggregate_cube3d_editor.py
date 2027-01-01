"""Strict separate editable 3D guest evidence, including bounded build diagnostic."""
import argparse,json,pathlib
from aggregate import approved_signing,boot_evidence,fixture_evidence,gate_diagnostics,is_sha,safe_json,source_evidence,status_rows,tool_evidence
from aggregate_paired_editor import CI_PHASES,exact_phase_evidence
from paired_editor_summary import HOST
from look_ui_build_diagnostic import sanitize as build_diag
from cube3d_editor_summary import success,sanitized
RUNNER="org.geminert6.cut.qualification/org.geminert6.cut.Cube3DEditorQualification"
def signed(v):
    return (approved_signing(v) and v.get("pairedCube3dEditorQaBuild") is True and v.get("pairedCube3dEditorRunner")==RUNNER
            and v.get("pairedCube3dEditorProviderPrivate") is True and v.get("pairedCube3dEditorLauncherVerified") is True
            and v.get("softwareUiQaBuild") is False and v.get("softwareUiFixtureProviderPrivate") is False
            and not any(k.startswith(("pairedAv","pairedUi","pairedLook")) or k in ("pairedCube3dQaBuild","pairedCube3dRunner") for k in v))
def refs(v,sha):
    want={"testSha256":sha,"independentTrilinearAndStereoReferences":True,"frames":40,"colorComponents":3840,"stereoPairs":64000,
        "hostStrengths":[0,50,100],"wrongStrengthControlsRejected":240,"wrongOrdinalControlsRejected":3120,"analyticRgbPoints":4104,"invalidLutFixtureIdentitiesVerified":True}
    return is_sha(sha) and json.dumps(v,sort_keys=True)==json.dumps(want,sort_keys=True)
def aggregate(w,rc,lock):
    s=safe_json(w/"signing.json");sig=signed(s);src=source_evidence(w);tools=tool_evidence(w,lock);boot=boot_evidence(w,lock);base=fixture_evidence(w)
    fixture=refs(safe_json(w/"cube3d-ui-fixture.json"),s.get("testSha256"))
    diagnostic=build_diag(safe_json(w/"look-ui-build-diagnostic.json"))
    ident=safe_json(w/"qualification/identity.json")
    match=(sig and type(ident.get("androidApi")) is int and ident["androidApi"]==34 and ident.get("mode")=="software-pair-cube3d-ui"
           and ident.get("postApkShaVerified") is True and ident.get("appSha256")==s["appSha256"] and ident.get("testSha256")==s["testSha256"])
    trace=exact_phase_evidence(w/"qualification/steps.tsv",[p+"\t"+k for p in HOST for k in ("started","passed")])
    phases=exact_phase_evidence(w/"results.tsv",[p+"\tpassed" for p in CI_PHASES])
    q=safe_json(w/"qualification/qualification.json");gate=sanitized(q)
    ok=bool(type(rc) is int and rc==0 and diagnostic["result"]=="passed" and match and fixture and trace and phases and success(q)
         and src["sourceBytesAndModesUnchanged"] and tools["actualPinsVerified"] and boot["passed"] and base["passed"])
    gate.update(passed=ok,pairedCube3dEditorQualified=ok,typed3dEditorStrengthQualified=ok,matchedApi34AndApkDigests=bool(match))
    return {"scope":"Separate paired software-only Android 3D grade widgets/synthetic picker RESULT, private recipe and saved output, 50%/100% 40-frame/3840 color-component/64000 stereo-pair output readbacks. Not real system picker, shipping UI, hardware, physical device, UHD or arbitrary source.",
          "passed":ok,"source":src,"tools":tools,"guest":boot,"fixtureMedia":base,"signatureVerified":bool(sig),"independent3dEditorReferencesVerified":bool(fixture),
          "completeOrderedHostTrace":trace,"completeOrderedCiStages":phases,"phases":status_rows(w/"results.tsv"),"buildDiagnostics":diagnostic,"qualificationDiagnostics":gate_diagnostics(w),"qualification":gate,
          "appSha256":s.get("appSha256") if is_sha(s.get("appSha256")) else None,"testSha256":s.get("testSha256") if is_sha(s.get("testSha256")) else None}
def main():
    p=argparse.ArgumentParser();p.add_argument("--work",type=pathlib.Path,required=True);p.add_argument("--out",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True)
    p.add_argument("--lock",type=pathlib.Path,default=pathlib.Path(__file__).resolve().parent/"pins.json");a=p.parse_args()
    v=aggregate(a.work,a.exit_code,a.lock)
    with a.out.open("x") as f:json.dump(v,f,indent=2);f.write("\n")
    print("Editable 3D software-only actual guest:","PASS" if v["passed"] else "NOT QUALIFIED");return not v["passed"]
if __name__=="__main__":raise SystemExit(main())
