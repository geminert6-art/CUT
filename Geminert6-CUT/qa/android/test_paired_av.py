#!/usr/bin/env python3
"""Host tests for isolated paired evidence. Mock adb exercises dispatch, not native media."""
import hashlib,json,os,pathlib,subprocess,sys,tempfile,unittest
sys.path.insert(0,str(pathlib.Path(__file__).resolve().parent/"ci"))
from paired_av_summary import STAGES,semantic_valid,summarize
from aggregate_paired_av import PAIR_RUNNER,pair_gate,aggregate_pair
from aggregate import PHASES
from qualification_summary import GATE_STEPS
from provision import read_lock,LOCK
from cleanup_owned import finish_summary
from verify_apks import NATIVE_RUNNERS,PAIRED_RUNNER,validate_instrumentation

def raw(fail=None):
    lines=["INSTRUMENTATION_STATUS: stream=CUT_PAIR_V1 lane=SOFTWARE_ONLY"]
    for s in STAGES:
        lines+=["INSTRUMENTATION_STATUS: stream=CUT_PAIR_V1 stage="+s+" result="+("failed" if s==fail else "passed")]
        if s==fail:break
    lines+=["INSTRUMENTATION_RESULT: stream=CUT_PAIR_V1 overall="+("failed" if fail else "passed"),"INSTRUMENTATION_CODE: "+("0" if fail else "-1")]
    return "\n".join(lines)+"\n"

class PairedAV(unittest.TestCase):
    def test_stage_contract(self):
        v=summarize(raw(),0); self.assertTrue(v["passed"]);self.assertTrue(semantic_valid(v))
        for s in STAGES:
            q=summarize(raw(s),0);self.assertFalse(q["passed"]);self.assertTrue(semantic_valid(q))
            self.assertEqual(q["stages"][s],"failed")
        line="INSTRUMENTATION_STATUS: stream=CUT_PAIR_V1 stage=independent-audio result=passed"
        for log in (raw().replace(line+"\n",""),raw().replace(line,line+"\n"+line),raw()+"CUT_UI_V1 overall=passed",
                raw().replace("lane=SOFTWARE_ONLY","lane=HARDWARE_ONLY"),raw()+"INSTRUMENTATION_CODE: -1",
                raw().replace(line,line.replace("independent-audio","unknown")),raw().replace("CODE: -1","CODE: 0"),
                "INSTRUMENTATION_CODE: -1\n"+raw(),raw().replace("CUT_PAIR_V1 overall=passed","CUT_SW_V1 overall=passed"),
                raw()+"Process crashed"):
            self.assertFalse(summarize(log,0)["passed"])
        for rc in (True,-5,1,124):self.assertFalse(summarize(raw(),rc)["passed"])
        self.assertNotIn("PRIVATE",json.dumps(summarize("PRIVATE name\n"+raw(),0)))
    def test_scope_identity(self):
        a="a"*64;b="b"*64;sign={"appSha256":a,"testSha256":b,"pairedAvQaBuild":True,"pairedAvInstrumentationRunner":PAIR_RUNNER,
            "softwareUiQaBuild":False,"softwareUiFixtureProviderPrivate":False}
        id={"androidApi":34,"appSha256":a,"testSha256":b,"mode":"software-pair","postApkShaVerified":True};v=summarize(raw(),0)
        self.assertTrue(pair_gate(v,id,sign)["pairedAvSoftwareQualified"])
        for k in ("hardwareQualified","ordinaryEditorQualified","physicalDeviceQualified","uhd240Qualified"):
            self.assertIs(pair_gate(v,id,sign)[k],False);self.assertFalse(pair_gate({**v,k:True},id,sign)["passed"])
        for change in ({"androidApi":33},{"androidApi":34.0},{"mode":"software-only"},{"testSha256":a},{"postApkShaVerified":1}):
            self.assertFalse(pair_gate(v,{**id,**change},sign)["passed"])
        for change in ({"pairedAvInstrumentationRunner":"bogus"},{"pairedAvQaBuild":1},{"softwareUiQaBuild":True},{"softwareUiFixtureProviderPrivate":True}):
            self.assertFalse(pair_gate(v,id,{**sign,**change})["passed"])
        self.assertFalse(pair_gate({**v,"unreviewed":"sensitive"},id,sign)["passed"])
    def test_isolated_registration(self):
        def xml(rows):return "".join(f'  E: instrumentation (line=2)\n    A: android:name(0x01010003)="{n}"\n    A: android:targetPackage(0x01010021)="org.geminert6.cut"\n' for n in rows)
        legacy=list(sorted(NATIVE_RUNNERS));five=legacy+[PAIRED_RUNNER]
        self.assertEqual(validate_instrumentation(xml(legacy)),NATIVE_RUNNERS)
        self.assertEqual(validate_instrumentation(xml(five),True),set(five))
        for rows,paired in ((five,False),(legacy,True),(five+[PAIRED_RUNNER],True),(legacy+["unrecognized"],True)):
            with self.assertRaises(RuntimeError):validate_instrumentation(xml(rows),paired)
    def test_exact_full_aggregate_and_cleanup(self):
        a="a"*64;b="b"*64;lock,lockhash=read_lock()
        with tempfile.TemporaryDirectory() as temp:
            w=pathlib.Path(temp);(w/"qualification").mkdir()
            def save(n,d):(w/n).write_text(json.dumps(d))
            sign={"appSha256":a,"testSha256":b,"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"minSdk":28,"targetSdk":36,
                  "appAbis":["arm64-v8a","x86_64"],"nativeLoadAlignmentAtLeast16384":True,"zipAlignmentVerified":True,"noDeclaredAppOrTestPermissions":True,
                  "instrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification",
                  "pairedAvInstrumentationRunner":PAIR_RUNNER,"pairedAvQaBuild":True,"softwareUiQaBuild":False,"softwareUiFixtureProviderPrivate":False}
            save("paired-fixture.json",{"actualReferenceVerified":True,"testSha256":b});save("signing.json",sign);save("qualification/qualification.json",summarize(raw(),0))
            save("qualification/identity.json",{"androidApi":34,"appSha256":a,"testSha256":b,"mode":"software-pair","postApkShaVerified":True})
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
            trace=w/"qualification/steps.tsv"
            pairs=[step+"\tstarted\n"+step+"\tpassed\n" for step in GATE_STEPS]
            for kind,bad_trace in (
                    ("missing",None),("empty",""),("truncated","".join(pairs[:-1])),
                    ("unfinished","".join(pairs[:-1])+GATE_STEPS[-1]+"\tstarted\n"),
                    ("failed","".join(pairs[:-1])+GATE_STEPS[-1]+"\tstarted\n"+GATE_STEPS[-1]+"\tfailed\n"),
                    ("out-of-order","".join([pairs[1],pairs[0],*pairs[2:]])),
                    ("duplicate","".join(pairs)+pairs[-1])):
                with self.subTest(host_trace=kind):
                    if bad_trace is None:
                        self.assertFalse(trace.exists())
                    else:
                        trace.write_text(bad_trace)
                    rejected=aggregate_pair(w,0,LOCK)
                    self.assertFalse(rejected["passed"])
                    self.assertFalse(rejected["qualification"]["pairedAvSoftwareQualified"])
            trace.write_text("".join(pairs))
            good=aggregate_pair(w,0,LOCK);self.assertTrue(good["passed"])
            self.assertIs(good["qualificationDiagnostics"]["traceValid"],True)
            self.assertEqual(good["qualificationDiagnostics"]["steps"],dict.fromkeys(GATE_STEPS,"passed"))
            self.assertTrue(good["qualification"]["pairedAvSoftwareQualified"])
            for phase in PHASES:
                (w/"results.tsv").write_text(all_phases.replace(phase+"\tpassed",phase+"\tfailed"))
                q=aggregate_pair(w,0,LOCK);self.assertFalse(q["passed"]);self.assertFalse(q["qualification"]["pairedAvSoftwareQualified"])
            (w/"results.tsv").write_text(all_phases)
            self.assertFalse(aggregate_pair(w,1,LOCK)["qualification"]["pairedAvSoftwareQualified"])
            for fixture in ({},{"actualReferenceVerified":1,"testSha256":b},{"actualReferenceVerified":True,"testSha256":a},{"actualReferenceVerified":True,"testSha256":b,"raw":"SECRET"}):
                save("paired-fixture.json",fixture)
                q=aggregate_pair(w,0,LOCK);self.assertFalse(q["qualification"]["pairedAvSoftwareQualified"])
                self.assertNotIn("SECRET",json.dumps(q))
            save("paired-fixture.json",{"actualReferenceVerified":True,"testSha256":b})
            save("qualification/qualification.json",summarize(raw("actual-render"),0))
            q=aggregate_pair(w,1,LOCK);self.assertFalse(q["passed"]);self.assertEqual(q["qualification"]["stages"]["actual-render"],"failed")
            out=w/"cut-android-summary";out.mkdir();summary=out/"summary.json";summary.write_text(json.dumps(good))
            finish_summary(summary,"failed");q=json.loads(summary.read_text());self.assertFalse(q["passed"]);self.assertFalse(q["qualification"]["pairedAvSoftwareQualified"]);self.assertFalse(q["qualification"]["ordinaryEditorQualified"])
    def test_workflow_and_wrapper_scope(self):
        qa=pathlib.Path(__file__).resolve().parent;requested=os.environ.get("CUT_QA_WORKFLOW_SOURCE_ROOT")
        root=pathlib.Path(requested) if requested is not None else qa.parents[2]
        p=root/".github/workflows/android-native-qualification.yml";self.assertTrue(p.is_file() and not p.is_symlink())
        workflow=p.read_text();self.assertEqual(workflow,(qa/"ci/android-emulator-workflow.reviewed.yml").read_text())
        for mark in ("default: r0","- high-profile","- software-only","- software-ui","- software-pair","CUT-Android-software-pair-summary",
                     "github.event.repository.private == false","github.actor == github.repository_owner","runs-on: ubuntu-24.04","persist-credentials: false"):
            self.assertIn(mark,workflow)
        self.assertNotIn("  push:",workflow);self.assertNotIn("  pull_request:",workflow)
        runner=(qa/"ci/run-reviewed.sh").read_text()
        self.assertIn("export CUT_ANDROID_PAIRED_AV_QA=0",runner)
        self.assertIn("software-pair) AGGREGATE=aggregate_paired_av.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_PAIRED_AV_QA=1",runner)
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
 print("instrumentation:org.geminert6.cut.qualification/org.geminert6.cut.PairedAvQualification (target=org.geminert6.cut)")
elif a[:4]==["shell","am","instrument","-w"]:
 assert a[4:]==["-r","--no-test-api-access","org.geminert6.cut.qualification/org.geminert6.cut.PairedAvQualification"]
 print(os.environ["SYNTHETIC_PAIR_MARKERS"])
else:raise SystemExit(19)
""");fake.chmod(0o700)
            a=hashlib.sha256(app.read_bytes()).hexdigest();b=hashlib.sha256(test.read_bytes()).hexdigest()
            env={**os.environ,"CUT_QA_MODE":"software-pair","CUT_QA_ADB":str(fake),"CUT_QA_SERIAL":"emulator-5584","CUT_QA_APP":str(app),"CUT_QA_TEST":str(test),
                 "CUT_QA_APP_SHA256":a,"CUT_QA_TEST_SHA256":b}
            for label,log,expected in (("complete",raw(),True),("failed",raw("independent-audio"),False),("wrong",raw().replace("CUT_PAIR_V1","CUT_SW_V1"),False)):
                report=root/label
                run=subprocess.run(["bash",str(qa/"run-emulator-gate.sh")],env={**env,"CUT_QA_REPORT":str(report),"SYNTHETIC_PAIR_MARKERS":log},
                    cwd=root,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,timeout=20)
                self.assertEqual(run.returncode==0,expected,run.stdout+run.stderr)
                trace=(report/"steps.tsv").read_text();self.assertTrue(trace.endswith("record-identity\tpassed\n" if expected else "native-result\tfailed\n"))
                ident=json.loads((report/"identity.json").read_text())
                self.assertEqual(ident["mode"],"software-pair");self.assertTrue(ident["postApkShaVerified"]);self.assertEqual(ident["appSha256"],a);self.assertEqual(ident["testSha256"],b)
                q=json.loads((report/"qualification.json").read_text());self.assertEqual(q["passed"],expected);self.assertFalse(q["hardwareQualified"]);self.assertFalse(q["ordinaryEditorQualified"])

if __name__=="__main__":unittest.main()
