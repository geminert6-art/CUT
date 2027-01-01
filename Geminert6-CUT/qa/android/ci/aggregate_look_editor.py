"""Aggregate only an actual separate paired look editor with exact strength readbacks."""
import argparse,json,pathlib
from aggregate import approved_signing,boot_evidence,fixture_evidence,gate_diagnostics,is_sha,safe_json,source_evidence,status_rows,tool_evidence
from aggregate_paired_editor import CI_PHASES,exact_phase_evidence
from paired_editor_summary import HOST
from look_editor_summary import success,sanitized
from look_ui_build_diagnostic import sanitize as build_diag
RUNNER="org.geminert6.cut.qualification/org.geminert6.cut.LookEditorQualification"
def signed(v):
    return (approved_signing(v) and v.get("pairedLookEditorQaBuild") is True and v.get("pairedLookEditorRunner")==RUNNER
        and v.get("pairedLookEditorProviderPrivate") is True and v.get("pairedLookEditorLauncherVerified") is True
        and v.get("softwareUiQaBuild") is False and v.get("softwareUiFixtureProviderPrivate") is False
        and not any(k.startswith(("pairedUi","pairedAv")) or k=="pairedLookQaBuild" for k in v))
def refs(v,sha):
    want={"testSha256":sha,"independentRgbAndStereoReferences":True,"frames":40,"colorComponents":3840,"stereoPairs":64000,"strengths":[0,50,100],"wrongStrengthRejected":80}
    return is_sha(sha) and json.dumps(want,sort_keys=True)==json.dumps(v,sort_keys=True)
def aggregate(w,rc,lock):
    s=safe_json(w/"signing.json");src=source_evidence(w);tools=tool_evidence(w,lock);boot=boot_evidence(w,lock);base=fixture_evidence(w);sig=signed(s)
    fixture=refs(safe_json(w/"look-ui-fixture.json"),s.get("testSha256"))
    identity=safe_json(w/"qualification/identity.json")
    matched=(sig and type(identity.get("androidApi")) is int and identity["androidApi"]==34 and identity.get("mode")=="software-pair-look-ui"
             and identity.get("postApkShaVerified") is True and identity.get("appSha256")==s["appSha256"] and identity.get("testSha256")==s["testSha256"])
    trace=exact_phase_evidence(w/"qualification/steps.tsv",[p+"\t"+r for p in HOST for r in ("started","passed")])
    phases=exact_phase_evidence(w/"results.tsv",[p+"\tpassed" for p in CI_PHASES])
    report=safe_json(w/"qualification/qualification.json");g=sanitized(report)
    diagnostic=build_diag(safe_json(w/"look-ui-build-diagnostic.json"))
    ok=bool(type(rc) is int and rc==0 and diagnostic["result"]=="passed" and fixture and matched and trace and phases and src["sourceBytesAndModesUnchanged"] and tools["actualPinsVerified"]
        and boot["passed"] and base["passed"] and success(report))
    g.update(passed=ok,pairedLookEditorQualified=ok,typedStrengthQualified=ok,matchedApi34AndApkDigests=bool(matched))
    return {"passed":ok,"scope":"Separate API34 x86_64 software paired 1D RGB grade widgets and synthetic authorized picker results; 0% and 50% decoded separately, 40 frames/3840 color components/64000 stereo pairs each; not real Files picker, shipping, physical device, hardware, UHD, arbitrary source, or 3D LUT.",
          "source":src,"tools":tools,"guest":boot,"fixtureMedia":base,"signatureVerified":bool(sig),"typedStrengthHostReferencesVerified":bool(fixture),
          "completeOrderedHostTrace":trace,"completeOrderedCiStages":phases,"phases":status_rows(w/"results.tsv"),"buildDiagnostics":diagnostic,"qualificationDiagnostics":gate_diagnostics(w),"qualification":g,
          "appSha256":s.get("appSha256") if is_sha(s.get("appSha256")) else None,"testSha256":s.get("testSha256") if is_sha(s.get("testSha256")) else None}
def main():
    p=argparse.ArgumentParser();p.add_argument("--work",type=pathlib.Path,required=True);p.add_argument("--out",type=pathlib.Path,required=True)
    p.add_argument("--exit-code",type=int,required=True);p.add_argument("--lock",type=pathlib.Path,default=pathlib.Path(__file__).resolve().parent/"pins.json");a=p.parse_args()
    v=aggregate(a.work,a.exit_code,a.lock)
    with a.out.open("x") as f:json.dump(v,f,indent=2);f.write("\n")
    print("Editable paired look software UI:","PASS" if v["passed"] else "NOT QUALIFIED");return not v["passed"]
if __name__=="__main__":raise SystemExit(main())
