#!/usr/bin/env python3
"""Pure local Git/event scope and workflow checks; no remote, media or devices."""
from __future__ import annotations
import hashlib,json,os,pathlib,subprocess,tempfile,unittest
from reviewed_auto_scope import OWNER,REPO,BRANCH,REF,LANES,ROOT,MANIFEST,Refused,authorized_push,validate_event,path_name
CUT=pathlib.Path(__file__).resolve().parents[2]
REPO_ROOT=CUT.parent

def request(lane,nonce="1"*32):
    return f"CUT reviewed automatic CI v1\nlane={lane}\nrequest={nonce}\n".encode("ascii")

class SyntheticRepo:
    """Fresh owned temporary repository only; no remote or user ref changes."""
    def __init__(self,tmp):
        self.root=tmp/"repo";self.root.mkdir();self.event=tmp/"event.json"
        self.git("init","-q");self.write("Geminert6-CUT/source.txt",b"original reviewed source\n");self.base=self.commit()
    def git(self,*args):
        e=dict(os.environ,GIT_CONFIG_NOSYSTEM="1",GIT_CONFIG_GLOBAL=os.devnull,GIT_CONFIG_COUNT="0",GIT_OPTIONAL_LOCKS="0")
        for k in ("GIT_DIR","GIT_WORK_TREE","GIT_INDEX_FILE","GIT_OBJECT_DIRECTORY","GIT_COMMON_DIR","GIT_ALTERNATE_OBJECT_DIRECTORIES"):e.pop(k,None)
        return subprocess.check_output(["git","-C",str(self.root),"-c","user.name=Local synthetic test","-c","user.email=local-test@invalid",
            "-c","commit.gpgsign=false","-c","core.autocrlf=false","-c","core.hooksPath="+str(self.root/".git"/"empty-hooks"),*args],
            env=e,stderr=subprocess.DEVNULL,timeout=20)
    def write(self,name,data):
        p=self.root/name;p.parent.mkdir(parents=True,exist_ok=True);p.write_bytes(data)
    def commit(self,*,manifest_override=None):
        self.git("add","--all")
        paths=sorted(x.decode("utf-8") for x in self.git("ls-files","-z").split(b"\0") if x and x!=MANIFEST.encode("ascii"))
        rows="".join(hashlib.sha256((self.root/x).read_bytes()).hexdigest()+"  "+x+"\n" for x in paths)
        self.write(MANIFEST,rows.encode("utf-8") if manifest_override is None else manifest_override)
        self.git("add",MANIFEST);self.git("commit","-q","-m","local synthetic scope test")
        return self.git("rev-parse","HEAD").decode("ascii").strip()
    def reviewed(self,lane,*,source=True,body=None,nonce="1"*32,manifest_override=None):
        if source:self.write("Geminert6-CUT/source.txt",b"reviewed source changes "+nonce.encode("ascii"))
        self.write(LANES[lane][3],request(lane,nonce) if body is None else body)
        return self.commit(manifest_override=manifest_override)
    def evidence(self,lane,before,after):
        mode,runner,wrapper,_=LANES[lane]
        env={"GITHUB_ACTIONS":"true","RUNNER_ENVIRONMENT":"github-hosted",
            "GITHUB_REPOSITORY":REPO,"GITHUB_REPOSITORY_OWNER":OWNER,
            "GITHUB_ACTOR":OWNER,"GITHUB_TRIGGERING_ACTOR":OWNER,"GITHUB_EVENT_NAME":"push","GITHUB_REF":REF,
            "GITHUB_WORKFLOW_REF":REPO+"/.github/workflows/"+wrapper+"@"+REF,
            "RUNNER_OS":runner,"RUNNER_ARCH":"X64",mode:lane,"CUT_CI_PUBLIC":"true",
            "GITHUB_SHA":after,"GITHUB_WORKSPACE":str(self.root),"GITHUB_EVENT_PATH":str(self.event)}
        event={"ref":REF,"before":before,"after":after,"created":False,"deleted":False,"forced":False,
               "repository":{"full_name":REPO,"private":False,"owner":{"login":OWNER}},"sender":{"login":OWNER},"head_commit":{"id":after}}
        self.event.write_text(json.dumps(event),encoding="utf-8");return env,event

class AutoScopeTest(unittest.TestCase):
    def test_exact_two_lane_event_identity_and_negative_contexts(self):
        with tempfile.TemporaryDirectory() as t:
            r=SyntheticRepo(pathlib.Path(t))
            for lane in LANES:
                e,event=r.evidence(lane,"1"*40,"2"*40)
                self.assertEqual(validate_event(lane,e,event),("1"*40,"2"*40))
                mode,runner,wrapper,_=LANES[lane]
                for key,bad in (("GITHUB_EVENT_NAME","workflow_dispatch"),("GITHUB_EVENT_NAME","pull_request"),
                  ("GITHUB_REF","refs/heads/main"),("GITHUB_REF","refs/tags/ci/high-profile-qualification-20270101"),
                  ("GITHUB_REF",REF+"-suffix"),("GITHUB_SHA","3"*40),("GITHUB_REPOSITORY","fork/CUT"),
                  ("GITHUB_ACTOR","other"),("GITHUB_TRIGGERING_ACTOR","other"),("GITHUB_WORKFLOW_REF",REPO+"/.github/workflows/other.yml@"+REF),
                  ("GITHUB_REPOSITORY_OWNER","other"),("RUNNER_ENVIRONMENT","self-hosted"),("RUNNER_OS","macOS"),
                  ("RUNNER_ARCH","ARM64"),("GITHUB_ACTIONS","false"),(mode,"all"),(mode,"r0"),(mode,"linux-long-software"),
                  (mode,"windows-trim-installed"),(mode,"windows-experimental-build"),(mode,"high-profile")):
                    with self.subTest(lane=lane,key=key,bad=bad):
                        with self.assertRaises(Refused):validate_event(lane,{**e,key:bad},event)
                for key,bad in (("ref","refs/heads/main"),("before","0"*40),("before","2"*40),("after","3"*40),
                  ("created",True),("deleted",True),("forced",True),("forced",None),("created",0),
                  ("repository",{"full_name":REPO,"private":True,"owner":{"login":OWNER}}),
                  ("repository",{"full_name":"fork/CUT","private":False,"owner":{"login":OWNER}}),
                  ("repository",{"full_name":REPO,"private":False,"owner":{"login":"other"}}),
                  ("sender",{"login":"other"}),("head_commit",{"id":"3"*40})):
                    with self.subTest(lane=lane,event=key,bad=bad):
                        with self.assertRaises(Refused):validate_event(lane,e,{**event,key:bad})
            with self.assertRaises(Refused):validate_event("apple",e,event)
            with self.assertRaises(Refused):validate_event("color-pilot-files",{**e,"CUT_QA_MODE":"color-pilot-files"},event)
    def test_exact_changed_markers_and_complete_inventory(self):
        with tempfile.TemporaryDirectory() as t:
            r=SyntheticRepo(pathlib.Path(t));after=r.reviewed("color-pilot-files")
            env,_=r.evidence("color-pilot-files",r.base,after);self.assertTrue(authorized_push("color-pilot-files",env,full=True))
            self.assertFalse(authorized_push("color-pilot-files",{**env,"CUT_CI_PUBLIC":"false"},full=True))
            wrong,_=r.evidence("windows",r.base,after);self.assertFalse(authorized_push("windows",wrong,full=True))
            next_commit=r.reviewed("windows",nonce="2"*32)
            e,_=r.evidence("windows",after,next_commit);self.assertTrue(authorized_push("windows",e,full=True))
            old,_=r.evidence("color-pilot-files",after,next_commit);self.assertFalse(authorized_push("color-pilot-files",old,full=True))
            multi,_=r.evidence("windows",r.base,next_commit);self.assertFalse(authorized_push("windows",multi,full=True))
            r.write("Geminert6-CUT/source.txt",b"dirty")
            dirty,_=r.evidence("windows",after,next_commit);self.assertFalse(authorized_push("windows",dirty,full=True))
    def test_marker_only_malformed_deleted_and_wrong_inventory_refuse(self):
        for kind in ("marker-only","malformed","deleted","inventory","dot-inventory"):
            with self.subTest(kind=kind),tempfile.TemporaryDirectory() as t:
                r=SyntheticRepo(pathlib.Path(t));lane="windows";before=r.base
                if kind=="marker-only":after=r.reviewed(lane,source=False)
                elif kind=="malformed":after=r.reviewed(lane,body=b"unsupported request\n")
                elif kind=="deleted":
                    before=r.reviewed(lane);(r.root/LANES[lane][3]).unlink()
                    r.write("Geminert6-CUT/source.txt",b"new content");after=r.commit()
                elif kind=="dot-inventory":after=r.reviewed(lane,manifest_override=b"0"*64+b"  .\n")
                else:after=r.reviewed(lane,manifest_override=b"0"*64+b"  Geminert6-CUT/source.txt\n")
                e,_=r.evidence(lane,before,after);self.assertFalse(authorized_push(lane,e,full=True))
    def test_malformed_manifest_dot_is_bounded_refusal(self):
        for invalid in (b".",b"",b"..",b"./file",b"dir/../file",b"/file",b".git/config"):
            with self.subTest(path=invalid):
                with self.assertRaises(Refused):path_name(invalid)
    def test_event_json_duplicate_and_manifest_tamper_refuse(self):
        with tempfile.TemporaryDirectory() as t:
            r=SyntheticRepo(pathlib.Path(t));after=r.reviewed("windows");env,event=r.evidence("windows",r.base,after)
            self.assertTrue(authorized_push("windows",env,full=True))
            r.event.write_text('{"created":true,'+json.dumps(event)[1:],encoding="utf-8")
            self.assertFalse(authorized_push("windows",env,full=True))
            r.event.write_text(json.dumps(event),encoding="utf-8")
            r.write(MANIFEST,b"");self.assertFalse(authorized_push("windows",env,full=True))
    def test_wrapper_exact_branch_paths_fixed_inputs_and_manual_scope(self):
        # Small exact literal wrappers; CI runs in real checkout before
        # provisioning, without dependency on any YAML package.
        wf=REPO_ROOT/".github/workflows"
        for kind,lane,inp,callee in (("android","color-pilot-files","qualification_mode","android-native-qualification.yml"),
                                       ("windows","windows","targets","desktop-native-checks.yml")):
            mode,runner,wrapper,marker=LANES[lane]
            text=(wf/wrapper).read_text(encoding="utf-8")
            expected=f"""name: CUT reviewed automatic {kind} qualification
# An explicit reviewed marker change is required; provisioning this workflow
# or ordinary unrelated source changes do not dispatch a qualification.
on:
  push:
    branches:
      - '{BRANCH}'
    paths:
      - '{marker}'
permissions:
  contents: read
jobs:
  qualification:
    if: github.repository == '{REPO}' && github.event.repository.private == false && github.actor == github.repository_owner && github.event_name == 'push' && github.ref == '{REF}' && github.triggering_actor == github.repository_owner && github.event.created == false && github.event.deleted == false && github.event.forced == false && github.event.after == github.sha
    uses: ./.github/workflows/{callee}
    with:
      {inp}: '{lane}'
"""
            self.assertEqual(text,expected)
            s=(wf/callee).read_text(encoding="utf-8");self.assertIn("  workflow_dispatch:",s);self.assertIn("  workflow_call:",s)
            self.assertNotIn("  push:",s);self.assertNotIn("  pull_request:",s)
            for token in (f"github.workflow_ref == '{REPO}/.github/workflows/{wrapper}@{REF}'",f"inputs.{inp} == '{lane}'",
                f"startsWith(github.workflow_ref, '{REPO}/.github/workflows/{callee}@')","persist-credentials: false",
                "reviewed_auto_scope.py "+lane+" --full","test_reviewed_auto_scope.py","permissions:\n  contents: read",
                f"format('cut-{kind}-refused-", "fetch-depth: ${{ github.event_name == 'push' && 2 || 1 }}"):
                self.assertIn(token,s)
            self.assertNotIn("secrets: inherit",s)
            if kind=="android":
                self.assertIn("default: r0",s);self.assertIn("cut-android-native-color-pilot-files-qualification",s)
                self.assertEqual(s,(CUT/"qa/android/ci/android-emulator-workflow.reviewed.yml").read_text(encoding="utf-8"))
                self.assertNotIn("  push:",(wf/"android-high-profile-qualification.yml").read_text())
            else:
                self.assertIn("default: windows",s);self.assertIn("cut-desktop-host-qualification",s)
                self.assertIn("github.event_name == 'workflow_dispatch' && inputs.targets == 'all'",s)
                for mode in ("linux-long-software","windows-trim-installed","windows-experimental-build"):
                    self.assertTrue(any(row.strip().startswith("if: github.event_name == 'workflow_dispatch'") and
                         "desktop-native-checks.yml@" in row and f"inputs.targets == '{mode}'" in row for row in s.splitlines()))
        self.assertNotIn("  push:",(wf/"ios-simulator-qualification.yml").read_text(encoding="utf-8"))
if __name__=="__main__":unittest.main()
