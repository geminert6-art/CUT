"""Aggregate only an actual isolated paired 3D RGB lattice guest qualification."""
import argparse,json,pathlib
from aggregate import approved_signing,boot_evidence,fixture_evidence,gate_diagnostics,is_sha,safe_json,source_evidence,status_rows,tool_evidence
from aggregate_paired_editor import CI_PHASES,exact_phase_evidence
from paired_editor_summary import HOST
from cube3d_summary import successful,sanitized
RUNNER="org.geminert6.cut.qualification/org.geminert6.cut.PairedCube3DQualification"
def signed(v):
    return (approved_signing(v) and v.get("pairedCube3dQaBuild") is True and v.get("pairedCube3dRunner")==RUNNER
           and v.get("softwareUiQaBuild") is False and v.get("softwareUiFixtureProviderPrivate") is False
           and not any(k.startswith(("pairedAv","pairedUi","pairedLook")) for k in v))
def refs(v,sha):
    want={"testSha256":sha,"independentTrilinearAndStereoReferences":True,"frames":40,"colorComponents":3840,"stereoPairs":64000,
       "hostStrengths":[0,50,100],"wrongStrengthControlsRejected":240,"wrongOrdinalControlsRejected":3120,"analyticRgbPoints":4104}
    return is_sha(sha) and json.dumps(v,sort_keys=True)==json.dumps(want,sort_keys=True)
def aggregate(w,rc,lock):
    s=safe_json(w/"signing.json");sig=signed(s);src=source_evidence(w);tools=tool_evidence(w,lock);boot=boot_evidence(w,lock);base=fixture_evidence(w)
    fixture=refs(safe_json(w/"cube3d-fixture.json"),s.get("testSha256"))
    ident=safe_json(w/"qualification/identity.json")
    matched=(sig and type(ident.get("androidApi")) is int and ident["androidApi"]==34 and ident.get("mode")=="software-pair-cube3d"
             and ident.get("postApkShaVerified") is True and ident.get("appSha256")==s["appSha256"] and ident.get("testSha256")==s["testSha256"])
    trace=exact_phase_evidence(w/"qualification/steps.tsv",[a+"\t"+b for a in HOST for b in ("started","passed")])
    phases=exact_phase_evidence(w/"results.tsv",[p+"\tpassed" for p in CI_PHASES])
    v=safe_json(w/"qualification/qualification.json");g=sanitized(v)
    passed=bool(type(rc) is int and rc==0 and fixture and matched and trace and phases and successful(v) and src["sourceBytesAndModesUnchanged"]
          and tools["actualPinsVerified"] and boot["passed"] and base["passed"])
    g.update(passed=passed,pairedCube3dSoftwareQualified=passed,typed3dStrengthQualified=passed,matchedApi34AndApkDigests=bool(matched))
    return {"scope":"Separate nonseparable 5-edge unit-domain RGB 3D .cube fixture, trilinear, 50% and 100% software paired 720p30 outputs; 40 frames/3840 sampled color components/64000 stereo pairs each. Not UI, hardware, physical device or UHD qualification.",
            "passed":passed,"source":src,"tools":tools,"guest":boot,"fixtureMedia":base,"signatureVerified":bool(sig),"independent3dReferencesVerified":bool(fixture),
            "completeOrderedHostTrace":trace,"completeOrderedCiStages":phases,"phases":status_rows(w/"results.tsv"),"qualificationDiagnostics":gate_diagnostics(w),"qualification":g,
            "appSha256":s.get("appSha256") if is_sha(s.get("appSha256")) else None,"testSha256":s.get("testSha256") if is_sha(s.get("testSha256")) else None}
def main():
    p=argparse.ArgumentParser();p.add_argument("--work",type=pathlib.Path,required=True);p.add_argument("--out",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True)
    p.add_argument("--lock",type=pathlib.Path,default=pathlib.Path(__file__).resolve().parent/"pins.json");a=p.parse_args()
    v=aggregate(a.work,a.exit_code,a.lock)
    with a.out.open("x") as f:json.dump(v,f,indent=2);f.write("\n")
    print("3D RGB lattice guest:","PASS" if v["passed"] else "NOT QUALIFIED");return not v["passed"]
if __name__=="__main__":raise SystemExit(main())
