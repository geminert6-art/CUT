"""Host contract and negative cases only. No mock can qualify an Android Activity or hardware."""
import os,pathlib,subprocess,tempfile,unittest,xml.etree.ElementTree as ET
import paired_editor_summary as pe
from ci.verify_apks import validate_paired_editor_entry,validate_qa_provider,validate_instrumentation,NATIVE_RUNNERS,PAIRED_EDITOR_RUNNER
ROOT=pathlib.Path(__file__).resolve().parents[2]
D=ROOT/'platform/android';A='{http://schemas.android.com/apk/res/android}'
def run_log():
    lines=[pe.PREFIX+'lane=SOFTWARE_ONLY',pe.PREFIX+'picker=synthetic-result']
    for phase in pe.STAGES:
        if phase=='independent-readback':lines.append(pe.PREFIX+'verified frames=40 stereoPairs=64000')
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
        normal=(ROOT.parent/'.github/workflows/android-native-qualification.yml').read_bytes()
        self.assertIn(b'default: r0',normal);self.assertIn(b'workflow_dispatch:',normal);self.assertNotIn(b'  push:',normal);self.assertEqual(normal,(ROOT/'qa/android/ci/android-emulator-workflow.reviewed.yml').read_bytes())
    def test_kvm_preflight_refuses_before_creating_reports(self):
        if pathlib.Path('/dev/kvm').exists():self.skipTest("For the no-KVM branch only")
        with tempfile.TemporaryDirectory() as temp:
            out=pathlib.Path(temp)/'not-created';env=dict(os.environ,CUT_QA_ADB='/unavailable',CUT_QA_SERIAL='emulator-5554',CUT_QA_APP='none',CUT_QA_TEST='none',ANDROID_BUILD_TOOLS='none',CUT_QA_REPORT=str(out))
            r=subprocess.run(['bash',str(ROOT/'qa/android/run-paired-editor-local.sh')],env=env,capture_output=True,text=True)
            self.assertEqual(r.returncode,2);self.assertIn('guest UI NOT RUN',r.stderr);self.assertFalse(out.exists())
if __name__=='__main__':unittest.main()
