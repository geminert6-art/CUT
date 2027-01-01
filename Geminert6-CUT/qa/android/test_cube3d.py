"""Strict source/aggregate contracts. These synthetic marker tests never qualify a guest."""
import json,os,pathlib,sys,tempfile,unittest
from unittest.mock import patch
sys.path.insert(0,str(pathlib.Path(__file__).resolve().parent/"ci"))
import cube3d_summary as cs,aggregate_cube3d as ag
from cleanup_owned import finish_summary
from paired_editor_summary import HOST
from verify_apks import validate_instrumentation,CUBE3D_RUNNER,NATIVE_RUNNERS,LOOK_RUNNER,LOOK_UI_RUNNER

def lines():return [cs.PREFIX+x if not x.startswith("instrument-code=") else "INSTRUMENTATION_CODE: -1" for x in cs.expected()]
def guest():return cs.summarize("\n".join(lines()),0)
def signing():
    return {"appSha256":"a"*64,"testSha256":"b"*64,"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"minSdk":28,"targetSdk":36,
        "appAbis":["arm64-v8a","x86_64"],"nativeLoadAlignmentAtLeast16384":True,"zipAlignmentVerified":True,"noDeclaredAppOrTestPermissions":True,
        "instrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification","pairedCube3dQaBuild":True,
        "pairedCube3dRunner":ag.RUNNER,"softwareUiQaBuild":False,"softwareUiFixtureProviderPrivate":False}
def oracle():
    return {"testSha256":"b"*64,"independentTrilinearAndStereoReferences":True,"frames":40,"colorComponents":3840,"stereoPairs":64000,
           "hostStrengths":[0,50,100],"wrongStrengthControlsRejected":240,"wrongOrdinalControlsRejected":3120,"analyticRgbPoints":4104}

class CubeContract(unittest.TestCase):
    def test_two_exact_ordered_native_readbacks_required(self):
        v=guest();self.assertTrue(cs.successful(v));self.assertEqual(set(v["readbacks"]),{"50","100"})
        for k in cs.FALSE:self.assertIs(v[k],False)
        seq=lines()
        for i in range(len(seq)):
            variants=[seq[:i]+seq[i+1:],seq[:i]+[seq[i]]+seq[i:]]
            if i+1<len(seq):variants.append(seq[:i]+[seq[i+1],seq[i]]+seq[i+2:])
            for rows in variants:self.assertFalse(cs.summarize("\n".join(rows),0)["passed"])
        whole="\n".join(seq)
        for s in (whole.replace("strength=50","strength=0"),whole.replace("strength=100","strength=50"),
                  whole.replace("frames=40","frames=39"),whole.replace("colorComponents=3840","colorComponents=3839"),
                  whole.replace("stereoPairs=64000","stereoPairs=63999"),whole.replace("channels=2","channels=1"),
                  whole.replace("SOFTWARE_ONLY","HARDWARE_ONLY"),whole+"\nINSTRUMENTATION_FAILED: Process crashed",
                  whole+"\nCUT_LOOK_V1 overall=passed",whole.replace("CODE: -1","CODE: 0")):
            self.assertFalse(cs.summarize(s,0)["passed"])
        self.assertFalse(cs.summarize(whole,1)["passed"])
        for patch_ in ({"instrumentExit":False},{"readbacks":{}},{"editable3dUiQualified":True},{"secret":"PRIVATE"}):
            bad=dict(v,**patch_);self.assertFalse(cs.successful(bad));self.assertNotIn("PRIVATE",json.dumps(cs.sanitized(bad)))
    def test_exclusive_runner_and_signature(self):
        def xml(names):
            return "\n".join("  E: instrumentation (line=4)\n    A: android:name(0x01)=\""+n+"\"\n    A: android:targetPackage(0x02)=\"org.geminert6.cut\"" for n in names)
        only=NATIVE_RUNNERS|{CUBE3D_RUNNER}
        self.assertIn(CUBE3D_RUNNER,validate_instrumentation(xml(only),cube3d=True))
        for names,opts in ((only,{}),(only,{"look":True}),(only,{"look_ui":True}),(only,{"look_ui":True,"cube3d":True}),
                (NATIVE_RUNNERS|{LOOK_RUNNER},{"cube3d":True}),(NATIVE_RUNNERS|{LOOK_UI_RUNNER},{"cube3d":True})):
            with self.assertRaises(RuntimeError):validate_instrumentation(xml(names),**opts)
        s=signing();self.assertTrue(ag.signed(s))
        for change in ({"pairedCube3dQaBuild":1},{"pairedCube3dRunner":"wrong"},{"softwareUiFixtureProviderPrivate":True},
                       {"pairedLookQaBuild":True},{"pairedLookEditorQaBuild":False},{"pairedUiQaBuild":False},{"noDeclaredAppOrTestPermissions":False}):
            self.assertFalse(ag.signed(dict(s,**change)))
    def test_independent_reference_counts(self):
        v=oracle();self.assertTrue(ag.refs(v,"b"*64))
        for c in ({"testSha256":"a"*64},{"frames":True},{"colorComponents":3839},{"hostStrengths":[25,50,100]},{"wrongStrengthControlsRejected":239},
                  {"wrongOrdinalControlsRejected":3119},{"analyticRgbPoints":4103},{"stereoPairs":64001},{"independentTrilinearAndStereoReferences":1},{"raw":"PRIVATE"}):
            self.assertFalse(ag.refs(dict(v,**c),"b"*64))
    def test_workflow_keeps_repaired_editable_path(self):
        qa=pathlib.Path(__file__).resolve().parent;root=pathlib.Path(os.environ.get("CUT_QA_WORKFLOW_SOURCE_ROOT",str(qa.parents[2])))
        workflow=(root/".github/workflows/android-native-qualification.yml").read_bytes();self.assertEqual(workflow,(qa/"ci/android-emulator-workflow.reviewed.yml").read_bytes())
        for fragment in (b"default: r0",b"- software-pair-look\n",b"- software-pair-look-ui\n",b"- software-pair-cube3d\n",
                         b"CUT-Android-software-pair-cube3d-summary",b"cut-android-native-cube3d-qualification",b"github.actor == github.repository_owner",b"persist-credentials: false"):
            self.assertIn(fragment,workflow)
        self.assertNotIn(b"  push:",workflow);self.assertNotIn(b"  pull_request:",workflow)
        script=(qa/"ci/run-reviewed.sh").read_text()
        self.assertIn("CUT_ANDROID_PAIRED_CUBE3D_QA=0",script)
        self.assertIn("software-pair-cube3d) AGGREGATE=aggregate_cube3d.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_PAIRED_CUBE3D_QA=1",script)
        self.assertIn("look_ui_build_diagnostic.py",script)
        build=(qa.parents[1]/"platform/android/build.sh").read_text()
        self.assertIn("BUILD_STAGE=editable-chart",build);self.assertIn("--editable-calibration",build)
    def test_aggregate_requires_complete_host_and_independent_and_guest(self):
        with tempfile.TemporaryDirectory() as t:
            w=pathlib.Path(t);(w/"qualification").mkdir();s=signing();ref=oracle();q=guest()
            ident={"androidApi":34,"mode":"software-pair-cube3d","appSha256":s["appSha256"],"testSha256":s["testSha256"],"postApkShaVerified":True}
            def put(n,v):(w/n).write_text(json.dumps(v))
            put("signing.json",s);put("cube3d-fixture.json",ref);put("qualification/qualification.json",q);put("qualification/identity.json",ident)
            def trace(seq):(w/"qualification/steps.tsv").write_text("".join(p+"\tstarted\n"+p+"\tpassed\n" for p in seq))
            def phases(seq):(w/"results.tsv").write_text("".join(p+"\tpassed\n" for p in seq))
            trace(HOST);phases(ag.CI_PHASES)
            with patch.object(ag,"source_evidence",return_value={"sourceBytesAndModesUnchanged":True}),patch.object(ag,"tool_evidence",return_value={"actualPinsVerified":True}),patch.object(ag,"boot_evidence",return_value={"passed":True}),patch.object(ag,"fixture_evidence",return_value={"passed":True}):
                run=lambda rc=0:ag.aggregate(w,rc,w/"pins")
                good=run();self.assertTrue(good["passed"]);self.assertTrue(good["qualification"]["pairedCube3dSoftwareQualified"])
                for seq in (HOST[:-1],HOST[::-1],HOST+HOST[-1:]):
                    trace(seq);self.assertFalse(run()["passed"])
                trace(HOST)
                for seq in (ag.CI_PHASES[:-1],ag.CI_PHASES[::-1],ag.CI_PHASES+ag.CI_PHASES[-1:]):
                    phases(seq);self.assertFalse(run()["qualification"]["typed3dStrengthQualified"])
                phases(ag.CI_PHASES)
                for name,value,mutate in (("signing.json",s,{"pairedCube3dRunner":"wrong"}),("cube3d-fixture.json",ref,{"stereoPairs":63999}),
                    ("qualification/qualification.json",q,{"readbacks":{}}),("qualification/identity.json",ident,{"mode":"software-pair-look-ui"})):
                    put(name,dict(value,**mutate));self.assertFalse(run()["passed"]);put(name,value)
                self.assertFalse(run(1)["passed"])
            d=w/"cut-android-summary";d.mkdir();out=d/"summary.json";put("cut-android-summary/summary.json",good)
            finish_summary(out,"failed");v=json.loads(out.read_text())
            self.assertFalse(v["passed"]);self.assertFalse(v["qualification"]["pairedCube3dSoftwareQualified"]);self.assertFalse(v["qualification"]["typed3dStrengthQualified"])
if __name__=="__main__":unittest.main()
