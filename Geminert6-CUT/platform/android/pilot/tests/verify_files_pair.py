"""Independent static scope, disposable signer and exact separate instrumentation pair."""
import argparse,json,pathlib,re,sys,zipfile
HERE=pathlib.Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent))
from verify_color_pilot import blocks,require,checked,sha,validate_badging,validate_permissions,verify

TARGET="org.geminert6.cut.colorpilot"
TEST=TARGET+".qualification"
CLASS=TEST+".FilesQualification"
RUNNER=TEST+"/"+CLASS
def test_manifest(xml):
    for k in ("uses-permission","uses-permission-sdk-23","activity","provider","receiver","service","activity-alias","queries","intent-filter"):
        require(not list(blocks(xml,k)),"unexpected test component "+k)
    app=list(blocks(xml,"application"))
    require(len(app)==1 and re.findall(r'android:allowBackup\([^)]*\)=(true|false)',app[0])==["false"] and re.findall(r'android:usesCleartextTraffic\([^)]*\)=(true|false)',app[0])==["false"],"test backup or network policy")
    instr=list(blocks(xml,"instrumentation"))
    require(len(instr)==1 and re.findall(r'android:name\([^)]*\)="([^"]+)"',instr[0])==[CLASS] and re.findall(r'android:targetPackage\([^)]*\)="([^"]+)"',instr[0])==[TARGET],"exact separate instrumentation target")
def verify_test(bt,apk):
    require(apk.is_file() and not apk.is_symlink() and 0<apk.stat().st_size<=1<<20,"bounded class-only test APK")
    checked([bt/"zipalign","-c","-P","16","4",apk])
    validate_badging(checked([bt/"aapt2","dump","badging",apk]),TEST)
    validate_permissions(checked([bt/"aapt2","dump","permissions",apk]),TEST)
    test_manifest(checked([bt/"aapt2","dump","xmltree",apk,"--file","AndroidManifest.xml"]))
    with zipfile.ZipFile(apk) as z:
        n=z.namelist()
        require(len(n)==len(set(n)) and z.testzip() is None and "classes.dex" in n and not any(x.startswith(("lib/","assets/")) for x in n) and sum(i.file_size for i in z.infolist())<=1<<20,"class-only no-fixture test")
        b=z.read("classes.dex")
        require(("L"+CLASS.replace(".","/")+";").encode() in b and b"com.android.documentsui" in b and b"CUT_FILES_PILOT_V1" in b and b"Landroid/app/Instrumentation$ActivityResult;" not in b,"actual system picker runner without synthetic result")
def signer(bt,apk):
    fps=[]
    for scheme,args in (("v3",["--min-sdk-version","28"]),("v2",["--min-sdk-version","24","--max-sdk-version","27"])):
        v=checked([bt/"apksigner","verify",*args,"--verbose","--print-certs",apk])
        h=re.findall(r"^Signer #1 certificate SHA-256 digest: ([a-f0-9]{64})\s*$",v,re.M)
        require(re.findall(r"^Number of signers:\s*(\d+)\s*$",v,re.M)==["1"] and len(h)==1 and re.search(r"^Signer #1 certificate DN:.*\bCN=CUT Disposable Color Pilot\b",v,re.M) is not None,"disposable matched verification key")
        require(re.search(r"^Verified using "+scheme+r" scheme \(APK Signature Scheme "+scheme+r"\): true\s*$",v,re.M) is not None,"signature scheme")
        fps.append(h[0])
    require(len(set(fps))==1,"scheme signer mismatch");return fps[0]
def main():
    p=argparse.ArgumentParser();p.add_argument("--build-tools",type=pathlib.Path,required=True);p.add_argument("--test",type=pathlib.Path,required=True)
    p.add_argument("--app",type=pathlib.Path);p.add_argument("--out",type=pathlib.Path);p.add_argument("--unsigned-test",action="store_true");a=p.parse_args()
    bt=a.build_tools.resolve();test=a.test.absolute();verify_test(bt,test)
    if a.unsigned_test:
        require(a.app is None and a.out is None,"unsigned test check only");print("Class-only instrumentation scope verified");return
    require(a.app is not None and a.out is not None,"explicit matched pair report")
    app=a.app.absolute();verify(bt,app,True,True);require(signer(bt,app)==signer(bt,test),"test and app signer mismatch")
    with a.out.open("x") as out:
        json.dump({"appSha256":sha(app),"testSha256":sha(test),"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"privatePilotAppVerified":True,"testOnlyRunner":RUNNER,"noDeclaredAppOrTestPermissions":True,"noEmbeddedFixtureProviderOrMedia":True,"appAbis":["arm64-v8a","x86_64"],"minSdk":28,"targetSdk":36},out,sort_keys=True)
if __name__=="__main__":main()
