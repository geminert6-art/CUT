"""Aggregate only for a color-tested (not merely rendered) short paired clip."""
import argparse,json,pathlib
from aggregate import approved_signing,boot_evidence,fixture_evidence,gate_diagnostics,is_sha,safe_json,source_evidence,status_rows,tool_evidence
from aggregate_paired_editor import CI_PHASES,exact_phase_evidence
from paired_editor_summary import HOST
from look_summary import sanitize,successful

RUNNER="org.geminert6.cut.qualification/org.geminert6.cut.PairedLookQualification"
def signed(v):
    return (approved_signing(v) and v.get("pairedLookQaBuild") is True and v.get("pairedLookInstrumentationRunner")==RUNNER
            and v.get("softwareUiQaBuild") is False and v.get("softwareUiFixtureProviderPrivate") is False
            and not any(k.startswith(("pairedAv","pairedUi")) for k in v))
def reference_evidence(v,sha):
    want={"testSha256":sha,"independentRgbAndStereoReferences":True,"frames":40,"colorComponents":3840,"stereoPairs":64000}
    return is_sha(sha) and json.dumps(v,sort_keys=True)==json.dumps(want,sort_keys=True)
def aggregate(work,rc,lock):
    s=safe_json(work/'signing.json');sig=signed(s);src=source_evidence(work);tools=tool_evidence(work,lock);boot=boot_evidence(work,lock)
    base=fixture_evidence(work);fixtures=reference_evidence(safe_json(work/'look-fixture.json'),s.get("testSha256"))
    ident=safe_json(work/'qualification/identity.json')
    m=(sig and type(ident.get("androidApi")) is int and ident["androidApi"]==34 and ident.get("mode")=="software-pair-look" and ident.get("postApkShaVerified") is True
           and ident.get("appSha256")==s["appSha256"] and ident.get("testSha256")==s["testSha256"])
    trace=exact_phase_evidence(work/"qualification/steps.tsv",[p+"\t"+v for p in HOST for v in ("started","passed")])
    phases=exact_phase_evidence(work/"results.tsv",[p+"\tpassed" for p in CI_PHASES])
    q=safe_json(work/"qualification/qualification.json");g=sanitize(q)
    ok=bool(type(rc) is int and rc==0 and m and fixtures and trace and phases and successful(q) and src["sourceBytesAndModesUnchanged"] and tools["actualPinsVerified"] and boot["passed"] and base["passed"])
    g.update(passed=ok,pairedOneDimensionalLookQualified=ok,matchedApi34AndApkDigests=bool(m))
    return {"passed":ok,"scope":"Synthetic RGB 1D .cube only; AVC/Rec.709 SDR/AAC 720p30; [8,48) of 96 frames; not a public or physical-device capability.",
            "source":src,"tools":tools,"guest":boot,"fixtureMedia":base,"signatureVerified":bool(sig),"separateLookAndStereoReferences":bool(fixtures),
            "completeOrderedHostTrace":trace,"completeOrderedCiStages":phases,"phases":status_rows(work/"results.tsv"),
            "qualificationDiagnostics":gate_diagnostics(work),"qualification":g,
            "appSha256":s.get("appSha256") if is_sha(s.get("appSha256")) else None,
            "testSha256":s.get("testSha256") if is_sha(s.get("testSha256")) else None}
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--work",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True);p.add_argument("--out",type=pathlib.Path,required=True);p.add_argument("--lock",type=pathlib.Path,default=pathlib.Path(__file__).resolve().parent/"pins.json")
    a=p.parse_args();v=aggregate(a.work,a.exit_code,a.lock)
    with a.out.open("x") as f:json.dump(v,f,indent=2);f.write("\n")
    print("Isolated software look guest gate:","PASS" if v['passed'] else "NOT QUALIFIED");return not v["passed"]
if __name__=="__main__":raise SystemExit(main())
