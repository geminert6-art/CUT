"""Host contract and negative cases only. No mock can qualify an Android Activity or hardware."""
import hashlib,json,os,pathlib,re,subprocess,sys,tempfile,unittest,xml.etree.ElementTree as ET
sys.path.insert(0,str(pathlib.Path(__file__).resolve().parent/"ci"))
import paired_editor_summary as pe
from aggregate_paired_editor import CI_PHASES,PAIR_UI_RUNNER,aggregate_editor
from cleanup_owned import finish_summary
from provision import read_lock,LOCK
from ci.verify_apks import validate_paired_editor_entry,validate_qa_provider,validate_instrumentation,NATIVE_RUNNERS,PAIRED_EDITOR_RUNNER
ROOT=pathlib.Path(__file__).resolve().parents[2]
D=ROOT/'platform/android';A='{http://schemas.android.com/apk/res/android}'
def run_log():
    lines=[pe.PREFIX+'lane=SOFTWARE_ONLY',pe.PREFIX+'picker=synthetic-result']
    for phase in pe.STAGES:
        if phase in pe.STAGE_MARKERS:lines.append(pe.PREFIX+pe.STAGE_MARKERS[phase])
        lines.append(pe.PREFIX+'stage='+phase+' result=passed')
    lines.extend([pe.PREFIX+'overall=passed','INSTRUMENTATION_CODE: -1']);return lines

class PairedEditorContracts(unittest.TestCase):
    def test_parser_complete_and_limited(self):
        ok=pe.summarize('\n'.join(run_log()),0);self.assertTrue(ok["passed"]);self.assertEqual((ok["decodedFrames"],ok["decodedStereoPairs"]),(40,64000))
        for k in ("hardwareQualified","ordinaryEditorQualified","physicalDeviceQualified","realSystemPickerQualified","uhd240Qualified"):self.assertIs(ok[k],False)
    def test_every_omission_duplicate_reorder_fails(self):
        seq=run_log()
        for i in range(len(seq)):
            for rows in (seq[:i]+seq[i+1:],seq[:i]+[seq[i]]+seq[i:]):
                with self.subTest(i=i,rows=len(rows)):self.assertFalse(pe.summarize('\n'.join(rows),0)["passed"])
        for i in range(len(seq)-1):
            s=seq.copy();s[i],s[i+1]=s[i+1],s[i]
            with self.subTest(reorder=i):self.assertFalse(pe.summarize('\n'.join(s),0)["passed"])
    def test_hardware_other_runner_errors_counts_rejected(self):
        s='\n'.join(run_log())
        for bad in (s.replace("40 stereoPairs=64000","39 stereoPairs=64000"),s.replace("40 stereoPairs=64000","40 stereoPairs=63999"),
                    s.replace("SOFTWARE_ONLY","HARDWARE_ONLY"),s.replace("synthetic-result","real-system"),s+'\nINSTRUMENTATION_FAILED: process crashed',
                    s+'\nCUT_PAIR_V1 overall=passed',s.replace('stage=actual-render result=passed','stage=actual-render result=failed'),s.replace("CODE: -1","CODE: 0")):
            self.assertFalse(pe.summarize(bad,0)["passed"])
        self.assertFalse(pe.summarize(s,1)["passed"])
    def test_ordered_host_trace(self):
        rows=[s+'\t'+r for s in pe.HOST for r in ('started','passed')];self.assertTrue(pe.trace_complete('\n'.join(rows)))
        for i in range(len(rows)):
            self.assertFalse(pe.trace_complete('\n'.join(rows[:i]+rows[i+1:])))
        self.assertFalse(pe.trace_complete('\n'.join(rows[::-1])));self.assertFalse(pe.trace_complete('\n'.join(rows+['cleanup\tpassed'])))
    def test_generated_manifest_only(self):
        with tempfile.TemporaryDirectory() as tmp:
            for kind,src in [('app',D/'src/main/AndroidManifest.xml'),('instrumentation',D/'tests/device/AndroidManifest.xml')]:
                dest=pathlib.Path(tmp)/(kind+'.xml');base=src.read_bytes();subprocess.run(['python3','-B',str(D/'tests/qaapp/paired_editor_manifest.py'),kind,str(src),str(dest)],check=True)
                self.assertEqual(base,src.read_bytes());self.assertNotIn(b'PairEditor',base)
                root=ET.parse(dest).getroot();app=root.find('application');self.assertEqual(root.findall('uses-permission'),[])
                if kind=='app':
                    alias=app.find('activity-alias');self.assertEqual(alias.get(A+'targetActivity'),'.PairEditorActivity')
                    self.assertEqual([a.get(A+'name') for a in alias.iter('action')],['android.intent.action.MAIN']);self.assertIsNone(alias.find('.//data'))
                    self.assertEqual([a.get(A+'name') for a in alias.iter('category')],['android.intent.category.LAUNCHER'])
                    self.assertEqual([a.get(A+'exported') for a in app.findall('activity') if a.get(A+'name')=='.PairEditorActivity'],['false'])
                    provider=app.find('provider');self.assertEqual([provider.get(A+k) for k in ('exported','grantUriPermissions','authorities')],['false','false','org.geminert6.cut.qa.paired'])
                else:self.assertEqual({v.get(A+'name') for v in root.findall('instrumentation')},NATIVE_RUNNERS|{PAIRED_EDITOR_RUNNER})
    def test_gate_source_no_real_picker_claim_and_no_automatic_publication(self):
        names=(D/'tests/device/PairedEditorQualification.java').read_text()
        self.assertTrue(all('"'+phase+'"' in names for phase in pe.STAGES));self.assertIn('synthetic-result',names)
        self.assertIn('reopenedSoftwareDecoderForQa',names);self.assertIn('provePairedSoftwareVideoMember',names)
        self.assertIn('NativeMedia.sameAudio(ref,decoded,stop)',names)
        requested=os.environ.get("CUT_QA_WORKFLOW_SOURCE_ROOT")
        workflow_root=pathlib.Path(requested).resolve() if requested else ROOT.parent
        normal=(workflow_root/'.github/workflows/android-native-qualification.yml').read_bytes()
        self.assertIn(b'default: r0',normal);self.assertIn(b'workflow_dispatch:',normal);self.assertNotIn(b'  push:',normal);self.assertNotIn(b'  pull_request:',normal);self.assertEqual(normal,(ROOT/'qa/android/ci/android-emulator-workflow.reviewed.yml').read_bytes())
        for mark in (b"- r0",b"- high-profile",b"- software-only",b"- software-ui",b"- software-pair",b"- software-pair-ui",
            b"cut-android-native-paired-editor-qualification",b"CUT-Android-software-pair-ui-summary",b"runs-on: ubuntu-24.04",
            b"github.actor == github.repository_owner",b"github.event.repository.private == false",b"persist-credentials: false"):
            self.assertIn(mark,normal)
        script=(ROOT/'qa/android/ci/run-reviewed.sh').read_text()
        self.assertEqual(tuple(re.findall(r"\brecord ([a-z-]+) passed(?:\s|$)",script)),CI_PHASES)
        self.assertIn('export CUT_ANDROID_PAIRED_UI_QA=0',script)
        self.assertIn('software-pair-ui) AGGREGATE=aggregate_paired_editor.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_PAIRED_UI_QA=1',script)
        self.assertIn('CUT_QA_WORKFLOW_SOURCE_ROOT="$WORKFLOW_REVIEW" python3 "$CUT/qa/android/test_paired_editor.py"',script)
        self.assertIn('discardChoice(AlertDialog.BUTTON_NEGATIVE,"Keep")',names)
        self.assertIn('discardChoice(AlertDialog.BUTTON_POSITIVE,"Discard render")',names)
        self.assertIn('!staleFile.exists()&&PairEditorFiles.read(area)==null&&enabled("render")',names)
        self.assertIn('preview playback=observed stop=confirmed',names)
        self.assertIn('stale keep=confirmed discard=confirmed',names)
    def test_interrupted_receipt_and_late_cancel_exercised_in_native_gate(self):
        # Host contract only: insists these cases remain in the *actual*
        # instrumented Activity qualification rather than an unused mock test.
        proof=(D/'tests/device/PairedEditorQualification.java').read_text()
        receipt=(D/'tests/qaapp/PairEditorFiles.java').read_text()
        self.assertIn('uncommitted.createNewFile()',proof)
        self.assertIn('need(PairEditorFiles.read(area)==null);launch()',proof)
        self.assertIn('STOP_AT_COMMITTED_BOUNDARY_FOR_QA.compareAndSet(false,true)',proof)
        self.assertIn('STOP_AT_COMMITTED_BOUNDARY_FOR_QA.get()',proof)
        self.assertIn('enabled("save")&&enabled("discard")&&!enabled("render")',proof)
        self.assertIn('NativeMedia.check(stop);a.finishWrite(out)',receipt)
        self.assertLess(receipt.index('a.finishWrite(out)'),receipt.index('STOP_AT_COMMITTED_BOUNDARY_FOR_QA.getAndSet(false)'))
        self.assertIn('verify(root,p,reopened,new AtomicBoolean(false))',receipt)
    def test_strict_aggregate_identity_and_final_cleanup(self):
        a="a"*64;b="b"*64;lock,lockhash=read_lock()
        with tempfile.TemporaryDirectory() as temp:
            w=pathlib.Path(temp);(w/"qualification").mkdir()
            def save(n,d):(w/n).write_text(json.dumps(d))
            sign={"appSha256":a,"testSha256":b,"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"minSdk":28,"targetSdk":36,
                  "appAbis":["arm64-v8a","x86_64"],"nativeLoadAlignmentAtLeast16384":True,"zipAlignmentVerified":True,"noDeclaredAppOrTestPermissions":True,
                  "instrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification","pairedUiInstrumentationRunner":PAIR_UI_RUNNER,
                  "pairedUiQaBuild":True,"pairedUiLauncherVerified":True,"pairedUiFixtureProviderPrivate":True,"softwareUiQaBuild":False,"softwareUiFixtureProviderPrivate":False}
            pair={"actualReferenceVerified":True,"testSha256":b}
            identity={"androidApi":34,"appSha256":a,"testSha256":b,"mode":"software-pair-ui","postApkShaVerified":True}
            q=pe.summarize("\n".join(run_log()),0)
            save("paired-fixture.json",pair);save("signing.json",sign);save("qualification/qualification.json",q);save("qualification/identity.json",identity)
            rows=[{"path":"Geminert6-CUT/go.mod","size":10,"mode":0o644,"sha256":"c"*64},{"path":"Geminert6-Suite-Format/go.mod","size":20,"mode":0o644,"sha256":"d"*64}]
            src={"files":rows,"fileCount":2,"manifestSha256":hashlib.sha256(json.dumps(rows,sort_keys=True,separators=(",",":")).encode()).hexdigest()}
            save("source-before.json",src);save("source-after.json",src);save("source-identity.json",{"commit":"a"*40,"tree":"b"*40,"archiveSha256":a})
            tools={"lockSha256":lockhash,"go":lock["goVersion"],"jdk":lock["jdkVersion"],"xMobile":lock["xMobile"],
                "androidPlatform":lock["androidPlatform"],"androidBuildTools":lock["androidBuildTools"],"androidPlatformTools":lock["androidPlatformTools"],
                "androidNDK":lock["androidNDK"],"emulatorPin":lock["emulator"],"systemImagePin":lock["systemImage"],"fixtureFFmpeg":"synthetic-parser-test"}
            save("tools.json",tools)
            fixtures={}
            for n,samples,channels,rate in (("silent.mp4",0,0,0),("tone.mp4",153600,2,48000)):
                fixtures[n]={"sha256":a,"videoFrames":96,"fps":30,"width":1280,"height":720,"progressive":True,"color":"bt709-limited-8bit",
                             "audioSamples":samples,"audioChannels":channels,"sampleRate":rate,"actualDecodedProfileVerified":True}
            save("fixtures.json",{"fixtures":fixtures,"passed":True})
            boot={"emulator":lock["emulator"],"guestApi":34,"guestAbi":"x86_64","kernelQemu":True,"kvmUsable":True,"onlyOwnedGuest":True}
            save("boot.json",boot)
            phases=[p+"\tpassed\n" for p in CI_PHASES];(w/"results.tsv").write_text("".join(phases))
            trace=[step+"\tstarted\n"+step+"\tpassed\n" for step in pe.HOST];(w/"qualification/steps.tsv").write_text("".join(trace))
            def run():return aggregate_editor(w,0,LOCK)
            good=run();self.assertTrue(good["passed"]);self.assertTrue(good["qualification"]["pairedEditorSoftwareQualified"])
            def rejected():
                r=run();self.assertFalse(r["passed"]);self.assertFalse(r["qualification"]["pairedEditorSoftwareQualified"]);self.assertFalse(r["qualification"]["syntheticPairedContentResolverQualified"]);self.assertNotIn("PRIVATE",json.dumps(r))
            for file,correct,alterations in (
                ("signing.json",sign,({"pairedUiFixtureProviderPrivate":False},{"pairedUiQaBuild":False},{"pairedAvQaBuild":True},{"appSha256":"x"*64},{"noDeclaredAppOrTestPermissions":1})),
                ("paired-fixture.json",pair,({"actualReferenceVerified":1},{"testSha256":a},{"raw":"PRIVATE"})),
                ("qualification/identity.json",identity,({"mode":"software-pair"},{"androidApi":35},{"testSha256":a},{"postApkShaVerified":False})),
                ("qualification/qualification.json",q,({"postCommitCancelRetained":False},{"interruptedFirstReceiptIgnored":False},{"decodedStereoPairs":63999},{"decodedFrames":40.0},{"instrumentExit":1},{"instrumentExit":False},{"hardwareQualified":True},{"markersComplete":False},{"resultCode":"0"},{"extra":"PRIVATE"},{"stages":dict(q["stages"],reopen="failed")})),
                ("boot.json",boot,({"kvmUsable":False},{"guestAbi":"arm64"})),("source-after.json",src,({"fileCount":1},)),("tools.json",tools,({"lockSha256":b},))):
                for alteration in alterations:
                    save(file,dict(correct,**alteration));rejected()
                save(file,correct)
            for rows in (trace[:-1],trace[::-1],trace+trace[-1:],[]):
                (w/"qualification/steps.tsv").write_text("".join(rows));rejected()
            (w/"qualification/steps.tsv").write_text("".join(trace))
            early_kvm=[phases[0],phases[5],*phases[1:5],*phases[6:]]
            for rows in (phases[:-1],phases[::-1],phases+phases[-1:],early_kvm,[]):
                (w/"results.tsv").write_text("".join(rows));rejected()
            (w/"results.tsv").write_text("".join(phases))
            self.assertFalse(aggregate_editor(w,1,LOCK)["passed"])
            dest=w/"cut-android-summary";dest.mkdir();report=dest/"summary.json";report.write_text(json.dumps(good))
            finish_summary(report,"failed");clean=json.loads(report.read_text())
            self.assertEqual(clean["cleanup"],"failed");self.assertFalse(clean["passed"]);self.assertFalse(clean["qualification"]["pairedEditorSoftwareQualified"]);self.assertFalse(clean["qualification"]["syntheticPairedContentResolverQualified"])
    def test_kvm_preflight_refuses_before_creating_reports(self):
        if pathlib.Path('/dev/kvm').exists():self.skipTest("For the no-KVM branch only")
        with tempfile.TemporaryDirectory() as temp:
            out=pathlib.Path(temp)/'not-created';env=dict(os.environ,CUT_QA_ADB='/unavailable',CUT_QA_SERIAL='emulator-5554',CUT_QA_APP='none',CUT_QA_TEST='none',ANDROID_BUILD_TOOLS='none',CUT_QA_REPORT=str(out))
            r=subprocess.run(['bash',str(ROOT/'qa/android/run-paired-editor-local.sh')],env=env,capture_output=True,text=True)
            self.assertEqual(r.returncode,2);self.assertIn('guest UI NOT RUN',r.stderr);self.assertFalse(out.exists())
if __name__=='__main__':unittest.main()
