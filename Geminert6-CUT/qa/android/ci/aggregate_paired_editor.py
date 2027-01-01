"""Fail-closed aggregate of the separate, synthetic, private Android paired editor widget gate."""
import argparse,json,pathlib,sys
from aggregate import approved_signing,boot_evidence,fixture_evidence,gate_diagnostics,is_sha,safe_json,source_evidence,status_rows,tool_evidence
from paired_editor_summary import STAGES,trace_complete,successful_evidence,sanitize
# Existing run-reviewed.sh observes KVM accessibility early, but only records
# the phase as passed after the pinned emulator's actual acceleration check,
# which occurs AFTER both fixture checks. Do not reorder any legacy lane.
CI_PHASES=("source","tools","build","sign","fixture-media","kvm","boot","instrumentation","source-after")
PAIR_UI_RUNNER="org.geminert6.cut.qualification/org.geminert6.cut.PairedEditorQualification"

def sign_paired_editor(v):
    return (approved_signing(v) and v.get("pairedUiQaBuild") is True and v.get("pairedUiLauncherVerified") is True
        and v.get("pairedUiFixtureProviderPrivate") is True and v.get("pairedUiInstrumentationRunner")==PAIR_UI_RUNNER
        and v.get("softwareUiQaBuild") is False and v.get("softwareUiFixtureProviderPrivate") is False
        and "pairedAvQaBuild" not in v and "pairedAvInstrumentationRunner" not in v)

def exact_phase_evidence(p,expected):
    try:return p.is_file() and not p.is_symlink() and p.stat().st_size<4096 and p.read_text().splitlines()==expected
    except (OSError,UnicodeError):return False

def aggregate_editor(work,exit_code,lock):
    phases=status_rows(work/"results.tsv");sign=safe_json(work/"signing.json");source=source_evidence(work)
    tools=tool_evidence(work,lock);boot=boot_evidence(work,lock);fixture=fixture_evidence(work)
    evidence=safe_json(work/"paired-fixture.json")
    paired_fixture=(set(evidence)=={"actualReferenceVerified","testSha256"} and evidence.get("actualReferenceVerified") is True
        and is_sha(evidence.get("testSha256")) and evidence["testSha256"]==sign.get("testSha256"))
    signature=sign_paired_editor(sign)
    identity=safe_json(work/"qualification/identity.json")
    match=(signature and type(identity.get("androidApi")) is int and identity["androidApi"]==34
        and identity.get("appSha256")==sign["appSha256"] and identity.get("testSha256")==sign["testSha256"]
        and identity.get("mode")=="software-pair-ui" and identity.get("postApkShaVerified") is True)
    q=safe_json(work/"qualification/qualification.json");gate=sanitize(q)
    diagnostics=gate_diagnostics(work)
    try:
        trace=work/"qualification/steps.tsv";host_complete=(trace.is_file() and not trace.is_symlink()
          and trace.stat().st_size<4096 and trace_complete(trace.read_text()) and diagnostics["traceValid"] is True)
    except (OSError,UnicodeError):host_complete=False
    expected=[p+"\tpassed" for p in CI_PHASES];phases_ok=exact_phase_evidence(work/"results.tsv",expected)
    passed=bool(type(exit_code) is int and exit_code==0 and phases_ok and host_complete and signature and match
      and paired_fixture and source["sourceBytesAndModesUnchanged"] and tools["actualPinsVerified"]
      and boot["passed"] and fixture["passed"] and successful_evidence(q))
    gate.update({"passed":passed,"pairedEditorSoftwareQualified":passed,"syntheticPairedContentResolverQualified":passed,"matchedApi34AndApkDigests":bool(match)})
    return {"scope":"Separate paired software-only editor widgets and synthetic picker RESULT/ContentResolver; API34 x86_64 guest; actual saved 40-frame, 64000 stereo-pair output. Not real picker, shipping UI, physical device, hardware, 4K/240, or long render.",
      "runner":"standard public GitHub-hosted Ubuntu 24.04 x86_64","phases":phases,"source":source,"tools":tools,"guest":boot,
      "fixtureMedia":fixture,"separatePairedReferenceVerified":bool(paired_fixture),"signatureVerified":bool(signature),
      "appSha256":sign.get("appSha256") if is_sha(sign.get("appSha256")) else None,"testSha256":sign.get("testSha256") if is_sha(sign.get("testSha256")) else None,
      "qualification":gate,"qualificationDiagnostics":diagnostics,"completeOrderedHostTrace":bool(host_complete),"completeOrderedCiStages":phases_ok,"passed":passed}

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--work",required=True,type=pathlib.Path)
    p.add_argument("--exit-code",required=True,type=int);p.add_argument("--out",required=True,type=pathlib.Path)
    p.add_argument("--lock",type=pathlib.Path,default=pathlib.Path(__file__).resolve().parent/"pins.json");a=p.parse_args()
    v=aggregate_editor(a.work,a.exit_code,a.lock)
    with a.out.open("x") as f:json.dump(v,f,sort_keys=True,indent=2);f.write("\n")
    print("Paired editor software guest:", "PASS" if v["passed"] else "NOT QUALIFIED")
    return 0 if v["passed"] else 1
if __name__=="__main__":sys.exit(main())
