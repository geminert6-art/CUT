#!/usr/bin/env python3
"""Host-only software qualification parser tests. Synthetic receipts never certify Android."""
import hashlib
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest
sys.path.insert(0,str(pathlib.Path(__file__).resolve().parent/"ci"))
from software_profile_summary import STAGES,summarize,semantic_valid
from aggregate_software import SOFTWARE_RUNNER,software_gate,aggregate_software
from aggregate import PHASES
from cleanup_owned import finish_summary
from provision import read_lock,LOCK

def raw(result="passed",audio="passed",code=None):
    lines=["INSTRUMENTATION_STATUS: stream=","CUT_SW_V1 lane=SOFTWARE_ONLY","CUT_SW_V1 audio-rejection="+audio]
    if audio=="passed":
        if result=="passed":stages=[(s,"passed") for s in STAGES]
        elif result=="unsupported":stages=[("fixture","passed"),("named-software","unsupported")]
        elif result=="not-run":stages=[("fixture","not-run")]
        else:stages=[("fixture","passed"),("named-software","passed"),("source-decode","failed")]
        lines.extend("CUT_SW_V1 case=720p30 stage="+s+" result="+r for s,r in stages)
    lines.append("CUT_SW_V1 case=720p30 result="+result)
    complete=audio==result=="passed"
    lines.extend(["INSTRUMENTATION_RESULT: stream=CUT_SW_V1 overall="+("passed" if complete else "failed"),
                  "INSTRUMENTATION_CODE: "+str(code if code is not None else (-1 if complete else 0))])
    return "\n".join(lines)+"\n"

class SoftwareQualification(unittest.TestCase):
    def test_complete_and_rejected(self):
        good=summarize(raw(),0);self.assertTrue(semantic_valid(good));self.assertTrue(good["passed"])
        self.assertIs(good["hardwareQualified"],False)
        for status in ("unsupported","failed","not-run"):
            v=summarize(raw(status),0);self.assertFalse(v["passed"]);self.assertTrue(semantic_valid(v))
            self.assertEqual(v["cases"]["720p30"]["result"],status)
        self.assertFalse(summarize(raw("not-run","failed"),0)["passed"])
        self.assertFalse(summarize(raw(),124)["passed"]);self.assertFalse(summarize(raw(code=0),0)["passed"])
        self.assertFalse(summarize(raw()+"Process crashed\n",0)["passed"])

    def test_invalid_markers_and_privacy(self):
        base=raw();line="CUT_SW_V1 case=720p30 stage=source-decode result=passed"
        for changed in [base.replace(line+"\n",""),base.replace(line,line+"\n"+line),
                base.replace(line,line.replace("720p30","2160p240")),base.replace(line,line.replace("source-decode","unknown")),
                base+line,base+"INSTRUMENTATION_CODE: -1\n",base.replace("lane=SOFTWARE_ONLY","lane=HARDWARE_ONLY"),
                base.replace("CUT_SW_V1","CUT_HP_V1"),base+"CUT_HP_V1 overall=passed\n",base.replace("overall=passed","overall=failed")]:
            v=summarize(changed,0);self.assertFalse(v["passed"]);self.assertFalse(v["markersValid"])
        self.assertNotIn("PRIVATE_",json.dumps(summarize("PRIVATE_PATH_SECRET\n"+base+"PRIVATE_TOKEN\n",0)))

    def test_exact_signed_guest_identity_only(self):
        a="a"*64;b="b"*64;sign={"appSha256":a,"testSha256":b,"softwareOnlyInstrumentationRunner":SOFTWARE_RUNNER}
        ident={"androidApi":34,"appSha256":a,"testSha256":b,"mode":"software-only","postApkShaVerified":True}
        data=summarize(raw(),0)
        for wrong in ({**ident,"androidApi":35},{**ident,"testSha256":"d"*64},{**ident,"postApkShaVerified":False},{**ident,"mode":"high-profile"}):
            self.assertFalse(software_gate(data,wrong,sign)["passed"])
        g=software_gate(data,ident,sign);self.assertTrue(g["passed"]);self.assertTrue(g["720p30SoftwareOnlyQualified"]);self.assertIs(g["hardwareQualified"],False)
        self.assertFalse(software_gate(data,ident,{**sign,"softwareOnlyInstrumentationRunner":"unreviewed"})["passed"])
        self.assertFalse(software_gate({**data,"hardwareQualified":True},ident,sign)["passed"])
        self.assertFalse(software_gate({**data,"privateLeak":"DO_NOT_PUBLISH"},ident,sign)["passed"])
        self.assertNotIn("DO_NOT_PUBLISH",json.dumps(software_gate({**data,"privateLeak":"DO_NOT_PUBLISH"},ident,sign)))

    def test_aggregate_prerequisites_and_cleanup_fail_closed(self):
        a="a"*64;b="b"*64;lock,lockhash=read_lock()
        with tempfile.TemporaryDirectory() as d:
            w=pathlib.Path(d);(w/"qualification").mkdir()
            def save(n,data):(w/n).write_text(json.dumps(data))
            sign={"appSha256":a,"testSha256":b,"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"minSdk":28,"targetSdk":36,
                  "appAbis":["arm64-v8a","x86_64"],"nativeLoadAlignmentAtLeast16384":True,"zipAlignmentVerified":True,
                  "noDeclaredAppOrTestPermissions":True,"instrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification",
                  "softwareOnlyInstrumentationRunner":SOFTWARE_RUNNER}
            save("signing.json",sign)
            save("qualification/identity.json",{"androidApi":34,"appSha256":a,"testSha256":b,"mode":"software-only","postApkShaVerified":True})
            save("qualification/qualification.json",summarize(raw(),0))
            rows=[{"path":"Geminert6-CUT/go.mod","size":10,"mode":0o644,"sha256":"c"*64},
                  {"path":"Geminert6-Suite-Format/go.mod","size":20,"mode":0o644,"sha256":"d"*64}]
            src={"files":rows,"fileCount":2,"manifestSha256":hashlib.sha256(json.dumps(rows,sort_keys=True,separators=(",",":")).encode()).hexdigest()}
            save("source-before.json",src);save("source-after.json",src)
            save("source-identity.json",{"commit":"a"*40,"tree":"b"*40,"archiveSha256":a})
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
            complete=aggregate_software(w,0,LOCK);self.assertTrue(complete["passed"]);self.assertIs(complete["qualification"]["hardwareQualified"],False)
            for p in PHASES:
                (w/"results.tsv").write_text(all_phases.replace(p+"\tpassed",p+"\tfailed"))
                bad=aggregate_software(w,0,LOCK);self.assertFalse(bad["passed"]);self.assertFalse(bad["qualification"]["720p30SoftwareOnlyQualified"])
            (w/"results.tsv").write_text(all_phases)
            self.assertFalse(aggregate_software(w,1,LOCK)["qualification"]["720p30SoftwareOnlyQualified"])
            save("qualification/qualification.json",summarize(raw("unsupported"),0))
            bad=aggregate_software(w,1,LOCK);self.assertFalse(bad["passed"]);self.assertEqual(bad["qualification"]["cases"]["720p30"]["result"],"unsupported")
            out=w/"cut-android-summary";out.mkdir();summary=out/"summary.json";summary.write_text(json.dumps(complete))
            finish_summary(summary,"failed");cleaned=json.loads(summary.read_text())
            self.assertFalse(cleaned["passed"]);self.assertFalse(cleaned["qualification"]["720p30SoftwareOnlyQualified"]);self.assertFalse(cleaned["qualification"]["hardwareQualified"])

    def test_archive_workflow_preserves_owner_and_r0(self):
        qa=pathlib.Path(__file__).resolve().parent
        requested=os.environ.get("CUT_QA_WORKFLOW_SOURCE_ROOT")
        root=pathlib.Path(requested) if requested is not None else qa.parents[2]
        p=root/".github/workflows/android-native-qualification.yml"
        self.assertTrue(p.is_file() and not p.is_symlink());self.assertEqual(root,root.resolve())
        workflow=p.read_text();self.assertEqual(workflow,(qa/"ci/android-emulator-workflow.reviewed.yml").read_text())
        for marker in ("default: r0","- high-profile","- software-only","CUT-Android-software-only-summary",
                       "workflow_dispatch:","github.event.repository.private == false","github.actor == github.repository_owner",
                       "runs-on: ubuntu-24.04","contents: read","persist-credentials: false"):
            self.assertIn(marker,workflow)
        self.assertNotIn("  push:",workflow);self.assertNotIn("  pull_request:",workflow)
        runner=(qa/"ci/run-reviewed.sh").read_text()
        self.assertIn("software-only) AGGREGATE=aggregate_software.py; export CUT_ANDROID_HIGH_FIXTURES=0",runner)
        self.assertIn("r0) AGGREGATE=aggregate.py; export CUT_ANDROID_HIGH_FIXTURES=0",runner)
        self.assertIn("high-profile) AGGREGATE=aggregate_high.py; export CUT_ANDROID_HIGH_FIXTURES=1",runner)

    def test_wrapper_actual_mode_and_failure(self):
        gate=pathlib.Path(__file__).resolve().with_name("run-emulator-gate.sh")
        with tempfile.TemporaryDirectory() as d:
            root=pathlib.Path(d);app=root/"fake-app.apk";test=root/"fake-test.apk"
            app.write_bytes(b"synthetic app");test.write_bytes(b"synthetic test")
            fake=root/"fake-adb"
            fake.write_text(r"""#!/usr/bin/env python3
import os,sys
a=sys.argv[1:]
assert a[:2]==["-s","emulator-5584"];a=a[2:]
if a==["get-state"]:print("device")
elif a[:2]==["shell","getprop"]:print({"ro.kernel.qemu":"1","sys.boot_completed":"1","ro.build.version.sdk":"34"}[a[2]])
elif a[:3]==["shell","pm","path"]:sys.exit(1)
elif a[0]=="install":print("Success")
elif a[:4]==["shell","pm","list","instrumentation"]:
 for name in ("NativeQualification","HighProfileNativeQualification","SoftwareOnlyNativeQualification"):
  print("instrumentation:org.geminert6.cut.qualification/org.geminert6.cut."+name+" (target=org.geminert6.cut)")
elif a[:4]==["shell","am","instrument","-w"]:
 assert a[4:]==["-r","--no-test-api-access","org.geminert6.cut.qualification/org.geminert6.cut.SoftwareOnlyNativeQualification"]
 print(os.environ["SYNTHETIC_SOFTWARE_MARKERS"])
else:raise SystemExit(19)
""")
            fake.chmod(0o700)
            a=hashlib.sha256(app.read_bytes()).hexdigest();b=hashlib.sha256(test.read_bytes()).hexdigest()
            env={**os.environ,"CUT_QA_MODE":"software-only","CUT_QA_ADB":str(fake),"CUT_QA_SERIAL":"emulator-5584",
                 "CUT_QA_APP":str(app),"CUT_QA_TEST":str(test),"CUT_QA_APP_SHA256":a,"CUT_QA_TEST_SHA256":b}
            for mode,expected in (("passed",True),("unsupported",False),("not-run",False)):
                report=root/mode
                run=subprocess.run(["bash",str(gate)],env={**env,"CUT_QA_REPORT":str(report),"SYNTHETIC_SOFTWARE_MARKERS":raw(mode)},
                    cwd=root,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,timeout=20)
                self.assertEqual(run.returncode==0,expected,run.stdout+run.stderr)
                trace=(report/"steps.tsv").read_text()
                self.assertTrue(trace.endswith("record-identity\tpassed\n" if expected else "native-result\tfailed\n"),trace)
                ident=json.loads((report/"identity.json").read_text())
                self.assertEqual(ident["mode"],"software-only");self.assertTrue(ident["postApkShaVerified"])
                self.assertEqual(ident["appSha256"],a);self.assertEqual(ident["testSha256"],b)
                result=json.loads((report/"qualification.json").read_text())
                self.assertEqual(result["passed"],expected);self.assertEqual(result["cases"]["720p30"]["result"],mode);self.assertIs(result["hardwareQualified"],False)

if __name__=="__main__":unittest.main()
