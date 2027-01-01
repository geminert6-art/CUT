"""Host-only negative scope, exact sources and editable 3D gate evidence contracts."""
import json,os,pathlib,sys,tempfile,unittest
from unittest.mock import patch
sys.path.insert(0,str(pathlib.Path(__file__).resolve().parent/"ci"))
from verify_apks import validate_instrumentation,NATIVE_RUNNERS,LOOK_UI_RUNNER,CUBE3D_RUNNER,CUBE3D_UI_RUNNER
from paired_editor_summary import HOST
from cleanup_owned import finish_summary
import cube3d_editor_summary as cs,aggregate_cube3d_editor as ag

def lines():
    return [cs.PREFIX+x if not x.startswith("instrument-code=") else "INSTRUMENTATION_CODE: -1" for x in cs.expected()]
def guest():return cs.summarize("\n".join(lines()),0)
def signing():
    return {"appSha256":"a"*64,"testSha256":"b"*64,"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"minSdk":28,"targetSdk":36,
        "appAbis":["arm64-v8a","x86_64"],"nativeLoadAlignmentAtLeast16384":True,"zipAlignmentVerified":True,"noDeclaredAppOrTestPermissions":True,
        "instrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification","pairedCube3dEditorQaBuild":True,
        "pairedCube3dEditorRunner":ag.RUNNER,"pairedCube3dEditorProviderPrivate":True,"pairedCube3dEditorLauncherVerified":True,
        "softwareUiQaBuild":False,"softwareUiFixtureProviderPrivate":False}
def refs():
    return {"testSha256":"b"*64,"independentTrilinearAndStereoReferences":True,"frames":40,"colorComponents":3840,"stereoPairs":64000,
       "hostStrengths":[0,50,100],"wrongStrengthControlsRejected":240,"wrongOrdinalControlsRejected":3120,"analyticRgbPoints":4104,"invalidLutFixtureIdentitiesVerified":True}

class EditableCubeScope(unittest.TestCase):
    def test_complete_ordered_widget_and_native_readbacks(self):
        seq=lines();v=guest();self.assertTrue(cs.success(v));self.assertEqual(set(v["readbacks"]),{"50","100"})
        for k in cs.FALSE:self.assertIs(v[k],False)
        for i in range(len(seq)):
            alternatives=[seq[:i]+seq[i+1:],seq[:i]+[seq[i]]+seq[i:]]
            if i+1<len(seq):alternatives.append(seq[:i]+[seq[i+1],seq[i]]+seq[i+2:])
            for rows in alternatives:self.assertFalse(cs.summarize("\n".join(rows),0)["passed"])
        good="\n".join(seq)
        for text in (good.replace("strength=50","strength=0"),good.replace("strength=100","strength=50"),good.replace("frames=40","frames=39"),good.replace("colorComponents=3840","colorComponents=3839"),
            good.replace("stereoPairs=64000","stereoPairs=63999"),good.replace("channels=2","channels=1"),good.replace("synthetic-result","real-system"),good.replace("SOFTWARE_ONLY","HARDWARE_ONLY"),
            good+"\nCUT_CUBE3D_V1 overall=passed",good+"\nINSTRUMENTATION_FAILED: process crashed",good.replace("CODE: -1","CODE: 0")):
            self.assertFalse(cs.summarize(text,0)["passed"])
        self.assertFalse(cs.summarize(good,1)["passed"])
        for c in ({"readbacks":{}},{"physicalDeviceQualified":True},{"raw":"PRIVATE"},{"instrumentExit":False}):
            bad=dict(v,**c);self.assertFalse(cs.success(bad));self.assertNotIn("PRIVATE",json.dumps(cs.sanitized(bad)))
    def test_exact_runner_id_and_distinct_scope(self):
        def xml(names):return "\n".join(" E: instrumentation (line=4)\n  A: android:name(0x1)=\""+n+"\"\n  A: android:targetPackage(0x2)=\"org.geminert6.cut\"" for n in names)
        names=NATIVE_RUNNERS|{CUBE3D_UI_RUNNER}
        self.assertIn(CUBE3D_UI_RUNNER,validate_instrumentation(xml(names),cube_ui=True))
        for collection,kwargs in ((names,{}),(names,{"cube3d":True}),(names,{"look_ui":True}),(names,{"cube_ui":True,"cube3d":True}),
            (NATIVE_RUNNERS|{CUBE3D_RUNNER},{"cube_ui":True}),(NATIVE_RUNNERS|{LOOK_UI_RUNNER},{"cube_ui":True})):
            with self.assertRaises(RuntimeError):validate_instrumentation(xml(collection),**kwargs)
        sig=signing();r=refs();self.assertTrue(ag.signed(sig));self.assertTrue(ag.refs(r,"b"*64))
        for d in ({"pairedCube3dEditorQaBuild":1},{"pairedCube3dEditorRunner":"wrong"},{"pairedCube3dEditorProviderPrivate":False},{"pairedCube3dEditorLauncherVerified":False},
                  {"pairedCube3dQaBuild":True},{"pairedLookEditorQaBuild":True},{"noDeclaredAppOrTestPermissions":False}):
            self.assertFalse(ag.signed(dict(sig,**d)))
        for d in ({"testSha256":"a"*64},{"invalidLutFixtureIdentitiesVerified":1},{"wrongStrengthControlsRejected":239},{"frames":40.0},{"wrongOrdinalControlsRejected":3119},
                  {"stereoPairs":63999},{"raw":"PRIVATE"}):
            self.assertFalse(ag.refs(dict(r,**d),"b"*64))
    def test_reviewed_workflow_and_variant_adapters(self):
        qa=pathlib.Path(__file__).resolve().parent;root=pathlib.Path(os.environ.get("CUT_QA_WORKFLOW_SOURCE_ROOT",str(qa.parents[2])))
        workflow=(root/".github/workflows/android-native-qualification.yml").read_bytes()
        self.assertEqual(workflow,(qa/"ci/android-emulator-workflow.reviewed.yml").read_bytes())
        for value in (b"default: r0",b"- software-pair-look-ui\n",b"- software-pair-cube3d\n",b"- software-pair-cube3d-ui\n",
            b"cut-android-native-cube3d-editor-qualification",b"CUT-Android-software-pair-cube3d-ui-summary",b"github.actor == github.repository_owner",b"persist-credentials: false"):
            self.assertIn(value,workflow)
        self.assertNotIn(b"  push:",workflow);self.assertNotIn(b"  pull_request:",workflow)
        d=qa.parents[1]/"platform/android"
        build=(d/"build.sh").read_text()
        self.assertIn('if [[ "$LOOK_UI" == 1 ]];then java_src+=("$HERE/tests/lookui/LookEditorRecipe.java");fi',build)
        self.assertIn('if [[ "$CUBE_UI" == 1 ]];then java_src+=("$HERE/tests/cube3dui/LookEditorRecipe.java");fi',build)
        self.assertIn("--editable-calibration",build)
        cube=(d/"tests/cube3dui/LookEditorRecipe.java").read_text();one=(d/"tests/lookui/LookEditorRecipe.java").read_text()
        self.assertIn("Cube3DRender.parse",cube);self.assertNotIn("PairedCurveRender",cube)
        self.assertIn("PairedCurveRender.parse",one);self.assertNotIn("Cube3DRender",one)
        wrapper=(qa/"ci/run-reviewed.sh").read_text();self.assertIn("export CUT_ANDROID_PAIRED_CUBE3D_UI_QA=0",wrapper)
        self.assertIn("software-pair-cube3d-ui) AGGREGATE=aggregate_cube3d_editor.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_PAIRED_CUBE3D_UI_QA=1",wrapper)
        self.assertIn("look_ui_build_diagnostic.py",wrapper)
    def test_fail_closed_aggregate_and_cleanup(self):
        with tempfile.TemporaryDirectory() as td:
            w=pathlib.Path(td);(w/"qualification").mkdir();s=signing();r=refs();q=guest()
            ident={"androidApi":34,"mode":"software-pair-cube3d-ui","appSha256":s["appSha256"],"testSha256":s["testSha256"],"postApkShaVerified":True}
            diag={"phase":"complete","result":"passed","exitCode":0,"markerValid":True}
            def put(n,v):(w/n).write_text(json.dumps(v))
            put("signing.json",s);put("cube3d-ui-fixture.json",r);put("look-ui-build-diagnostic.json",diag)
            put("qualification/identity.json",ident);put("qualification/qualification.json",q)
            def trace(seq):(w/"qualification/steps.tsv").write_text("".join(p+"\tstarted\n"+p+"\tpassed\n" for p in seq))
            def phases(seq):(w/"results.tsv").write_text("".join(p+"\tpassed\n" for p in seq))
            trace(HOST);phases(ag.CI_PHASES)
            with patch.object(ag,"source_evidence",return_value={"sourceBytesAndModesUnchanged":True}),patch.object(ag,"tool_evidence",return_value={"actualPinsVerified":True}),patch.object(ag,"boot_evidence",return_value={"passed":True}),patch.object(ag,"fixture_evidence",return_value={"passed":True}):
                run=lambda rc=0:ag.aggregate(w,rc,w/"pins")
                good=run();self.assertTrue(good["passed"]);self.assertTrue(good["qualification"]["pairedCube3dEditorQualified"])
                for seq in (HOST[:-1],HOST[::-1],HOST+HOST[-1:]):
                    trace(seq);self.assertFalse(run()["passed"])
                trace(HOST)
                for seq in (ag.CI_PHASES[:-1],ag.CI_PHASES[::-1],ag.CI_PHASES+ag.CI_PHASES[-1:]):
                    phases(seq);self.assertFalse(run()["qualification"]["typed3dEditorStrengthQualified"])
                phases(ag.CI_PHASES)
                for f,original,delta in (("signing.json",s,{"pairedCube3dEditorProviderPrivate":False}),("cube3d-ui-fixture.json",r,{"invalidLutFixtureIdentitiesVerified":False}),
                    ("qualification/identity.json",ident,{"mode":"software-pair-cube3d"}),("qualification/qualification.json",q,{"readbacks":{}}),
                    ("look-ui-build-diagnostic.json",diag,{"phase":"editable-chart","result":"failed","exitCode":1})):
                    put(f,dict(original,**delta));self.assertFalse(run()["passed"]);put(f,original)
                self.assertFalse(run(1)["passed"])
            folder=w/"cut-android-summary";folder.mkdir();out=folder/"summary.json";put("cut-android-summary/summary.json",good)
            finish_summary(out,"failed");bad=json.loads(out.read_text())
            self.assertFalse(bad["passed"]);self.assertFalse(bad["qualification"]["typed3dEditorStrengthQualified"]);self.assertFalse(bad["qualification"]["pairedCube3dEditorQualified"])
if __name__=="__main__":unittest.main()
