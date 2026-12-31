#!/usr/bin/env python3
"""Pure host-only high-profile evidence contract. No Android or remote execution."""
import json
import os
import pathlib
import sys
import tempfile
import unittest
sys.path.insert(0,str(pathlib.Path(__file__).resolve().parent/"ci"))
from high_profile_summary import CASES,STAGES,summarize,semantic_valid
from aggregate_high import HIGH_RUNNER,high_gate,verified_high_fixtures
from verify_high_fixture import FIXTURES
from verify_apks import validate_instrumentation

def raw(low="passed",high="passed",audio="passed",exit_code=None):
    lines=["INSTRUMENTATION_STATUS: stream=","CUT_HP_V1 audio-rejection="+audio,"INSTRUMENTATION_STATUS_CODE: 0"]
    for case,verdict in zip(CASES,(low,high)):
        if audio=="passed":
            if verdict=="passed":stages=[(s,"passed") for s in STAGES]
            elif verdict=="unsupported":stages=[("fixture","passed"),("named-hardware","unsupported")]
            elif verdict=="not-run":stages=[("fixture","not-run")]
            else:stages=[("fixture","passed"),("named-hardware","passed"),("source-decode","failed")]
            lines.extend("CUT_HP_V1 case="+case+" stage="+s+" result="+r for s,r in stages)
        lines.append("CUT_HP_V1 case="+case+" result="+verdict)
    complete=audio==low==high=="passed"
    lines.append("INSTRUMENTATION_RESULT: stream=CUT_HP_V1 overall="+("passed" if complete else "failed"))
    lines.append("INSTRUMENTATION_CODE: "+str(exit_code if exit_code is not None else (-1 if complete else 0)))
    return "\n".join(lines)+"\n"

class Parser(unittest.TestCase):
    def test_actual_complete_sequence_only(self):
        v=summarize(raw(),0);self.assertTrue(v["passed"]);self.assertTrue(semantic_valid(v))
        for k in CASES:self.assertEqual(v["cases"][k]["result"],"passed")
        self.assertFalse(summarize(raw(),124)["passed"])
        self.assertFalse(summarize(raw(exit_code=0),0)["passed"])
        self.assertFalse(summarize(raw()+"Process crashed\n",0)["passed"])
    def test_unsupported_missing_and_failure_are_never_pass(self):
        for low,high in [("unsupported","unsupported"),("passed","unsupported"),("passed","not-run"),("passed","failed"),("failed","passed")]:
            with self.subTest(low=low,high=high):
                v=summarize(raw(low,high),0);self.assertFalse(v["passed"]);self.assertTrue(semantic_valid(v))
                self.assertEqual(v["cases"]["720p30"]["result"],low);self.assertEqual(v["cases"]["2160p240"]["result"],high)
        v=summarize(raw("not-run","not-run","failed"),0);self.assertFalse(v["passed"]);self.assertTrue(semantic_valid(v))
    def test_malformed_duplicate_missing_out_of_order(self):
        line="CUT_HP_V1 case=720p30 stage=source-decode result=passed"
        base=raw()
        for log in [base.replace(line+"\n",""),base.replace(line,line+"\n"+line),
                    base.replace(line,"CUT_HP_V1 case=2160p240 stage=source-decode result=passed"),
                    base.replace(line,"CUT_HP_V1 case=720p30 stage=unknown result=passed"),
                    base+line,base+"INSTRUMENTATION_CODE: -1\n",base.replace("CUT_HP_V1 overall=passed","CUT_HP_V1 overall=failed")]:
            with self.subTest(log=log[-150:]):
                v=summarize(log,0);self.assertFalse(v["passed"]);self.assertFalse(v["markersValid"])
    def test_no_arbitrary_log_values_leak(self):
        v=summarize("PRIVATE_PATH_SECRET\n"+raw("unsupported","unsupported")+"PRIVATE_CONSOLE_TOKEN\n",0)
        self.assertNotIn("PRIVATE",json.dumps(v))
    def test_aggregate_requires_exact_identity_and_actual_profile(self):
        a="a"*64;b="b"*64
        sign={"appSha256":a,"testSha256":b,"highProfileInstrumentationRunner":HIGH_RUNNER}
        ident={"androidApi":34,"appSha256":a,"testSha256":b,"mode":"high-profile","postApkShaVerified":True}
        g=high_gate(summarize(raw(),0),ident,sign);self.assertTrue(g["passed"]);self.assertTrue(g["720p30Qualified"]);self.assertTrue(g["2160p240Qualified"])
        g=high_gate(summarize(raw("passed","unsupported"),0),ident,sign)
        self.assertFalse(g["passed"]);self.assertTrue(g["720p30Qualified"]);self.assertFalse(g["2160p240Qualified"])
        for wrong in ({**ident,"androidApi":35},{**ident,"testSha256":"d"*64},{**ident,"postApkShaVerified":False},{**ident,"mode":"r0"}):
            g=high_gate(summarize(raw(),0),wrong,sign);self.assertFalse(g["passed"]);self.assertFalse(g["720p30Qualified"])
        v=summarize(raw(),0);v["cases"]["2160p240"]["stages"]["native-render"]="not-observed"
        g=high_gate(v,ident,sign);self.assertFalse(g["passed"]);self.assertFalse(g["2160p240Qualified"])
    def test_fixture_receipts_are_paired_and_motion_required(self):
        a="a"*64;data={"fixtures":{},"passed":True}
        for name,(w,h,fps,n,tb,step) in FIXTURES.items():
            data["fixtures"][name]={"sha256":a,"width":w,"height":h,"fps":fps,"frames":n,
                "timeBaseDenominator":tb,"frameStep":step,"distinctFrames":n,"videoOnly":True,
                "color":"bt709-limited-8bit","temporalMarkerVerified":True if name=="high-uhd240.mp4" else None,"actualDecodedProfileVerified":True}
        base={"fixtures":{"silent.mp4":{"sha256":a}}}
        with tempfile.TemporaryDirectory() as d:
            root=pathlib.Path(d);p=root/"high-fixtures.json";p.write_text(json.dumps(data))
            self.assertTrue(verified_high_fixtures(root,base)["passed"])
            self.assertFalse(verified_high_fixtures(root,{"fixtures":{"silent.mp4":{"sha256":"b"*64}}})["passed"])
            data["fixtures"]["high-uhd240.mp4"]["distinctFrames"]=1;p.write_text(json.dumps(data))
            self.assertFalse(verified_high_fixtures(root,base)["passed"])
    def test_full_aggregate_and_cleanup_fail_closed(self):
        # Synthetic receipts exercise the host parser only: they are not
        # Android execution evidence and are never published as such.
        import hashlib
        from aggregate import PHASES
        from aggregate_high import aggregate_high
        from provision import read_lock,LOCK
        from cleanup_owned import finish_summary
        a="a"*64;b="b"*64
        lock,lockhash=read_lock()
        with tempfile.TemporaryDirectory() as d:
            w=pathlib.Path(d);(w/"qualification").mkdir()
            def save(n,data):(w/n).write_text(json.dumps(data))
            sign={"appSha256":a,"testSha256":b,"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"minSdk":28,"targetSdk":36,
                  "appAbis":["arm64-v8a","x86_64"],"nativeLoadAlignmentAtLeast16384":True,"zipAlignmentVerified":True,
                  "noDeclaredAppOrTestPermissions":True,"instrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification",
                  "highProfileInstrumentationRunner":HIGH_RUNNER}
            save("signing.json",sign)
            save("qualification/identity.json",{"androidApi":34,"appSha256":a,"testSha256":b,"mode":"high-profile","postApkShaVerified":True})
            save("qualification/qualification.json",summarize(raw(),0))
            rows=[{"path":"Geminert6-CUT/go.mod","size":10,"mode":0o644,"sha256":"c"*64},
                  {"path":"Geminert6-Suite-Format/go.mod","size":20,"mode":0o644,"sha256":"d"*64}]
            src={"files":rows,"fileCount":2,"manifestSha256":hashlib.sha256(json.dumps(rows,sort_keys=True,separators=(",",":")).encode()).hexdigest()}
            save("source-before.json",src);save("source-after.json",src)
            save("source-identity.json",{"commit":"a"*40,"tree":"b"*40,"archiveSha256":a})
            save("tools.json",{"lockSha256":lockhash,"go":lock["goVersion"],"jdk":lock["jdkVersion"],"xMobile":lock["xMobile"],
                "androidPlatform":lock["androidPlatform"],"androidBuildTools":lock["androidBuildTools"],"androidPlatformTools":lock["androidPlatformTools"],
                "androidNDK":lock["androidNDK"],"emulatorPin":lock["emulator"],"systemImagePin":lock["systemImage"],"fixtureFFmpeg":"synthetic-parser-test"})
            old={}
            for n,samples,channels,rate in (("silent.mp4",0,0,0),("tone.mp4",153600,2,48000)):
                old[n]={"sha256":a,"videoFrames":96,"fps":30,"width":1280,"height":720,"progressive":True,"color":"bt709-limited-8bit",
                    "audioSamples":samples,"audioChannels":channels,"sampleRate":rate,"actualDecodedProfileVerified":True}
            save("fixtures.json",{"fixtures":old,"passed":True})
            high={}
            for n,(width,height,fps,frames,tb,step) in FIXTURES.items():
                high[n]={"sha256":a,"width":width,"height":height,"fps":fps,"frames":frames,"timeBaseDenominator":tb,"frameStep":step,
                    "distinctFrames":frames,"videoOnly":True,"color":"bt709-limited-8bit",
                    "temporalMarkerVerified":True if n=="high-uhd240.mp4" else None,"actualDecodedProfileVerified":True}
            save("high-fixtures.json",{"fixtures":high,"passed":True})
            save("boot.json",{"emulator":lock["emulator"],"guestApi":34,"guestAbi":"x86_64","kernelQemu":True,"kvmUsable":True,"onlyOwnedGuest":True})
            all_phases="".join(p+"\tpassed\n" for p in PHASES)
            (w/"results.tsv").write_text(all_phases)
            complete=aggregate_high(w,0,LOCK);self.assertTrue(complete["passed"])
            self.assertFalse(aggregate_high(w,1,LOCK)["passed"])
            (w/"results.tsv").write_text(all_phases+"source-after\tfailed\nsource-after\tpassed\n")
            bad=aggregate_high(w,0,LOCK);self.assertFalse(bad["passed"]);self.assertFalse(bad["qualification"]["720p30Qualified"])
            (w/"results.tsv").write_text(all_phases.replace("instrumentation\tpassed","instrumentation\tfailed"))
            save("qualification/qualification.json",summarize(raw("passed","unsupported"),0))
            blocked=aggregate_high(w,1,LOCK);self.assertFalse(blocked["passed"])
            self.assertTrue(blocked["qualification"]["720p30Qualified"]);self.assertFalse(blocked["qualification"]["2160p240Qualified"])
            save("qualification/qualification.json",{**summarize(raw(),0),"privateLeak":"DO_NOT_PUBLISH"})
            malformed=aggregate_high(w,1,LOCK);self.assertFalse(malformed["passed"]);self.assertNotIn("DO_NOT_PUBLISH",json.dumps(malformed))
            out=w/"cut-android-summary";out.mkdir();summary=out/"summary.json";summary.write_text(json.dumps(complete))
            finish_summary(summary,"failed")
            cleaned=json.loads(summary.read_text());self.assertFalse(cleaned["passed"])
            self.assertFalse(cleaned["qualification"]["720p30Qualified"]);self.assertFalse(cleaned["qualification"]["2160p240Qualified"])
    def test_workflow_keeps_original_default_and_owner_scope(self):
        qa=pathlib.Path(__file__).resolve().parent
        # The actual hosted harness archives only the two reviewed source
        # trees. It supplies exact workflow bytes separately from its pinned
        # commit so this static assertion is never silently skipped.
        requested=os.environ.get("CUT_QA_WORKFLOW_SOURCE_ROOT")
        root=pathlib.Path(requested) if requested is not None else qa.parents[2]
        self.assertTrue(root.is_absolute())
        self.assertEqual(root,root.resolve())
        paths=[root/".github/workflows/android-native-qualification.yml",qa/"ci/android-emulator-workflow.reviewed.yml",
               root/".github/workflows/android-high-profile-qualification.yml"]
        for path in paths:self.assertTrue(path.is_file() and not path.is_symlink())
        existing,template,optional=[path.read_text() for path in paths]
        self.assertEqual(existing,template)
        self.assertIn("qualification_mode:",existing);self.assertIn("default: r0",existing)
        self.assertIn("- high-profile",existing);self.assertIn("inputs.qualification_mode",existing)
        self.assertIn("CUT-Android-native-emulator-summary",existing)
        for workflow in (existing,optional):
            self.assertIn("workflow_dispatch:",workflow)
            self.assertIn("github.event.repository.private == false",workflow)
            self.assertIn("github.actor == github.repository_owner",workflow)
            self.assertIn("runs-on: ubuntu-24.04",workflow)
            self.assertIn("contents: read",workflow)
            self.assertIn("persist-credentials: false",workflow)
            self.assertNotIn("  push:",workflow);self.assertNotIn("  pull_request:",workflow)
    def test_high_mode_emulator_wrapper_requires_actual_profile_results(self):
        # Only a synthetic adb executable: this checks exact wrapper routing,
        # result/identity evidence and fail-closed semantics, not Android.
        import hashlib
        import subprocess
        gate=pathlib.Path(__file__).resolve().with_name("run-emulator-gate.sh")
        with tempfile.TemporaryDirectory() as d:
            root=pathlib.Path(d)
            app=root/"fake-app.apk";test=root/"fake-test.apk"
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
 print("instrumentation:org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification (target=org.geminert6.cut)")
 print("instrumentation:org.geminert6.cut.qualification/org.geminert6.cut.HighProfileNativeQualification (target=org.geminert6.cut)")
elif a[:4]==["shell","am","instrument","-w"]:
 assert a[4:]==["-r","--no-test-api-access","org.geminert6.cut.qualification/org.geminert6.cut.HighProfileNativeQualification"]
 print(os.environ["SYNTHETIC_HIGH_MARKERS"])
else:raise SystemExit(19)
""")
            fake.chmod(0o700)
            app_sha=hashlib.sha256(app.read_bytes()).hexdigest()
            test_sha=hashlib.sha256(test.read_bytes()).hexdigest()
            env={**os.environ,"CUT_QA_MODE":"high-profile","CUT_QA_ADB":str(fake),"CUT_QA_SERIAL":"emulator-5584",
                "CUT_QA_APP":str(app),"CUT_QA_TEST":str(test),"CUT_QA_APP_SHA256":app_sha,"CUT_QA_TEST_SHA256":test_sha}
            for label,markers,expected in (("pass",raw(),True),("unsupported",raw("passed","unsupported"),False),
                                           ("missing",raw("passed","not-run"),False)):
                report=root/label
                run=subprocess.run(["bash",str(gate)],env={**env,"CUT_QA_REPORT":str(report),"SYNTHETIC_HIGH_MARKERS":markers},
                                   cwd=root,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,timeout=20)
                self.assertEqual(run.returncode==0,expected,run.stdout+run.stderr)
                trace=(report/"steps.tsv").read_text()
                self.assertTrue(trace.endswith("record-identity\tpassed\n" if expected else "native-result\tfailed\n"),trace)
                identity=json.loads((report/"identity.json").read_text())
                self.assertEqual(identity["mode"],"high-profile");self.assertTrue(identity["postApkShaVerified"])
                self.assertEqual(identity["appSha256"],app_sha);self.assertEqual(identity["testSha256"],test_sha)
                result=json.loads((report/"qualification.json").read_text())
                self.assertEqual(result["passed"],expected)
                self.assertEqual(result["cases"]["2160p240"]["result"],("passed" if expected else ("unsupported" if label=="unsupported" else "not-run")))
    def test_exact_four_runners_same_target(self):
        def entry(name,target="org.geminert6.cut"):
            return '      E: instrumentation (line=4)\n        A: http://schemas.android.com/apk/res/android:name(0x01010003)="'+name+'"\n        A: http://schemas.android.com/apk/res/android:targetPackage(0x01010021)="'+target+'"\n'
        r0=entry("org.geminert6.cut.NativeQualification");high=entry("org.geminert6.cut.HighProfileNativeQualification")
        sw=entry("org.geminert6.cut.SoftwareOnlyNativeQualification")
        ui=entry("org.geminert6.cut.SoftwareUiEditorQualification")
        self.assertEqual(len(validate_instrumentation(r0+high+sw+ui)),4)
        for xml in (r0,high,r0+r0,r0+high,r0+high+sw,r0+entry("org.geminert6.cut.HighProfileNativeQualification","wrong.target")+sw+ui,r0+high+sw+entry("unreviewed"),r0+high+sw+ui+entry("unreviewed")):
            with self.assertRaises(RuntimeError):validate_instrumentation(xml)

if __name__=="__main__":unittest.main()
