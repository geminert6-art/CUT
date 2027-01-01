"""Contract tests only; simulated results never count as Android execution."""
import json,os,pathlib,sys,tempfile,unittest
from unittest.mock import patch
sys.path.insert(0,str(pathlib.Path(__file__).resolve().parent/"ci"))
import look_summary as ls, aggregate_look as ag
from cleanup_owned import finish_summary
from paired_editor_summary import HOST
from verify_apks import validate_instrumentation,LOOK_RUNNER,NATIVE_RUNNERS,PAIRED_RUNNER

def log():
    return [ls.PREFIX+x if not x.startswith("instrument-code=") else "INSTRUMENTATION_CODE: -1" for x in ls.expected()]

def report():return ls.summarize("\n".join(log()),0)
def sign():
    return {"appSha256":"a"*64,"testSha256":"b"*64,"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"minSdk":28,"targetSdk":36,
         "appAbis":["arm64-v8a","x86_64"],"nativeLoadAlignmentAtLeast16384":True,"zipAlignmentVerified":True,"noDeclaredAppOrTestPermissions":True,
         "instrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification","pairedLookInstrumentationRunner":ag.RUNNER,
         "pairedLookQaBuild":True,"softwareUiQaBuild":False,"softwareUiFixtureProviderPrivate":False}

class LookContracts(unittest.TestCase):
    def test_guest_schema_rejects_every_omission_duplicate_or_reorder(self):
        a=log();self.assertTrue(ls.successful(report()))
        for i in range(len(a)):
            bad=[a[:i]+a[i+1:],a[:i]+[a[i]]+a[i:]]
            if i+1<len(a):bad+=[a[:i]+[a[i+1],a[i]]+a[i+2:]]
            for lines in bad:self.assertFalse(ls.summarize("\n".join(lines),0)["passed"])
        good="\n".join(a)
        for s in [good.replace("3840","3839"),good.replace("64000","64001"),good.replace("SOFTWARE_ONLY","HARDWARE_ONLY"),
                  good+'\nINSTRUMENTATION_FAILED: Crash',good+'\nCUT_PAIR_UI_V1 overall=passed',good.replace("-1","0")]:
            self.assertFalse(ls.summarize(s,0)["passed"])
        self.assertFalse(ls.summarize(good,1)["passed"])
        for k in ls.FALSE_FIELDS:self.assertIs(report()[k],False)
    def test_schema_strict_types_private_output(self):
        q=report()
        for change in [{"frames":40.0},{"stereoPairs":True},{"checkedColorComponents":3839},{"instrumentExit":False},{"raw":"PRIVATE"},{"hardwareQualified":True}]:
            invalid=dict(q,**change);self.assertFalse(ls.successful(invalid));self.assertNotIn("PRIVATE",json.dumps(ls.sanitize(invalid)))
    def test_signed_apk_identity_and_fixture_shape(self):
        v=sign();self.assertTrue(ag.signed(v))
        for change in [{"pairedLookInstrumentationRunner":"org.invalid"},{"pairedLookQaBuild":1},{"softwareUiFixtureProviderPrivate":True},{"pairedAvQaBuild":True},{"pairedUiQaBuild":False},{"noDeclaredAppOrTestPermissions":False}]:
            self.assertFalse(ag.signed(dict(v,**change)))
        evidence={"testSha256":"b"*64,"independentRgbAndStereoReferences":True,"frames":40,"colorComponents":3840,"stereoPairs":64000}
        self.assertTrue(ag.reference_evidence(evidence,"b"*64))
        for c in [{"testSha256":"a"*64},{"frames":True},{"raw":"EXTRA"},{"stereoPairs":63999},{"independentRgbAndStereoReferences":1}]:
            self.assertFalse(ag.reference_evidence(dict(evidence,**c),"b"*64))
    def test_wrong_apk_runner_refused(self):
        def xml(names):
            return "\n".join("  E: instrumentation (line=4)\n    A: android:name(0xb)=\""+name+"\"\n    A: android:targetPackage(0xd)=\"org.geminert6.cut\"" for name in names)
        self.assertIn(LOOK_RUNNER,validate_instrumentation(xml(NATIVE_RUNNERS|{LOOK_RUNNER}),look=True))
        for names,kwargs in [(NATIVE_RUNNERS,dict(look=True)),(NATIVE_RUNNERS|{PAIRED_RUNNER},dict(look=True)),
                (NATIVE_RUNNERS|{LOOK_RUNNER},dict(paired_av=True)),(NATIVE_RUNNERS|{LOOK_RUNNER},dict(look=True,paired_ui=True))]:
            with self.assertRaises(RuntimeError):validate_instrumentation(xml(names),**kwargs)
    def test_reviewed_workflow_and_entry(self):
        qa=pathlib.Path(__file__).resolve().parent;repo=pathlib.Path(os.environ.get('CUT_QA_WORKFLOW_SOURCE_ROOT',str(qa.parents[2])))
        recipe=(qa/'ci/android-emulator-workflow.reviewed.yml').read_bytes();self.assertEqual(recipe,(repo/'.github/workflows/android-native-qualification.yml').read_bytes())
        for fragment in (b"default: r0",b"- software-pair-look",b"cut-android-native-curve-qualification",b"CUT-Android-software-pair-look-summary",b"github.actor == github.repository_owner",b"persist-credentials: false"):self.assertIn(fragment,recipe)
        self.assertNotIn(b"  push:",recipe);self.assertNotIn(b"  pull_request:",recipe)
    def test_aggregate_rejects_missing_host_trace_fixture_or_cleanup(self):
        # Only exercise new mode-specific joins; existing suites independently test real source/tool/boot validators.
        with tempfile.TemporaryDirectory() as t:
            w=pathlib.Path(t);(w/'qualification').mkdir();s=sign();q=report()
            def put(name,data):(w/name).write_text(json.dumps(data))
            put("qualification/qualification.json",q);put("signing.json",s)
            ident={"androidApi":34,"mode":"software-pair-look","appSha256":s["appSha256"],"testSha256":s["testSha256"],"postApkShaVerified":True}
            put("qualification/identity.json",ident)
            refs={"testSha256":s["testSha256"],"independentRgbAndStereoReferences":True,"frames":40,"colorComponents":3840,"stereoPairs":64000};put("look-fixture.json",refs)
            def ph(rows):(w/'results.tsv').write_text("".join(p+"\tpassed\n" for p in rows))
            def tr(rows):(w/'qualification/steps.tsv').write_text("".join(p+"\tstarted\n"+p+"\tpassed\n" for p in rows))
            ph(ag.CI_PHASES);tr(HOST)
            with patch.object(ag,"source_evidence",return_value={"sourceBytesAndModesUnchanged":True}),patch.object(ag,"tool_evidence",return_value={"actualPinsVerified":True}),patch.object(ag,"boot_evidence",return_value={"passed":True}),patch.object(ag,"fixture_evidence",return_value={"passed":True}):
                run=lambda rc=0:ag.aggregate(w,rc,w/"pins.json")
                good=run();self.assertTrue(good["passed"]);self.assertTrue(good["qualification"]["pairedOneDimensionalLookQualified"])
                for rows in [ag.CI_PHASES[:-1],ag.CI_PHASES[::-1],ag.CI_PHASES+ag.CI_PHASES[-1:]]:
                    ph(rows);self.assertFalse(run()["passed"])
                ph(ag.CI_PHASES)
                for rows in [HOST[:-1],HOST[::-1],HOST+HOST[-1:]]:
                    tr(rows);self.assertFalse(run()["qualification"]["pairedOneDimensionalLookQualified"])
                tr(HOST)
                for name,correct,change in [("qualification/identity.json",ident,{"mode":"software-pair"}),("qualification/qualification.json",q,{"checkedColorComponents":1}),
                    ("signing.json",s,{"appSha256":"c"*64}),("look-fixture.json",refs,{"testSha256":"a"*64})]:
                    put(name,dict(correct,**change));self.assertFalse(run()["passed"]);put(name,correct)
                self.assertFalse(run(1)["passed"])
            d=w/'cut-android-summary';d.mkdir();out=d/'summary.json';put('cut-android-summary/summary.json',good)
            finish_summary(out,'failed');v=json.loads(out.read_text());self.assertIs(v["qualification"]["pairedOneDimensionalLookQualified"],False);self.assertFalse(v["passed"])
if __name__=="__main__":unittest.main()
