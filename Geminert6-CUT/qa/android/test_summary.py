import hashlib,json,os,pathlib,subprocess,tempfile,unittest
from qualification_summary import REQUIRED,GATE_STEPS,summarize,NATIVE_IO_MESSAGES,EXPORT_STAGES
class SummaryTest(unittest.TestCase):
 def test_actual_style_markers(self):
  raw='\n'.join('INSTRUMENTATION_STATUS: stream=\nPASS '+x+'\nINSTRUMENTATION_STATUS_CODE: 0' for x in REQUIRED)+'\nINSTRUMENTATION_CODE: -1\n'
  self.assertTrue(summarize(raw,0)['passed'])
  self.assertFalse(summarize(raw,1)['passed'])
  self.assertFalse(summarize(raw.replace('INSTRUMENTATION_CODE: -1','INSTRUMENTATION_CODE: 0'),0)['passed'])
  self.assertFalse(summarize(raw.replace('PASS '+REQUIRED[2],'not verified'),0)['passed'])
  self.assertFalse(summarize(raw+'\nINSTRUMENTATION_RESULT: stream=\nFAIL native qualification: test error\n',0)['passed'])
  self.assertFalse(summarize(raw+'INSTRUMENTATION_CODE: -1\n',0)['passed'])
 def test_not_build_log(self):self.assertFalse(summarize('APK built\nTest runner compiled\nINSTRUMENTATION_CODE: -1\n',0)['passed'])

 def test_framework_failure_category_never_contains_raw_details(self):
  raw="INSTRUMENTATION_STATUS: Error=Unable to find instrumentation info for: SYNTHETIC_PRIVATE_DETAIL\nINSTRUMENTATION_FAILED: SYNTHETIC_PRIVATE_DETAIL\n"
  result=summarize(raw,0)
  self.assertEqual(result["failureCategory"],"framework-runner-not-found")
  self.assertIsNone(result["resultCode"]);self.assertTrue(result["explicitFailure"]);self.assertFalse(result["passed"])
  self.assertNotIn("SYNTHETIC_PRIVATE_DETAIL",json.dumps(result))
  for raw,category in (("INSTRUMENTATION_FAILED: UnsatisfiedLinkError file=/private", "runtime-native-link"),
                       ("INSTRUMENTATION_FAILED: NoClassDefFoundError private", "runtime-class-not-found"),
                       ("INSTRUMENTATION_FAILED: private arbitrary error","framework-instrumentation-failed"),
                       ("INSTALL_FAILED_NO_MATCHING_ABIS /private","install-abi")):
   self.assertEqual(summarize(raw,0)["failureCategory"],category)

 def test_bounded_permission_context_and_exact_tokens(self):
  self.assertEqual(summarize("INSTRUMENTATION_FAILED: RuntimePermission StorageAccess",0)["failureCategory"],"framework-instrumentation-failed")
  r=summarize("INSTRUMENTATION_FAILED: open /PRIVATE_SYNTHETIC_DETAIL: permission denied",0)
  self.assertEqual(r["failureContext"]["permissionOperation"],"open")
  self.assertTrue(r["failureContext"]["permissionDeniedPhrase"])
  self.assertNotIn("PRIVATE_SYNTHETIC_DETAIL",json.dumps(r))
  self.assertEqual(summarize("Permission Denial: disable hidden API checks",0)["failureCategory"],"framework-hidden-api-denied")

 def test_exact_native_media_categories_no_raw_details(self):
  for message,category in NATIVE_IO_MESSAGES.items():
   line="FAIL native qualification: java.io.IOException: "+message
   for raw in (line, "INSTRUMENTATION_STATUS: stream="+line, "INSTRUMENTATION_STATUS: stream=\n"+line):
    r=summarize(raw,0);self.assertEqual(r["failureCategory"],category);self.assertFalse(r["passed"])
  r=summarize("FAIL native qualification: java.io.IOException: /PRIVATE_SYNTHETIC_DETAIL",0)
  self.assertEqual(r["failureCategory"],"runtime-io");self.assertNotIn("PRIVATE_SYNTHETIC_DETAIL",json.dumps(r))
  r=summarize("FAIL native qualification: java.io.IOException: Audio start not sample-aligned.\nFAIL native qualification: java.io.IOException: /PRIVATE_SYNTHETIC_DETAIL",0)
  self.assertEqual(r["failureCategory"],"runtime-io")

 def test_numeric_aac_diagnostic_uses_fixed_fields_only(self):
  prefix="FAIL native qualification: java.io.IOException: Native decoded audio duration differs from the declared presentation; a codec/priming-qualified conversion is required.\n"
  row="CUT_AAC_CLOCK_V1 declaredUs=3221333 decodedSamples=153600 firstOffset=0 delayPresent=1 delay=1024 paddingPresent=1 padding=0 codedSamples=154624 presentationSamples=153600 editStart=1024"
  r=summarize(prefix+row,0)
  self.assertEqual(r["failureContext"]["aacClock"]["decodedSamples"],153600)
  self.assertFalse(r["passed"])
  for altered in (row+" private=SECRET",row+"\n"+row,row.replace("decodedSamples=153600","decodedSamples=99999999")):
   r=summarize(prefix+altered,0);self.assertIsNone(r["failureContext"]["aacClock"]);self.assertNotIn("SECRET",json.dumps(r))

 def test_export_stage_prefix_is_bounded_not_success(self):
  raw="\n".join("INSTRUMENTATION_STATUS: stream=CUT_EXPORT_STAGE_V1 "+stage for stage in EXPORT_STAGES)
  r=summarize(raw+"\nINSTRUMENTATION_CODE: -1\n",0)
  self.assertEqual(r["failureContext"]["exportStages"],list(EXPORT_STAGES));self.assertFalse(r["passed"])
  for trace in ("CUT_EXPORT_STAGE_V1 PROOF_REPROBE\nCUT_EXPORT_STAGE_V1 PLAN","CUT_EXPORT_STAGE_V1 PROOF_REPROBE\nCUT_EXPORT_STAGE_V1 PROOF_REPROBE","CUT_EXPORT_STAGE_V1 PROOF_REPROBE SECRET_PATH","CUT_EXPORT_STAGE_V1 SECRET_PATH"):
   r=summarize(trace,0);self.assertIsNone(r["failureContext"]["exportStages"]);self.assertNotIn("SECRET_PATH",json.dumps(r))

 def test_synthetic_alignment_evidence_does_not_admit_export(self):
  prefix="FAIL native qualification: java.io.IOException: AAC verification found a shifted or materially different audio window.\n"
  row="CUT_EXPORT_PCM_V1 expected=188800 decoded=189440 signedLag=1600 zeroErrorPPM=1600000 alignedErrorPPM=98000 candidateErrorPPM=100000 competitorErrorPPM=110000"
  r=summarize(prefix+row,0)
  self.assertEqual(r["failureContext"]["exportPcm"]["signedLag"],1600);self.assertFalse(r["passed"])
  for altered in (row+" path=SECRET",row+"\n"+row,row.replace("signedLag=1600","signedLag=4096")):
   r=summarize(prefix+altered,0);self.assertIsNone(r["failureContext"]["exportPcm"]);self.assertNotIn("SECRET",json.dumps(r))

 def test_export_format_exact_bounded_data(self):
  prefix="FAIL native qualification: java.io.IOException: AAC verification found a shifted or materially different audio window.\n"
  row="CUT_EXPORT_FORMAT_V1 codecClass=1 encDelay=-1 encPadding=-1 packets=185 firstPts=0 lastPts=3925333 finalDuration=3933333 finalDelay=-1 finalPadding=-1"
  r=summarize(prefix+row,0);self.assertEqual(r["failureContext"]["exportFormat"]["packets"],185);self.assertFalse(r["passed"])
  for altered in (row+" path=SECRET",row+"\n"+row,row.replace("codecClass=1","codecClass=3")):
   r=summarize(prefix+altered,0);self.assertIsNone(r["failureContext"]["exportFormat"]);self.assertNotIn("SECRET",json.dumps(r))

 def test_output_clock_proof_diagnostics_only(self):
  prefix="FAIL native qualification: java.io.IOException: Decoded audio timestamps discontinuous.\n"
  row="CUT_OUTPUT_AAC_CLOCK_V1 reason=2 coded=191488 present=188800 delay=2048 padding=640 packets=187 inputOrigin=0 ptsUs=64000 emitted=384 bufferSamples=1024 normal=0 rawEnd=-2 shiftedEnd=-2"
  r=summarize(prefix+row,0);self.assertEqual(r["failureContext"]["outputClock"]["emitted"],384);self.assertFalse(r["passed"])
  for altered in (row+" path=SECRET",row+"\n"+row,row.replace("padding=640","padding=641"),row.replace("packets=187","packets=188")):
   r=summarize(prefix+altered,0);self.assertIsNone(r["failureContext"]["outputClock"]);self.assertNotIn("SECRET",json.dumps(r))

 def test_emulator_wrapper_fake_adb_classification_and_trace(self):
  # This is a local harness regression test using only an explicitly synthetic
  # executable. It is NOT Android installation or instrumentation evidence.
  gate=pathlib.Path(__file__).resolve().with_name("run-emulator-gate.sh")
  with tempfile.TemporaryDirectory() as t:
   root=pathlib.Path(t)
   app=root/"fake-app.apk";test=root/"fake-test.apk";app.write_bytes(b"synthetic app");test.write_bytes(b"synthetic test")
   fake=root/"fake-adb";fake.write_text(r"""#!/usr/bin/env python3
import os,sys
a=sys.argv[1:]
assert a[:2]==["-s","emulator-5584"];a=a[2:]
mode=os.environ["FAKE_ADB_MODE"]
if a==["get-state"]:print("device")
elif a[:2]==["shell","getprop"]:
 print({"ro.kernel.qemu":"1","sys.boot_completed":"1","ro.build.version.sdk":"34"}[a[2]])
elif a[:3]==["shell","pm","path"]:sys.exit(1)
elif a[0]=="install":
 if mode=="install-fail":print("Failure [INSTALL_FAILED_NO_MATCHING_ABIS: PRIVATE_SYNTHETIC_DETAIL]");sys.exit(1)
 print("Performing Streamed Install\nSuccess")
elif a[:4]==["shell","pm","list","instrumentation"]:
 if mode!="registration-fail":print("instrumentation:org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification (target=org.geminert6.cut)")
elif a[:4]==["shell","am","instrument","-w"]:
 assert a[4:]==["-r","--no-test-api-access","org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification"]
 if mode=="framework-fail":print("INSTRUMENTATION_STATUS: Error=Unable to find instrumentation info for: PRIVATE_SYNTHETIC_DETAIL\nINSTRUMENTATION_FAILED: PRIVATE_SYNTHETIC_DETAIL")
 else:print(os.environ["SYNTHETIC_SUCCESS_MARKERS"])
else:raise SystemExit(19)
""")
   fake.chmod(0o700)
   env={**os.environ,"CUT_QA_MODE":"r0","CUT_QA_ADB":str(fake),"CUT_QA_SERIAL":"emulator-5584","CUT_QA_APP":str(app),"CUT_QA_TEST":str(test),
        "CUT_QA_APP_SHA256":hashlib.sha256(app.read_bytes()).hexdigest(),"CUT_QA_TEST_SHA256":hashlib.sha256(test.read_bytes()).hexdigest(),
        "SYNTHETIC_SUCCESS_MARKERS":"\n".join("PASS "+marker for marker in REQUIRED)+"\nINSTRUMENTATION_CODE: -1\n"}
   for mode,phase,category in (("install-fail","install-app","install-abi"),("registration-fail","runner-registration","framework-runner-not-found"),("framework-fail","native-result","framework-runner-not-found"),("success",None,"none")):
    report=root/mode
    r=subprocess.run(["bash",str(gate)],env={**env,"CUT_QA_REPORT":str(report),"FAKE_ADB_MODE":mode},cwd=root,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,timeout=20)
    self.assertEqual(r.returncode==0,mode=="success")
    trace=(report/"steps.tsv").read_text()
    if phase:
     self.assertTrue(trace.endswith(phase+"\tfailed\n"),trace)
     self.assertFalse((report/"identity.json").exists())
    else:
     self.assertTrue((report/"identity.json").exists());self.assertEqual(trace.splitlines()[-1],"record-identity\tpassed")
    result=report/"qualification.json"
    if not result.exists():result=report/"failure-category.json"
    self.assertEqual(json.loads(result.read_text())["failureCategory"],category)
    self.assertNotIn("PRIVATE_SYNTHETIC_DETAIL",result.read_text())
if __name__=='__main__':unittest.main()
