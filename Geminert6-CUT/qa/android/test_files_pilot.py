"""Pure contracts for separate actual system Files gate; no guest or real Files."""
from pathlib import Path
import hashlib,json,os,subprocess,sys,tempfile,unittest,xml.etree.ElementTree as ET
from unittest.mock import patch
CUT=Path(__file__).resolve().parents[2];ROOT=CUT.parent
TESTS=CUT/"platform/android/pilot/tests";CI=CUT/"qa/android/ci"
sys.path[:0]=[str(CI),str(TESTS)]
from files_guest_summary import parse,STAGES,PREFIX,STEPS,REASONS,STATUSES,WINDOWS,sanitize_diagnostic
from aggregate_files_pilot import HOST,OUTPUTS,DOCS,signing,refs,output_proof,qualified_guest,safe_trace,RUNNER,CI_PHASES,aggregate
from cleanup_owned import finish_summary
from seed_owned_documents import STAGES as SEED_STAGES, seed, Trace, SeedFailure, PRIMARY, DOWNLOAD, DIR, DOCS as SEED_DOCS
from registration_summary import parse as parse_registration,qualified as registration_qualified,sanitized as registration_sanitized,FULL,SHORT,PACKAGE,CLASS,TARGET
from verify_files_pair import test_manifest
from files_fixtures import matches
class FakeOwnedGuest:
    """In-memory file model, no emulator, no invocation of ADB."""
    def __init__(self,*,delay=0,existing_parent=False,existing_child=False,symlink_parent=False,fail_push=False,corrupt=False,extra=False):
        self.calls=[];self.wait=delay;self.dirs={PRIMARY};self.links=set();self.files={}
        if existing_parent:self.dirs.add(DOWNLOAD)
        if existing_child:self.dirs.update({DOWNLOAD,DIR})
        if symlink_parent:self.links.add(DOWNLOAD)
        self.fail_push=fail_push;self.corrupt=corrupt;self.extra=extra
    def test(self,*args):
        self.calls.append(("test",)+args);neg=args[0]=="!"
        flag,path=args[1:] if neg else args
        if path==PRIMARY and flag=="-d" and self.wait:
            self.wait-=1;return False
        got={"-d":path in self.dirs,"-w":path in self.dirs,"-L":path in self.links,"-e":path in self.dirs or path in self.files or path in self.links,"-f":path in self.files}[flag]
        return not got if neg else got
    def run(self,*args,timeout=15):
        self.calls.append(args)
        if args[:2]==("shell","mkdir"):
            path=args[2]
            if path not in (DOWNLOAD,DIR) or path in self.dirs or path in self.links:raise SeedFailure()
            self.dirs.add(path);return ""
        if args[0]=="push":
            path,dest=args[1:]
            if not dest.startswith(DIR+"/") or DIR not in self.dirs or dest in self.files or self.fail_push:raise SeedFailure()
            raw=Path(path).read_bytes()
            self.files[dest]=(raw[:-1]+bytes([raw[-1]^1])) if self.corrupt else raw
            return ""
        if args[:3]==("shell","ls","-1A"):
            names=[f.rsplit("/",1)[-1] for f in self.files if f.startswith(DIR+"/")]
            if self.extra and names:names.append(".unexpected")
            return "\n".join(names)+("\n" if names else "")
        if args[:4]==("shell","stat","-c","%s"):return str(len(self.files[args[-1]]))+"\n"
        if args[:2]==("shell","sha256sum"):return hashlib.sha256(self.files[args[-1]]).hexdigest()+"  "+args[-1]+"\n"
        raise AssertionError("Unexpected ADB command in model: "+repr(args))

class FilesPilotTest(unittest.TestCase):
    def test_owned_seed_mount_parent_and_identity(self):
        with tempfile.TemporaryDirectory() as tmp:
            d=Path(tmp);files=d/"files";files.mkdir();report=d/"report.json";ids={}
            for _,name,_ in SEED_DOCS:
                p=files/name;p.write_bytes(("owned-synthetic-"+name).encode());ids[name]=hashlib.sha256(p.read_bytes()).hexdigest()
            report.write_text(json.dumps({"passed":True,"documents":ids}))
            for name,guest,fail in [
                ("new",FakeOwnedGuest(delay=2),None),
                ("parent",FakeOwnedGuest(existing_parent=True),None),
                ("unmounted",FakeOwnedGuest(delay=10),"primary-storage"),
                ("parent-link",FakeOwnedGuest(symlink_parent=True),"download-parent"),
                ("child-exists",FakeOwnedGuest(existing_child=True),"exclusive-directory"),
                ("push-failure",FakeOwnedGuest(fail_push=True),"source"),
                ("bad-digest",FakeOwnedGuest(corrupt=True),"source"),
                ("extra-hidden",FakeOwnedGuest(extra=True),"membership")]:
                p=d/(name+".tsv");steps=Trace(p)
                if fail:
                    with self.assertRaises(SeedFailure):seed(guest,files,report,steps,sleeper=lambda _:None,attempts=4)
                    self.assertEqual(safe_trace(p,SEED_STAGES)[fail],"failed")
                else:
                    seed(guest,files,report,steps,sleeper=lambda _:None,attempts=4)
                    self.assertTrue(all(x=="passed" for x in safe_trace(p,SEED_STAGES).values()))
                    self.assertEqual(len(guest.files),4)
                    self.assertEqual(("shell","mkdir",DOWNLOAD) in guest.calls,name=="new")
                self.assertFalse(any("rm" in call or "chmod" in call or "grant" in call for call in guest.calls))
            p=files/SEED_DOCS[0][1];p.write_bytes(b"wrong")
            guest=FakeOwnedGuest();trace=d/"bad-fixture.tsv"
            with self.assertRaises(SeedFailure):seed(guest,files,report,Trace(trace),sleeper=lambda _:None)
            self.assertEqual(guest.calls,[]);self.assertEqual(safe_trace(trace,SEED_STAGES)["local-fixtures"],"failed")
    def test_seed_cli_refuses_nonhosted_before_adb(self):
        with tempfile.TemporaryDirectory() as tmp:
            d=Path(tmp);trace=d/"seed-steps.tsv"
            p=subprocess.run([sys.executable,"-B",str(TESTS/"seed_owned_documents.py"),"--adb",str(d/"forbidden"),"--fixtures",str(d/"f"),"--fixture-report",str(d/"x"),"--trace",str(trace)],env={"PATH":os.environ["PATH"]},capture_output=True,timeout=5)
            self.assertNotEqual(p.returncode,0);self.assertFalse(trace.exists())

    def test_exact_instrumentation_registration_spellings(self):
        for row,form in ((FULL,"full"),(SHORT,"relative")):
            for ending in ("","\n","\r\n"):
                evidence=parse_registration((row+ending).encode(),0)
                self.assertTrue(registration_qualified(evidence));self.assertEqual(evidence["representation"],form)
        for bad,category in [
                (b"","missing"),(b"\r\n","missing"),(b"x"*4097,"over-limit"),(b"\xff","malformed"),
                ((FULL+"\n"+FULL+"\n").encode(),"multiple-or-extra"),
                ((SHORT+"\n\n").encode(),"multiple-or-extra"),((SHORT+"\rX").encode(),"multiple-or-extra"),
                ((" "+SHORT).encode(),"malformed"),((SHORT+" ").encode(),"malformed"),
                (SHORT.replace("instrumentation:","instrumentation:/some/private.apk=").encode(),"malformed"),
                (SHORT.replace(PACKAGE+"/",PACKAGE+".other/").encode(),"wrong-package"),
                (SHORT.replace("/.FilesQualification","/FilesQualification").encode(),"wrong-class"),
                (SHORT.replace("/.FilesQualification","/.FilesQualificationOther").encode(),"wrong-class"),
                (SHORT.replace("/.FilesQualification","/..FilesQualification").encode(),"wrong-class"),
                (FULL.replace(CLASS,CLASS+".Nested").encode(),"wrong-class"),
                (SHORT.replace("target="+TARGET,"target="+TARGET+".other").encode(),"wrong-target")]:
            evidence=parse_registration(bad,0)
            self.assertFalse(registration_qualified(evidence));self.assertEqual(evidence["failureCategory"],category)
        self.assertEqual(parse_registration(SHORT.encode(),1)["failureCategory"],"command-failed")
        self.assertEqual(parse_registration(SHORT.encode(),False)["failureCategory"],"command-failed")
        self.assertEqual(registration_sanitized({"passed":False,"representation":"/private/uri","failureCategory":"secret payload"}),{"passed":False,"representation":None,"failureCategory":"unavailable"})
    def test_actual_ui_marker_order(self):
        rows=[PREFIX+"picker=actual-system-documentsui"]+[PREFIX+"stage="+s+" result=passed" for s in STAGES]+[PREFIX+"overall=passed","INSTRUMENTATION_CODE: -1"]
        text="\n".join(rows);self.assertTrue(qualified_guest(parse(text,0)))
        for bad in [rows[1:],rows[:-1],rows[:2]+rows[1:],rows[::-1],rows[:-2]+["INSTRUMENTATION_CODE: -1"],rows+["INSTRUMENTATION_FAILED: x"],[r.replace("actual-system-documentsui","synthetic-result") for r in rows]]:
            self.assertFalse(parse("\n".join(bad),0)["passed"])
        self.assertFalse(parse(text,1)["passed"])
        bad=rows[:3]+[PREFIX+"stage="+STAGES[2]+" result=failed",PREFIX+"overall=failed","INSTRUMENTATION_CODE: 0"]
        parsed=parse("\n".join(bad),0);self.assertFalse(parsed["passed"]);self.assertEqual(parsed["firstFailedStage"],STAGES[2])
        self.assertIsNone(parsed["failureDiagnostic"])
        detail=PREFIX+"failure stage="+STAGES[2]+" step=source-import-status reason=timeout status=provider-unverified window=target"
        good_failure=bad[:-2]+[detail]+bad[-2:]
        evidence=parse("\n".join(good_failure),0)
        self.assertFalse(evidence["passed"]);self.assertEqual(evidence["failureDiagnostic"],{"stage":STAGES[2],"step":"source-import-status","reason":"timeout","status":"provider-unverified","window":"target"})
        for alternate in (detail.replace(STAGES[2],STAGES[3]),detail.replace("timeout","secret-payload"),detail+" raw=uri",detail.replace("window=target","window=other.app")):
            result=parse("\n".join(bad[:-2]+[alternate]+bad[-2:]),0);self.assertFalse(result["passed"]);self.assertIsNone(result["failureDiagnostic"])
        self.assertIsNone(parse("\n".join(bad[:-2]+[detail,detail]+bad[-2:]),0)["failureDiagnostic"])
        # Distinguish actual cancel navigation from actual Save click return;
        # seeing a replace action is a failure diagnostic, not an acceptance.
        prefix=rows[:1+STAGES.index("1d-half-save")]
        for step,reason in (("picker-cancel-return","cancel-exhausted"),("save-create-return","save-replace-action-visible"),("save-create-return","save-form-visible")):
            log=prefix+[PREFIX+"stage=1d-half-save result=failed",PREFIX+"failure stage=1d-half-save step="+step+" reason="+reason+" status=recovered-output window=documentsui",PREFIX+"overall=failed","INSTRUMENTATION_CODE: 0"]
            result=parse("\n".join(log),0);self.assertFalse(result["passed"]);self.assertEqual(result["failureDiagnostic"]["step"],step);self.assertEqual(result["failureDiagnostic"]["reason"],reason)

    def test_root_failure_categories_are_not_success(self):
        prefix=[PREFIX+"picker=actual-system-documentsui"]+[PREFIX+"stage="+s+" result=passed" for s in STAGES[:STAGES.index("1d-full-save")]]
        for reason in ("root-list-not-observed","root-row-not-observed","ambiguous-root-list","ambiguous-root-row","root-row-not-actionable","root-stale-window","root-click-refused","root-window-changed"):
            rows=prefix+[PREFIX+"stage=1d-full-save result=failed",PREFIX+"failure stage=1d-full-save step=picker-root reason="+reason+" status=output-saved window=documentsui",PREFIX+"overall=failed","INSTRUMENTATION_CODE: 0"]
            result=parse("\n".join(rows),0)
            self.assertFalse(result["passed"]);self.assertEqual(result["failureDiagnostic"]["reason"],reason)
    def test_diagnostic_vocab_matches_fixed_guest_source(self):
        import re
        src=(TESTS/"FilesQualification.java").read_text()
        steps=set(re.findall(r'\bstep="([a-z0-9-]+)"',src))
        self.assertEqual(steps,set(STEPS))
        reasons=set(re.findall(r'new ProbeFailure\("([a-z0-9-]+)"\)',src))|set(re.findall(r'reason\[0\]="([a-z0-9-]+)"',src))|set(re.findall(r'documentWaitReason="([a-z0-9-]+)"',src))|{"button-unavailable","unexpected-exception","ambiguous-directory-list","directory-list-not-observed","save-replace-action-visible","save-form-visible"}
        self.assertEqual(reasons,set(REASONS))
        body=src[src.index("private static String statusCategory"):src.index("private String safeStatus")]
        self.assertEqual(set(re.findall(r'return "([a-z0-9-]+)"',body)),set(STATUSES))
        self.assertEqual(set(WINDOWS),{"unavailable","none","documentsui","target","other"})
        self.assertIsNone(sanitize_diagnostic({"stage":STAGES[2],"step":"picker-file","reason":"timeout","status":"secret","window":"documentsui"},STAGES[2]))
    def test_manifest_and_no_result_injection(self):
        m=ET.parse(TESTS/"AndroidManifest.xml").getroot();a="{http://schemas.android.com/apk/res/android}"
        self.assertEqual(m.attrib["package"],"org.geminert6.cut.colorpilot.qualification")
        self.assertEqual([x.tag for x in m],["uses-sdk","application","instrumentation"])
        self.assertEqual(list(m.find("application")),[])
        self.assertEqual(m.find("instrumentation").attrib[a+"targetPackage"],"org.geminert6.cut.colorpilot")
        src=(TESTS/"FilesQualification.java").read_text()
        for forbidden in ("addMonitor(","new ActivityResult","setResult(","onActivityResult(","openFileDescriptor(","takePersistableUriPermission","executeShellCommand(","content://","android.permission."):
            self.assertNotIn(forbidden,src)
        self.assertIn("getUiAutomation()",src);self.assertIn('DOCS="com.android.documentsui"',src)
        self.assertIn('step="picker-root";downloadsRoot()',src);self.assertIn("ACTION_SET_TEXT",src)
        self.assertNotIn('tap(DOCS,"Downloads")',src)
        self.assertIn('ROOTS_LIST=DOCS+":id/roots_list"',src)
        root=src[src.index("private RootNavigation.Observation rootAttempt(int expectedWindow)"):src.index("private void folder()")]
        self.assertIn("findAccessibilityNodeInfosByViewId(ROOTS_LIST)",root)
        self.assertIn('collect(row,DOCS,new String[]{"Downloads"},false,labels,0)',root)
        self.assertIn("new DocumentRowSelection.Match<>(list,row,actionable(row),null)",root)
        self.assertIn("DocumentRowSelection.select(lists,rows,FilesQualification::sameNode)",root)
        self.assertIn("live.getWindowId()!=root.getWindowId()",root)
        self.assertIn("root.getWindowId()!=expectedWindow",root)
        self.assertIn("rootAttempt(expectedWindow)",root)
        self.assertIn("if(!sameNode(root,live))return RootNavigation.Observation.STALE",root)
        self.assertIn("selected.target.performAction(AccessibilityNodeInfo.ACTION_CLICK)",root)
        self.assertNotIn("getParent()",root);self.assertNotIn("tap(",root)
        self.assertIn("RootNavigation.select(new RootNavigation.Driver()",root)
        self.assertIn("MAX_OBSERVATIONS=60,MAX_REFUSED_CLICKS=3",(TESTS/"RootNavigation.java").read_text())
        self.assertIn("registerActivityLifecycleCallbacks",src)
        # Exact actual folder/file actions must be restricted to the platform
        # directory list and strict actionable row identity. No coordinate,
        # arbitrary first match, or picker-result injection fallback.
        self.assertIn('DIRECTORY_LIST=DOCS+":id/dir_list"',src)
        self.assertIn("findAccessibilityNodeInfosByViewId(DIRECTORY_LIST)",src)
        self.assertIn("a.getWindowId()==b.getWindowId()&&a.equals(b)",src)
        self.assertIn("DocumentRowSelection.select(lists,rows,FilesQualification::sameNode)",src)
        self.assertIn("documentTap(FOLDER)",src);self.assertIn("documentTap(member)",src)
        self.assertNotIn("tap(DOCS,FOLDER)",src);self.assertNotIn("tap(DOCS,member)",src)
        self.assertIn("FLAG_REPORT_VIEW_IDS",src);self.assertNotIn("dispatchGesture(",src)
        self.assertIn('throw new ProbeFailure("ambiguous-document-row")',src)
        self.assertIn("PickerCancellation.cancel(new PickerCancellation.Driver()",src)
        self.assertIn("pkg(DOCS)&&ui.performGlobalAction(AccessibilityService.GLOBAL_ACTION_BACK)",src)
        self.assertIn('if(member==null){backToLab();step="picker-cancel-status";status("Picker cancelled",15000);return;}',src)
        self.assertIn('step="save-cancel-controls";need(enabled("save"))',src)
        self.assertIn('step="picker-selection-return";await(()->pkg(TARGET),20000)',src)
        self.assertIn('step="save-click";tap(DOCS,"Save","SAVE");step="save-create-return"',src)
        self.assertIn('step="save-verified-status";status("Saved and verified new graded MP4",120000)',src)
        self.assertNotIn('tap(DOCS,"Replace"',src);self.assertNotIn('tap(DOCS,"Overwrite"',src)
        self.assertIn('public boolean backOnlyInDocumentsUi()',src)
        self.assertIn('MAX_BACK_ACTIONS=6',(TESTS/"PickerCancellation.java").read_text())
        self.assertIn('status("does not match the explicitly chosen LUT type",30000)',src)
        self.assertIn('step="refusal-controls";need(!enabled("apply")&&!enabled("render"))',src)
    def test_review_private_descriptor_lifecycle_and_full_gate(self):
        activity=(CUT/"platform/android/tests/lookui/LookEditorActivity.java").read_text()
        player=(CUT/"platform/android/tests/lookui/PairedReviewPlayer.java").read_text()
        store=(CUT/"platform/android/tests/lookui/LookEditorStore.java").read_text()
        src=(TESTS/"FilesQualification.java").read_text()
        self.assertIn("if(PILOT){",activity)
        self.assertIn('review.start(verified,flag->current.openReview(selected,expected,flag))',activity)
        self.assertIn("if(review!=null)review.foreground(false)",activity)
        self.assertIn("if(review!=null)review.destroy()",activity)
        self.assertIn("if(review!=null)review.clear();busy=true",activity)
        self.assertIn("review==null||!review.active()",activity)
        self.assertIn("HighProfileQaBuild.COLOR_PILOT&&p!=null",store)
        self.assertIn("expectedReceipt.equals(r.toString())",store)
        self.assertIn("OwnedFd.open(root,f,false)",store)
        self.assertIn("ParcelFileDescriptor.dup(held.fd)",store)
        self.assertIn("expected.equals(digest)&&Os.lseek(held.fd,0,OsConstants.SEEK_SET)==0",store)
        self.assertIn("HighPairNative.stillNamesFile(held,f)",store)
        self.assertIn("p.setDataSource(lease.descriptor(),0,lease.bytes)",player)
        for banned in ("setDataSource(context","setDataSource(file","setDataSource(uri","ACTION_VIEW","setVideoPath","seekTo(","setLooping(true)"):
            self.assertNotIn(banned,player)
        self.assertIn("!current(generation)||request!=ticket",player)
        self.assertIn("request.revoke()",player)
        self.assertIn("p.release()",player);self.assertIn("opened.close()",player)
        self.assertIn("surfaceDestroyed(SurfaceHolder holder){clear();}",player)
        self.assertIn("cover.setVisibility(View.VISIBLE)",player)
        self.assertIn("MEDIA_INFO_VIDEO_RENDERING_START",player)
        self.assertIn("video!=1||audio!=1",player)
        self.assertIn("Math.abs((long)duration-expectedDuration)>100",player)
        self.assertIn("now>lastPosition&&now>=100",player)
        self.assertIn("picture.getGlobalVisibleRect(visible)",player)
        self.assertIn("originalReview();pass();",src);self.assertIn("reviewPlay(true);",src)
        self.assertIn('step="review-explicit-stop";button(lab,"review-stop",false)',src)
        rows=[PREFIX+"picker=actual-system-documentsui"]+[PREFIX+"stage="+s+" result=passed" for s in STAGES]+[PREFIX+"overall=passed","INSTRUMENTATION_CODE: -1"]
        self.assertTrue(qualified_guest(parse("\n".join(rows),0)))
        for stage in ("original-review","1d-half-review"):
            missing=[r for r in rows if r!=PREFIX+"stage="+stage+" result=passed"]
            self.assertFalse(qualified_guest(parse("\n".join(missing),0)))
            reordered=rows.copy();i=1+STAGES.index(stage);reordered[i],reordered[i+1]=reordered[i+1],reordered[i]
            self.assertFalse(qualified_guest(parse("\n".join(reordered),0)))
        self.assertIn('"privateOriginalAndVerifiedPlaybackReviewQualified":ok',(CI/"aggregate_files_pilot.py").read_text())
        index=STAGES.index("original-review")
        prefix=rows[:1+index]
        for status in ("review-prepare-refused","review-progress-not-observed","review-surface-unavailable","review-identity-changed","review-decoder-unavailable"):
            failure=prefix+[PREFIX+"stage=original-review result=failed",PREFIX+"failure stage=original-review step=review-observed reason=timeout status="+status+" window=target",PREFIX+"overall=failed","INSTRUMENTATION_CODE: 0"]
            got=parse("\n".join(failure),0)
            self.assertFalse(got["passed"]);self.assertEqual(got["failureDiagnostic"]["status"],status)
    def test_actual_trace_refuses_missing_or_duplicated(self):
        with tempfile.TemporaryDirectory() as d:
            p=Path(d)/"trace";text="".join(x+"\t"+y+"\n" for x in HOST for y in ("started","passed"))
            p.write_text(text);self.assertTrue(all(v=="passed" for v in safe_trace(p).values()))
            p.write_text(text+"arbitrary secret path\n");self.assertTrue(all(v=="not-observed" for v in safe_trace(p).values()))
            p.write_text(HOST[0]+"\tstarted\n"+HOST[0]+"\tfailed\n");self.assertEqual(safe_trace(p)[HOST[0]],"failed")
    def test_independent_readback_missing_duplicate_wrong_kind(self):
        rows={}
        for i,(k,(kind,strength)) in enumerate(OUTPUTS.items()):
            rows[k]={"sha256":str(i+1)*64,"frames":40,"components":3840,"stereoPairs":64000,"channels":2,"exactClock":True,"wrongStrengthAndOrdinalRejected":True,"kind":kind,"strength":strength}
        v={"passed":True,"sourceDocumentsUnchanged":True,"outputs":rows};self.assertTrue(output_proof(v))
        for key,wrong in (("frames",39),("components",3839),("stereoPairs",63999),("channels",1),("strength",True),("kind","bogus"),("wrongStrengthAndOrdinalRejected",False)):
            copy=json.loads(json.dumps(v));copy["outputs"][next(iter(rows))][key]=wrong;self.assertFalse(output_proof(copy))
        copy=json.loads(json.dumps(v));copy["outputs"].pop(next(iter(rows)));self.assertFalse(output_proof(copy))
        copy=json.loads(json.dumps(v));copy["outputs"][list(rows)[1]]["sha256"]=rows[list(rows)[0]]["sha256"];self.assertFalse(output_proof(copy))
        self.assertFalse(output_proof({}))
    def test_color_oracle_tolerances(self):
        a=bytes([100])*3840;self.assertTrue(matches(a,a));self.assertTrue(matches(a,bytes([102])*3840))
        self.assertFalse(matches(a,bytes([103])*3840));self.assertFalse(matches(a,bytes([107])+a[1:]));self.assertFalse(matches(a,a[:-1]))
    def test_exact_aggregate_and_cleanup_retraction(self):
        sig={"appSha256":"a"*64,"testSha256":"b"*64,"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"privatePilotAppVerified":True,
             "testOnlyRunner":RUNNER,"noDeclaredAppOrTestPermissions":True,"noEmbeddedFixtureProviderOrMedia":True,"appAbis":["arm64-v8a","x86_64"],"minSdk":28,"targetSdk":36}
        self.assertTrue(signing(sig));self.assertFalse(signing({**sig,"testSha256":sig["appSha256"]}));self.assertFalse(signing({**sig,"targetSdk":True}))
        docs={n:str(i+1)*64 for i,n in enumerate(DOCS)}
        fixture={"passed":True,"documents":docs,"sourceProfile":{"actualDecodedProfileVerified":True,"audioChannels":2,"audioSamples":153600,"color":"bt709-limited-8bit","fps":30,"height":720,"progressive":True,"sampleRate":48000,"sha256":docs[DOCS[0]],"videoFrames":96,"width":1280},"referenceCount":4,"framesPerReference":40,"componentsPerReference":3840,"stereoPairs":64000}
        self.assertTrue(refs(fixture));self.assertFalse(refs({**fixture,"referenceCount":3}));self.assertFalse(refs({**fixture,"stereoPairs":True}))
        q={"passed":True,"observedStages":list(STAGES),"actualDocumentsUi":True,"firstFailedStage":None,"failureDiagnostic":None}
        out={"passed":True,"sourceDocumentsUnchanged":True,"outputs":{n:{"sha256":str(i+5)*64,"frames":40,"components":3840,"stereoPairs":64000,"channels":2,"exactClock":True,"wrongStrengthAndOrdinalRejected":True,"kind":kind,"strength":strength} for i,(n,(kind,strength)) in enumerate(OUTPUTS.items())}}
        ident={"androidApi":34,"mode":"color-pilot-files","appSha256":sig["appSha256"],"testSha256":sig["testSha256"],"installedAndPostApkDigestsVerified":True}
        with tempfile.TemporaryDirectory() as d:
            w=Path(d);(w/"qualification").mkdir();(w/"cut-android-summary").mkdir()
            for p,value in (("signing.json",sig),("files-fixture.json",fixture),("qualification/qualification.json",q),("qualification/output-proof.json",out),("qualification/identity.json",ident)):
                (w/p).write_text(json.dumps(value))
            (w/"qualification/steps.tsv").write_text("".join(s+"\t"+r+"\n" for s in HOST for r in ("started","passed")))
            (w/"results.tsv").write_text("".join(s+"\tpassed\n" for s in CI_PHASES))
            registration=w/"qualification/registration.json";registration.write_text(json.dumps(parse_registration(SHORT.encode(),0)))
            seed=w/"qualification/seed-steps.tsv";seed_good="".join(s+"\t"+r+"\n" for s in SEED_STAGES for r in ("started","passed"));seed.write_text(seed_good)
            with patch("aggregate_files_pilot.source_evidence",return_value={"sourceBytesAndModesUnchanged":True}),patch("aggregate_files_pilot.tool_evidence",return_value={"actualPinsVerified":True}),patch("aggregate_files_pilot.boot_evidence",return_value={"passed":True}):
                good=aggregate(w,0,None);self.assertTrue(good["passed"]);self.assertFalse(aggregate(w,1,None)["passed"])
                self.assertTrue(good["qualification"]["privateOriginalAndVerifiedPlaybackReviewQualified"])
                self.assertTrue(good["exactInstrumentationRegistrationVerified"]);self.assertEqual(good["registrationDiagnostics"]["representation"],"relative")
                registration.write_text(json.dumps(parse_registration(SHORT.replace("/.FilesQualification","/.Other").encode(),0)))
                rejected=aggregate(w,0,None);self.assertFalse(rejected["passed"]);self.assertEqual(rejected["registrationDiagnostics"]["failureCategory"],"wrong-class")
                registration.unlink();self.assertFalse(aggregate(w,0,None)["passed"]);registration.write_text(json.dumps(parse_registration(FULL.encode(),0)))
                seed.write_text(SEED_STAGES[0]+"\tstarted\n"+SEED_STAGES[0]+"\tfailed\n");blocked=aggregate(w,0,None);self.assertFalse(blocked["passed"]);self.assertEqual(blocked["seedDiagnostics"][SEED_STAGES[0]],"failed");seed.write_text(seed_good)
                p=w/"qualification/qualification.json";p.write_text(json.dumps({**q,"actualDocumentsUi":False}));self.assertFalse(aggregate(w,0,None)["passed"])
                detail={"stage":"wrong-kind-refused","step":"picker-root","reason":"ambiguous-widget","status":"source-imported","window":"documentsui"}
                p.write_text(json.dumps({"passed":False,"observedStages":list(STAGES[:STAGES.index("wrong-kind-refused")]),"actualDocumentsUi":False,"firstFailedStage":"wrong-kind-refused","failureDiagnostic":detail}))
                rejected=aggregate(w,0,None);self.assertFalse(rejected["passed"]);self.assertEqual(rejected["qualification"]["failureDiagnostic"],detail)
                p.write_text(json.dumps({"passed":False,"observedStages":list(STAGES[:STAGES.index("wrong-kind-refused")]),"actualDocumentsUi":False,"firstFailedStage":"wrong-kind-refused","failureDiagnostic":{**detail,"status":"private-uri"}}))
                self.assertIsNone(aggregate(w,0,None)["qualification"]["failureDiagnostic"]);p.write_text(json.dumps(q))
                p=w/"qualification/output-proof.json";p.write_text(json.dumps({**out,"sourceDocumentsUnchanged":False}));self.assertFalse(aggregate(w,0,None)["passed"])
                self.assertNotIn(DOCS[0],json.dumps(good));self.assertNotIn(next(iter(OUTPUTS)),json.dumps(good))
                report=w/"cut-android-summary/summary.json";report.write_text(json.dumps(good));finish_summary(report,"passed")
                kept=json.loads(report.read_text());self.assertTrue(kept["passed"]);self.assertTrue(kept["qualification"]["actualSystemFilesColorPilotQualified"])
                self.assertTrue(kept["qualification"]["privateOriginalAndVerifiedPlaybackReviewQualified"])
                report.write_text(json.dumps(good));finish_summary(report,"failed")
                corrected=json.loads(report.read_text());self.assertFalse(corrected["passed"]);self.assertFalse(corrected["qualification"]["passed"])
                self.assertFalse(corrected["qualification"]["actualSystemFilesColorPilotQualified"])
                self.assertFalse(corrected["qualification"]["privateOriginalAndVerifiedPlaybackReviewQualified"])
                self.assertEqual(corrected["qualification"]["independentColorAudioReadbacks"],good["qualification"]["independentColorAudioReadbacks"])
                legacy=json.loads(json.dumps(good));legacy["qualification"].pop("privateOriginalAndVerifiedPlaybackReviewQualified")
                report.write_text(json.dumps(legacy));finish_summary(report,"failed")
                self.assertNotIn("privateOriginalAndVerifiedPlaybackReviewQualified",json.loads(report.read_text())["qualification"])
    def test_workflow_explicit_mode_and_private_runner(self):
        template=(CI/"android-emulator-workflow.reviewed.yml").read_text()
        base=Path(os.environ.get("CUT_QA_WORKFLOW_SOURCE_ROOT",str(ROOT)))
        actual=base/".github/workflows/android-native-qualification.yml"
        self.assertTrue(actual.is_file());self.assertEqual(actual.read_text(),template)
        for token in ("default: r0","- color-pilot-files","CUT-Android-color-pilot-files-summary","github.actor == github.repository_owner","github.event.repository.private == false","runs-on: ubuntu-24.04","persist-credentials: false"):
            self.assertIn(token,template)
        for forbidden in ("  push:","  pull_request:","self-hosted"):self.assertNotIn(forbidden,template)
        run=(CI/"run-reviewed.sh").read_text();self.assertIn("color-pilot-files) AGGREGATE=aggregate_files_pilot.py",run);self.assertIn('export CUT_ANDROID_WITH_TESTS=0',run)
        gate=(TESTS/"run-files-gate.sh").read_text()
        for wanted in ("emulator-5584","tcp:localhost:5038","github-hosted","/storage/emulated/0/Download/CUT-Pilot-QA","pm list packages -s com.android.documentsui","installed_sha","output-proof.json"):
            self.assertIn(wanted,gate)
        for forbidden in ("adb connect","pm grant","run-as","content insert","adb uninstall","install -r","shell rm -rf","ACTION_GET_CONTENT"):
            self.assertNotIn(forbidden,gate)
        # Wrong/missing hosted scope must never create report or use adb.
        with tempfile.TemporaryDirectory() as d:
            r=Path(d)/"qualification";p=subprocess.run(["bash",str(TESTS/"run-files-gate.sh")],cwd=d,env={"PATH":os.environ["PATH"],"CUT_QA_REPORT":str(r)},capture_output=True,timeout=5)
            self.assertNotEqual(p.returncode,0);self.assertFalse(r.exists())
if __name__=="__main__":unittest.main()
