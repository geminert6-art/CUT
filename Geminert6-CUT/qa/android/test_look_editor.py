"""Host guard tests. Simulated instrumentation text cannot establish guest execution."""
import json,os,pathlib,subprocess,sys,tempfile,unittest
from unittest.mock import patch
sys.path.insert(0,str(pathlib.Path(__file__).resolve().parent/"ci"))
import look_editor_summary as ls,aggregate_look_editor as ag
from cleanup_owned import finish_summary
from look_ui_build_diagnostic import parse as build_parse,sanitize as build_sanitize,STAGES as BUILD_STAGES
from paired_editor_summary import HOST
from verify_apks import LOOK_UI_RUNNER,LOOK_RUNNER,NATIVE_RUNNERS,validate_instrumentation,validate_look_editor_entry,validate_qa_provider

def rows():
    return [ls.PREFIX+m if not m.startswith("instrument-code=") else "INSTRUMENTATION_CODE: -1" for m in ls.expected()]
def positive():return ls.summarize("\n".join(rows()),0)
def signing():
    return {"appSha256":"a"*64,"testSha256":"b"*64,"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"minSdk":28,"targetSdk":36,
        "appAbis":["arm64-v8a","x86_64"],"nativeLoadAlignmentAtLeast16384":True,"zipAlignmentVerified":True,"noDeclaredAppOrTestPermissions":True,
        "instrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification","pairedLookEditorQaBuild":True,
        "pairedLookEditorRunner":ag.RUNNER,"pairedLookEditorProviderPrivate":True,"pairedLookEditorLauncherVerified":True,"softwareUiQaBuild":False,"softwareUiFixtureProviderPrivate":False}
def references():
    return {"testSha256":"b"*64,"independentRgbAndStereoReferences":True,"frames":40,"colorComponents":3840,"stereoPairs":64000,"strengths":[0,50,100],"wrongStrengthRejected":80}

class LookEditorContracts(unittest.TestCase):
    def test_exact_guest_order_and_counts(self):
        good=positive();self.assertTrue(ls.success(good));self.assertEqual(set(good["readbacks"]),{"0","50"})
        for k in ls.FALSE:self.assertIs(good[k],False)
        text=rows()
        for i in range(len(text)):
            tests=[text[:i]+text[i+1:],text[:i]+[text[i]]+text[i:]]
            if i+1<len(text):tests.append(text[:i]+[text[i+1],text[i]]+text[i+2:])
            for bad in tests:self.assertFalse(ls.summarize("\n".join(bad),0)["passed"])
        t="\n".join(text)
        for bad in (t.replace("strength=50","strength=100"),t.replace("strength=0","strength=50"),t.replace("colorComponents=3840","colorComponents=3839"),t.replace("stereoPairs=64000","stereoPairs=63999"),t.replace("channels=2","channels=1"),
                    t.replace("synthetic-result","real-system"),t.replace("SOFTWARE_ONLY","HARDWARE_ONLY"),t+"\nINSTRUMENTATION_FAILED: crash",t+"\nCUT_LOOK_V1 overall=passed"):
            self.assertFalse(ls.summarize(bad,0)["passed"])
        self.assertFalse(ls.summarize(t,1)["passed"])
        for c in ({"raw":"PRIVATE"},{"instrumentExit":False},{"threeDimensionalLutQualified":True},{"readbacks":{"0":good["readbacks"]["0"]}}):
            bad=dict(good,**c);self.assertFalse(ls.success(bad));self.assertNotIn("PRIVATE",json.dumps(ls.sanitized(bad)))
    def test_exact_sign_and_oracle_scope(self):
        s=signing();self.assertTrue(ag.signed(s));r=references();self.assertTrue(ag.refs(r,s["testSha256"]))
        for c in ({"pairedLookQaBuild":True},{"pairedLookEditorQaBuild":1},{"pairedLookEditorProviderPrivate":False},{"pairedLookEditorLauncherVerified":False},{"pairedLookEditorRunner":"wrong"},{"pairedUiQaBuild":False}):
            self.assertFalse(ag.signed(dict(s,**c)))
        for c in ({"strengths":[0,100]},{"wrongStrengthRejected":79},{"frames":40.0},{"testSha256":"a"*64},{"private":"SECRET"}):
            self.assertFalse(ag.refs(dict(r,**c),"b"*64))
    def test_runner_identity_isolation(self):
        def xml(names):
            return "\n".join(" E: instrumentation (line=4)\n   A: android:name(0x01)=\""+n+"\"\n   A: android:targetPackage(0x01)=\"org.geminert6.cut\"" for n in names)
        good=NATIVE_RUNNERS|{LOOK_UI_RUNNER}
        self.assertIn(LOOK_UI_RUNNER,validate_instrumentation(xml(good),look_ui=True))
        for names,flags in ((good,{}),(good,{"look":True,"look_ui":True}),(good,{"look":True}),(NATIVE_RUNNERS|{LOOK_RUNNER},{"look_ui":True})):
            with self.assertRaises(RuntimeError):validate_instrumentation(xml(names),**flags)
        self.assertFalse(validate_look_editor_entry("",False))
        with self.assertRaises(RuntimeError):validate_look_editor_entry('A: android:name(0x01)=".LookEditorActivity"',False)
        self.assertFalse(validate_qa_provider("",False,look_ui=False))
    def test_reviewed_workflow_mirror_and_modes(self):
        qa=pathlib.Path(__file__).resolve().parent
        root=pathlib.Path(os.environ.get("CUT_QA_WORKFLOW_SOURCE_ROOT",str(qa.parents[2])))
        workflow=(root/".github/workflows/android-native-qualification.yml").read_bytes()
        self.assertEqual(workflow,(qa/"ci/android-emulator-workflow.reviewed.yml").read_bytes())
        for f in (b"default: r0",b"- software-pair-look\n",b"- software-pair-look-ui",b"cut-android-native-curve-editor-qualification",b"CUT-Android-software-pair-look-ui-summary",b"github.actor == github.repository_owner",b"persist-credentials: false"):
            self.assertIn(f,workflow)
        self.assertNotIn(b"  push:",workflow);self.assertNotIn(b"  pull_request:",workflow)
        script=(qa/"ci/run-reviewed.sh").read_text()
        self.assertIn("export CUT_ANDROID_PAIRED_LOOK_UI_QA=0",script)
        self.assertIn("software-pair-look-ui) AGGREGATE=aggregate_look_editor.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_PAIRED_LOOK_UI_QA=1",script)
    def test_build_failure_diagnostics_redaction(self):
        for phase in BUILD_STAGES:
            raw="some private paths SECRET\nCUT_LOOK_UI_BUILD_V1 stage="+phase+" result=failed\nmore SECRET"
            d=build_parse(raw,1);self.assertEqual(d["phase"],phase);self.assertEqual(d["result"],"failed");self.assertNotIn("SECRET",json.dumps(d))
        good="CUT_LOOK_UI_BUILD_V1 stage=complete result=passed"
        self.assertEqual(build_parse(good,0),{"phase":"complete","result":"passed","exitCode":0,"markerValid":True})
        for bad in (good+"\n"+good,"CUT_LOOK_UI_BUILD_V1 stage=SECRET result=failed","CUT_LOOK_UI_BUILD_V1 stage=test-java result=passed",
                    "CUT_LOOK_UI_BUILD_V1 stage=app-java result=failed SECRET","compiler path only SECRET"):
            self.assertEqual(build_parse(bad,0)["result"],"unavailable");self.assertNotIn("SECRET",json.dumps(build_parse(bad,0)))
        self.assertEqual(build_parse(good,3)["result"],"unavailable")
        self.assertEqual(build_sanitize({"phase":"complete","result":"passed","exitCode":False,"markerValid":True})["result"],"unavailable")
        self.assertEqual(build_sanitize({"phase":"complete","result":"passed","exitCode":0,"markerValid":True,"raw":"SECRET"})["result"],"unavailable")
    def test_actual_setup_failure_marker_is_scoped(self):
        path=pathlib.Path(__file__).resolve().parents[2]/"platform/android/build.sh"
        env=dict(os.environ);env.pop("JAVA_HOME",None)
        with tempfile.TemporaryDirectory() as tmp:
            for flag in ("0","1"):
                e=dict(env,CUT_ANDROID_PAIRED_LOOK_UI_QA=flag)
                p=subprocess.run(["bash",str(path)],cwd=tmp,env=e,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,timeout=10)
                self.assertNotEqual(p.returncode,0)
                observed=build_parse(p.stderr,p.returncode)
                self.assertEqual(observed["phase"],"setup" if flag=="1" else "unavailable")
                self.assertEqual(observed["markerValid"],flag=="1")
    def test_aggregate_and_cleanup_refusal(self):
        with tempfile.TemporaryDirectory() as tmp:
            w=pathlib.Path(tmp);(w/"qualification").mkdir();s=signing();r=references();q=positive()
            ident={"androidApi":34,"mode":"software-pair-look-ui","appSha256":s["appSha256"],"testSha256":s["testSha256"],"postApkShaVerified":True}
            def put(name,obj):(w/name).write_text(json.dumps(obj))
            diag={"phase":"complete","result":"passed","exitCode":0,"markerValid":True}
            put("signing.json",s);put("look-ui-fixture.json",r);put("qualification/identity.json",ident);put("qualification/qualification.json",q);put("look-ui-build-diagnostic.json",diag)
            def phases(seq):(w/"results.tsv").write_text("".join(p+"\tpassed\n" for p in seq))
            def trace(seq):(w/"qualification/steps.tsv").write_text("".join(p+"\tstarted\n"+p+"\tpassed\n" for p in seq))
            phases(ag.CI_PHASES);trace(HOST)
            with patch.object(ag,"source_evidence",return_value={"sourceBytesAndModesUnchanged":True}),patch.object(ag,"tool_evidence",return_value={"actualPinsVerified":True}),patch.object(ag,"boot_evidence",return_value={"passed":True}),patch.object(ag,"fixture_evidence",return_value={"passed":True}):
                run=lambda rc=0:ag.aggregate(w,rc,w/"pins")
                good=run();self.assertTrue(good["passed"]);self.assertTrue(good["qualification"]["typedStrengthQualified"])
                for seq in (ag.CI_PHASES[:-1],ag.CI_PHASES[::-1],ag.CI_PHASES+ag.CI_PHASES[-1:]):
                    phases(seq);self.assertFalse(run()["passed"])
                phases(ag.CI_PHASES)
                for seq in (HOST[:-1],HOST[::-1],HOST+HOST[-1:]):
                    trace(seq);self.assertFalse(run()["qualification"]["pairedLookEditorQualified"])
                trace(HOST)
                for name,expected,altered in (("signing.json",s,{"pairedLookEditorProviderPrivate":False}),("look-ui-fixture.json",r,{"strengths":[0,100]}),
                     ("qualification/identity.json",ident,{"mode":"software-pair-look"}),("qualification/qualification.json",q,{"readbacks":{}}),
                     ("look-ui-build-diagnostic.json",diag,{"phase":"editable-chart","result":"failed","exitCode":1})):
                    put(name,dict(expected,**altered));self.assertFalse(run()["passed"]);put(name,expected)
                self.assertFalse(run(1)["passed"])
            d=w/"cut-android-summary";d.mkdir();out=d/"summary.json";put("cut-android-summary/summary.json",good)
            finish_summary(out,"failed");final=json.loads(out.read_text());self.assertFalse(final["passed"]);self.assertFalse(final["qualification"]["typedStrengthQualified"]);self.assertFalse(final["qualification"]["pairedLookEditorQualified"])
if __name__=="__main__":unittest.main()
