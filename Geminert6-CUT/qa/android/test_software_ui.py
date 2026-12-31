#!/usr/bin/env python3
"""Pure host tests for the strict actual software-only UI evidence contract."""
import hashlib
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest
sys.path.insert(0,str(pathlib.Path(__file__).resolve().parent/"ci"))
from software_ui_summary import STAGES,summarize,semantic_valid
from aggregate_software_ui import UI_RUNNER,ui_gate,aggregate_ui
from aggregate import PHASES
from cleanup_owned import finish_summary
from provision import read_lock,LOCK
from verify_apks import validate_qa_provider

def raw(fail=None,code=None):
    lines=["INSTRUMENTATION_STATUS: stream=","CUT_UI_V1 lane=SOFTWARE_ONLY","CUT_UI_V1 picker=synthetic-result"]
    for stage in STAGES:
        lines.append("CUT_UI_V1 stage="+stage+" result="+("failed" if stage==fail else "passed"))
        if stage==fail:break
    lines.extend(["INSTRUMENTATION_RESULT: stream=CUT_UI_V1 overall="+("failed" if fail else "passed"),
                  "INSTRUMENTATION_CODE: "+str(code if code is not None else (0 if fail else -1))])
    return "\n".join(lines)+"\n"

class SoftwareUI(unittest.TestCase):
    def test_actual_complete_order_and_nonpass(self):
        q=summarize(raw(),0);self.assertTrue(q["passed"]);self.assertTrue(semantic_valid(q))
        self.assertFalse(q["hardwareQualified"]);self.assertFalse(q["systemPickerQualified"])
        for stage in STAGES:
            d=summarize(raw(stage),0);self.assertTrue(semantic_valid(d));self.assertFalse(d["passed"]);self.assertEqual(d["stages"][stage],"failed")
        self.assertFalse(summarize(raw(),124)["passed"]);self.assertFalse(summarize(raw(code=0),0)["passed"])
        self.assertFalse(summarize(raw()+"Process crashed\n",0)["passed"])
    def test_malformed_wrong_scope_and_private_text(self):
        base=raw();line="CUT_UI_V1 stage=native-render result=passed"
        for log in (base.replace(line+"\n",""),base.replace(line,line+"\n"+line),base+line,
            base.replace("picker=synthetic-result","picker=real-device"),base.replace("lane=SOFTWARE_ONLY","lane=HARDWARE_ONLY"),
            base.replace(line,line.replace("native-render","unreviewed")),base+"CUT_SW_V1 overall=passed\n",base+"INSTRUMENTATION_CODE: -1\n"):
            self.assertFalse(summarize(log,0)["passed"]);self.assertFalse(summarize(log,0)["markersValid"])
        self.assertNotIn("SECRET_",json.dumps(summarize("SECRET_PATH\n"+base+"SECRET_PRIVATE\n",0)))
    def test_exact_signed_qa_provider_and_guest(self):
        a="a"*64;b="b"*64;sign={"appSha256":a,"testSha256":b,"softwareUiInstrumentationRunner":UI_RUNNER,
                                "softwareUiQaBuild":True,"softwareUiFixtureProviderPrivate":True}
        ident={"androidApi":34,"appSha256":a,"testSha256":b,"mode":"software-ui","postApkShaVerified":True}
        d=summarize(raw(),0);q=ui_gate(d,ident,sign);self.assertTrue(q["softwareOnlyUiQualified"]);self.assertTrue(q["syntheticContentResolverQualified"])
        self.assertFalse(q["hardwareQualified"]);self.assertFalse(q["systemPickerQualified"])
        for i in ({**ident,"androidApi":35},{**ident,"mode":"software-only"},{**ident,"testSha256":"d"*64},{**ident,"postApkShaVerified":False}):
            self.assertFalse(ui_gate(d,i,sign)["passed"])
        for s in ({**sign,"softwareUiQaBuild":False},{**sign,"softwareUiFixtureProviderPrivate":False},{**sign,"softwareUiInstrumentationRunner":"unreviewed"}):
            self.assertFalse(ui_gate(d,ident,s)["passed"])
        self.assertFalse(ui_gate({**d,"systemPickerQualified":True},ident,sign)["passed"]);self.assertFalse(ui_gate({**d,"hardwareQualified":True},ident,sign)["passed"])
        self.assertNotIn("SECRET_",json.dumps(ui_gate({**d,"privateRecord":"SECRET_DATA"},ident,sign)))
    def test_provider_is_absent_or_exact_nonexported(self):
        xml='''      E: provider (line=9)
        A: http://schemas.android.com/apk/res/android:name(0x01010003)=".SoftwareUiFixtureProvider" (Raw: ".SoftwareUiFixtureProvider")
        A: http://schemas.android.com/apk/res/android:exported(0x01010010)=false
        A: http://schemas.android.com/apk/res/android:authorities(0x01010018)="org.geminert6.cut.qa.fixture" (Raw: "org.geminert6.cut.qa.fixture")
        A: http://schemas.android.com/apk/res/android:grantUriPermissions(0x0101001b)=false
'''
        self.assertTrue(validate_qa_provider(xml,True));self.assertFalse(validate_qa_provider("",False))
        for data,mode in ((xml,False),("",True),(xml+xml,True),(xml.replace("=false","=true",1),True),
            (xml.replace("org.geminert6.cut.qa.fixture","unreviewed"),True),(xml.replace("SoftwareUiFixtureProvider","unreviewed"),True),
            (xml+'        A: http://schemas.android.com/apk/res/android:readPermission(0x01010007)="unreviewed"\n',True)):
            with self.assertRaises(RuntimeError):validate_qa_provider(data,mode)
    def test_exact_full_aggregate_and_cleanup(self):
        a="a"*64;b="b"*64;lock,lockhash=read_lock()
        with tempfile.TemporaryDirectory() as temp:
            w=pathlib.Path(temp);(w/"qualification").mkdir()
            def save(n,d):(w/n).write_text(json.dumps(d))
            sign={"appSha256":a,"testSha256":b,"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"minSdk":28,"targetSdk":36,
                  "appAbis":["arm64-v8a","x86_64"],"nativeLoadAlignmentAtLeast16384":True,"zipAlignmentVerified":True,"noDeclaredAppOrTestPermissions":True,
                  "instrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification",
                  "softwareUiInstrumentationRunner":UI_RUNNER,"softwareUiQaBuild":True,"softwareUiFixtureProviderPrivate":True}
            save("signing.json",sign);save("qualification/qualification.json",summarize(raw(),0))
            save("qualification/identity.json",{"androidApi":34,"appSha256":a,"testSha256":b,"mode":"software-ui","postApkShaVerified":True})
            rows=[{"path":"Geminert6-CUT/go.mod","size":10,"mode":0o644,"sha256":"c"*64},{"path":"Geminert6-Suite-Format/go.mod","size":20,"mode":0o644,"sha256":"d"*64}]
            src={"files":rows,"fileCount":2,"manifestSha256":hashlib.sha256(json.dumps(rows,sort_keys=True,separators=(",",":")).encode()).hexdigest()}
            save("source-before.json",src);save("source-after.json",src);save("source-identity.json",{"commit":"a"*40,"tree":"b"*40,"archiveSha256":a})
            save("tools.json",{"lockSha256":lockhash,"go":lock["goVersion"],"jdk":lock["jdkVersion"],"xMobile":lock["xMobile"],
                "androidPlatform":lock["androidPlatform"],"androidBuildTools":lock["androidBuildTools"],"androidPlatformTools":lock["androidPlatformTools"],
                "androidNDK":lock["androidNDK"],"emulatorPin":lock["emulator"],"systemImagePin":lock["systemImage"],"fixtureFFmpeg":"synthetic-parser-test"})
            fixtures={}
            for n,samples,channels,rate in (("silent.mp4",0,0,0),("tone.mp4",153600,2,48000)):
                fixtures[n]={"sha256":a,"videoFrames":96,"fps":30,"width":1280,"height":720,"progressive":True,"color":"bt709-limited-8bit",
                             "audioSamples":samples,"audioChannels":channels,"sampleRate":rate,"actualDecodedProfileVerified":True}
            save("fixtures.json",{"fixtures":fixtures,"passed":True})
            save("boot.json",{"emulator":lock["emulator"],"guestApi":34,"guestAbi":"x86_64","kernelQemu":True,"kvmUsable":True,"onlyOwnedGuest":True})
            all_phases="".join(p+"\tpassed\n" for p in PHASES);(w/"results.tsv").write_text(all_phases)
            good=aggregate_ui(w,0,LOCK);self.assertTrue(good["passed"])
            for phase in PHASES:
                (w/"results.tsv").write_text(all_phases.replace(phase+"\tpassed",phase+"\tfailed"))
                q=aggregate_ui(w,0,LOCK);self.assertFalse(q["passed"]);self.assertFalse(q["qualification"]["softwareOnlyUiQualified"])
            (w/"results.tsv").write_text(all_phases)
            self.assertFalse(aggregate_ui(w,1,LOCK)["qualification"]["softwareOnlyUiQualified"])
            save("qualification/qualification.json",summarize(raw("private-preview"),0))
            q=aggregate_ui(w,1,LOCK);self.assertFalse(q["passed"]);self.assertEqual(q["qualification"]["stages"]["private-preview"],"failed")
            out=w/"cut-android-summary";out.mkdir();summary=out/"summary.json";summary.write_text(json.dumps(good))
            finish_summary(summary,"failed");q=json.loads(summary.read_text());self.assertFalse(q["passed"]);self.assertFalse(q["qualification"]["softwareOnlyUiQualified"]);self.assertFalse(q["qualification"]["syntheticContentResolverQualified"])
    def test_workflow_and_wrapper_scope(self):
        qa=pathlib.Path(__file__).resolve().parent;requested=os.environ.get("CUT_QA_WORKFLOW_SOURCE_ROOT")
        root=pathlib.Path(requested) if requested is not None else qa.parents[2]
        p=root/".github/workflows/android-native-qualification.yml";self.assertTrue(p.is_file() and not p.is_symlink())
        workflow=p.read_text();self.assertEqual(workflow,(qa/"ci/android-emulator-workflow.reviewed.yml").read_text())
        for mark in ("default: r0","- high-profile","- software-only","- software-ui","CUT-Android-software-ui-summary",
                     "github.event.repository.private == false","github.actor == github.repository_owner","runs-on: ubuntu-24.04","persist-credentials: false"):
            self.assertIn(mark,workflow)
        self.assertNotIn("  push:",workflow);self.assertNotIn("  pull_request:",workflow)
        runner=(qa/"ci/run-reviewed.sh").read_text()
        self.assertIn("export CUT_ANDROID_SOFTWARE_UI_QA=0",runner)
        self.assertIn("software-ui) AGGREGATE=aggregate_software_ui.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_SOFTWARE_UI_QA=1",runner)
        with tempfile.TemporaryDirectory() as d:
            root=pathlib.Path(d);app=root/"fake-app.apk";test=root/"fake-test.apk";app.write_bytes(b"synthetic app");test.write_bytes(b"synthetic test")
            fake=root/"fake-adb"
            fake.write_text(r"""#!/usr/bin/env python3
import os,sys
a=sys.argv[1:];assert a[:2]==["-s","emulator-5584"];a=a[2:]
if a==["get-state"]:print("device")
elif a[:2]==["shell","getprop"]:print({"ro.kernel.qemu":"1","sys.boot_completed":"1","ro.build.version.sdk":"34"}[a[2]])
elif a[:3]==["shell","pm","path"]:sys.exit(1)
elif a[0]=="install":print("Success")
elif a[:4]==["shell","pm","list","instrumentation"]:
 print("instrumentation:org.geminert6.cut.qualification/org.geminert6.cut.SoftwareUiEditorQualification (target=org.geminert6.cut)")
elif a[:4]==["shell","am","instrument","-w"]:
 assert a[4:]==["-r","--no-test-api-access","org.geminert6.cut.qualification/org.geminert6.cut.SoftwareUiEditorQualification"]
 print(os.environ["SYNTHETIC_UI_MARKERS"])
else:raise SystemExit(19)
""");fake.chmod(0o700)
            a=hashlib.sha256(app.read_bytes()).hexdigest();b=hashlib.sha256(test.read_bytes()).hexdigest()
            env={**os.environ,"CUT_QA_MODE":"software-ui","CUT_QA_ADB":str(fake),"CUT_QA_SERIAL":"emulator-5584","CUT_QA_APP":str(app),"CUT_QA_TEST":str(test),
                 "CUT_QA_APP_SHA256":a,"CUT_QA_TEST_SHA256":b}
            for label,log,expected in (("complete",raw(),True),("failed",raw("private-preview"),False),("wrong",raw().replace("CUT_UI_V1","CUT_SW_V1"),False)):
                report=root/label
                run=subprocess.run(["bash",str(qa/"run-emulator-gate.sh")],env={**env,"CUT_QA_REPORT":str(report),"SYNTHETIC_UI_MARKERS":log},
                    cwd=root,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,timeout=20)
                self.assertEqual(run.returncode==0,expected,run.stdout+run.stderr)
                trace=(report/"steps.tsv").read_text();self.assertTrue(trace.endswith("record-identity\tpassed\n" if expected else "native-result\tfailed\n"))
                ident=json.loads((report/"identity.json").read_text())
                self.assertEqual(ident["mode"],"software-ui");self.assertTrue(ident["postApkShaVerified"]);self.assertEqual(ident["appSha256"],a);self.assertEqual(ident["testSha256"],b)
                q=json.loads((report/"qualification.json").read_text());self.assertEqual(q["passed"],expected);self.assertFalse(q["hardwareQualified"]);self.assertFalse(q["systemPickerQualified"])

if __name__=="__main__":unittest.main()
