"""Seed only the exact original synthetic documents on the new private CI emulator.
Testable host adapter; no document-provider bypass or user storage access.
"""
import argparse,hashlib,json,os,pathlib,re,subprocess,sys,time
sys.path.insert(0,str(pathlib.Path(__file__).resolve().parents[4]/"qa/ci"))
from reviewed_auto_scope import authorized_push

PRIMARY="/storage/emulated/0"
DOWNLOAD=PRIMARY+"/Download"
DIR=DOWNLOAD+"/CUT-Pilot-QA"
DOCS=(("source","look-source.mp4",16<<20),("one-d","amber-print.cube",32<<10),("three-d","crossmix.cube",512<<10),("invalid","bad-domain.cube",32<<10))
STAGES=("local-fixtures","primary-storage","download-parent","exclusive-directory","source","one-d","three-d","invalid","membership")
SERIAL="emulator-5584"
class SeedFailure(RuntimeError):pass
def need(ok):
    if not ok:raise SeedFailure("Owned synthetic document staging refused")
class Trace:
    def __init__(self,p):
        self.p=p;self.i=0
        with p.open("x"):pass
    def write(self,phase,state):
        with self.p.open("a",encoding="ascii") as f:f.write(phase+"\t"+state+"\n")
    def step(self,phase,fn):
        need(self.i<len(STAGES) and phase==STAGES[self.i]);self.write(phase,"started")
        try:result=fn()
        except (SeedFailure,OSError,ValueError,subprocess.SubprocessError):
            self.write(phase,"failed");raise SeedFailure("Owned synthetic document staging refused") from None
        self.write(phase,"passed");self.i+=1;return result

class OwnedGuest:
    def __init__(self,adb):
        self.adb=adb
    def cmd(self,*args,timeout=15):
        p=subprocess.run([str(self.adb),"-s",SERIAL,*args],stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,stdin=subprocess.DEVNULL,timeout=timeout,check=False)
        need(len(p.stdout)<=4096)
        return p.returncode,p.stdout.decode("ascii",errors="strict").replace("\r","")
    def test(self,*args):
        rc,_=self.cmd("shell","test",*args);need(rc in (0,1));return rc==0
    def run(self,*args,timeout=15):
        rc,out=self.cmd(*args,timeout=timeout);need(rc==0);return out

def local_identity(fixtures,report):
    need(fixtures.is_dir() and not fixtures.is_symlink() and report.is_file() and not report.is_symlink() and 0<report.stat().st_size<=65536)
    data=json.loads(report.read_text());need(isinstance(data,dict));wanted=data.get("documents")
    names={n for _,n,_ in DOCS}
    need(data.get("passed") is True and isinstance(wanted,dict) and set(wanted)==names and
         {p.name for p in fixtures.iterdir()}==names)
    values={}
    for _,n,cap in DOCS:
        p=fixtures/n
        need(p.is_file() and not p.is_symlink() and 0<p.stat().st_size<=cap and isinstance(wanted[n],str) and re.fullmatch(r"[a-f0-9]{64}",wanted[n]))
        raw=p.read_bytes();sha=hashlib.sha256(raw).hexdigest()
        need(len(raw)==p.stat().st_size and sha==wanted[n]);values[n]=(len(raw),sha)
    return values

def seed(guest,fixtures,report,trace,*,sleeper=time.sleep,attempts=30):
    values=trace.step("local-fixtures",lambda:local_identity(fixtures,report))
    def primary():
        # Fresh boot completion is not proof the FUSE/shared storage mount is
        # ready. Wait a bounded time for the actual primary directory and write
        # access as the disposable emulator shell. Never mkdir the primary root.
        for i in range(attempts):
            if guest.test("-d",PRIMARY) and guest.test("-w",PRIMARY) and guest.test("!","-L",PRIMARY):return
            if i+1<attempts:sleeper(2)
        need(False)
    trace.step("primary-storage",primary)
    def parent():
        need(guest.test("!","-L",DOWNLOAD))
        if not guest.test("-e",DOWNLOAD):guest.run("shell","mkdir",DOWNLOAD)
        need(guest.test("-d",DOWNLOAD) and guest.test("-w",DOWNLOAD) and guest.test("!","-L",DOWNLOAD))
    trace.step("download-parent",parent)
    def child():
        need(guest.test("!","-e",DIR) and guest.test("!","-L",DIR))
        guest.run("shell","mkdir",DIR)
        need(guest.test("-d",DIR) and guest.test("-w",DIR) and guest.test("!","-L",DIR))
        need(guest.run("shell","ls","-1A",DIR).splitlines()==[])
    trace.step("exclusive-directory",child)
    def push_member(n):
        p=fixtures/n;dest=DIR+"/"+n
        need(guest.test("!","-e",dest) and guest.test("!","-L",dest))
        guest.run("push",str(p),dest,timeout=60)
        need(guest.test("-f",dest) and guest.test("!","-L",dest))
        size,sha=values[n]
        got=guest.run("shell","stat","-c","%s",dest).strip()
        need(re.fullmatch(r"[0-9]+",got) and int(got)==size)
        h=guest.run("shell","sha256sum",dest).splitlines()
        need(h==[sha+"  "+dest] or h==[sha+" "+dest])
        need(p.is_file() and not p.is_symlink() and p.stat().st_size==size and hashlib.sha256(p.read_bytes()).hexdigest()==sha)
    for phase,n,_ in DOCS:trace.step(phase,lambda n=n:push_member(n))
    def members():
        got=guest.run("shell","ls","-1A",DIR).splitlines()
        need(sorted(got)==sorted(n for _,n,_ in DOCS))
    trace.step("membership",members)

def main():
    p=argparse.ArgumentParser();p.add_argument("--adb",type=pathlib.Path,required=True)
    p.add_argument("--fixtures",type=pathlib.Path,required=True);p.add_argument("--fixture-report",type=pathlib.Path,required=True)
    p.add_argument("--trace",type=pathlib.Path,required=True);a=p.parse_args()
    e=os.environ;runner=pathlib.Path(e.get("RUNNER_TEMP",""));w=a.trace.parent.parent
    # This CLI can only act within this precise hosted private emulator job.
    need(e.get("GITHUB_ACTIONS")=="true" and e.get("RUNNER_ENVIRONMENT")=="github-hosted" and e.get("GITHUB_REPOSITORY","").lower()=="geminert6-art/cut"
      and e.get("CUT_CI_PUBLIC")=="true" and bool(e.get("GITHUB_ACTOR")) and e.get("GITHUB_ACTOR")==e.get("GITHUB_REPOSITORY_OWNER")
      and (e.get("GITHUB_EVENT_NAME")=="workflow_dispatch" or authorized_push("color-pilot-files",e))
      and e.get("RUNNER_OS")=="Linux" and e.get("RUNNER_ARCH")=="X64"
      and e.get("CUT_QA_MODE")=="color-pilot-files" and e.get("CUT_QA_SERIAL")==SERIAL and e.get("ADB_SERVER_SOCKET")=="tcp:localhost:5038")
    need(w.is_absolute() and runner.is_absolute() and w.parent==runner and re.fullmatch(r"cut-android-ci\.[A-Za-z0-9]{8}",w.name)
      and w.is_dir() and not w.is_symlink() and a.trace.parent==w/"qualification" and not a.trace.parent.is_symlink()
      and a.trace.name=="seed-steps.tsv" and not a.trace.exists() and not a.trace.is_symlink()
      and a.fixtures==w/"files-fixtures" and a.fixture_report==w/"files-fixture.json"
      and a.adb==w/"tools/android-sdk/platform-tools/adb" and a.adb.is_file() and not a.adb.is_symlink())
    guest=OwnedGuest(a.adb)
    need(guest.run("get-state").strip()=="device" and guest.run("shell","getprop","ro.kernel.qemu").strip()=="1" and guest.run("shell","getprop","ro.build.version.sdk").strip()=="34" and guest.run("shell","getprop","ro.product.cpu.abi").strip()=="x86_64")
    seed(guest,a.fixtures,a.fixture_report,Trace(a.trace))
if __name__=="__main__":
    try:main()
    except (SeedFailure,OSError,ValueError,subprocess.SubprocessError):raise SystemExit("Owned synthetic document staging refused; only bounded subphase evidence retained.") from None
