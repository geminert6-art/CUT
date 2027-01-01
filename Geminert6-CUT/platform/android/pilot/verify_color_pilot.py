#!/usr/bin/env python3
"""Verify separate Color Pilot or ordinary APK structure, not a real device run."""
import argparse,hashlib,json,pathlib,re,sys,zipfile
HERE=pathlib.Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parents[2]/"qa/android/ci"))
from verify_apks import require,checked,validate_badging,validate_permissions,validate_elf,sha

def blocks(xml,kind):
    for m in re.finditer(r"(?m)^([ \t]*)E: "+re.escape(kind)+r"(?: |$)[^\n]*$",xml):
        level=len(m.group(1));rows=[]
        for l in xml[m.end():].splitlines():
            if re.match(r"^\s*E:",l) and len(l)-len(l.lstrip())<=level:break
            rows.append(l)
        yield "\n".join(rows)
def manifest(xml,pilot):
    for k in ("uses-permission","uses-permission-sdk-23","instrumentation","provider","receiver","service","activity-alias","queries"):
        require(not list(blocks(xml,k)),"unexpected manifest component: "+k)
    expected={"org.geminert6.cut.MainActivity":True,"org.geminert6.cut.HighProfileLabActivity":False}
    if pilot:expected["org.geminert6.cut.LookEditorActivity"]=False
    got={}
    for b in blocks(xml,"activity"):
        own=re.split(r"(?m)^\s*E:",b,maxsplit=1)[0]
        n=re.findall(r'android:name\([^)]*\)="([^"]+)"',own)
        e=re.findall(r'android:exported\([^)]*\)=(true|false)',own)
        require(len(n)==1 and len(e)==1,"activity name/export flag")
        name=n[0] if not n[0].startswith(".") else "org.geminert6.cut"+n[0]
        require(name not in got and name in expected,"unexpected activity")
        got[name]=(e[0]=="true")
        if name=="org.geminert6.cut.MainActivity":
            require(b.count("E: intent-filter")==1 and b.count("E: action")==1 and b.count("E: category")==1 and "E: data" not in b
                and '="android.intent.action.MAIN"' in b and '="android.intent.category.LAUNCHER"' in b,"ordinary launcher only")
        else:require("E: intent-filter" not in b,"internal activity must have no external handler")
    require(got==expected,"activity identities/private scope")
    app=list(blocks(xml,"application"));require(len(app)==1,"exact application node")
    require(re.findall(r'android:allowBackup\([^)]*\)=(true|false)',app[0])==["false"]
        and re.findall(r'android:usesCleartextTraffic\([^)]*\)=(true|false)',app[0])==["false"],"backup or cleartext changed")
def signature(bt,apk):
    fps=[]
    for scheme,args in (("v3",["--min-sdk-version","28"]),("v2",["--min-sdk-version","24","--max-sdk-version","27"])):
        v=checked([bt/"apksigner","verify",*args,"--verbose","--print-certs",apk])
        h=re.findall(r"^Signer #1 certificate SHA-256 digest: ([a-f0-9]{64})\s*$",v,re.M)
        require(re.findall(r"^Number of signers:\s*(\d+)\s*$",v,re.M)==["1"] and len(h)==1,"one disposable signer required")
        require(re.search(r"^Signer #1 certificate DN:.*\bCN=CUT Disposable Color Pilot\b",v,re.M) is not None,"not local pilot signer")
        require(re.search(r"^Verified using "+scheme+r" scheme \(APK Signature Scheme "+scheme+r"\): true\s*$",v,re.M) is not None,"signature scheme")
        fps.append(h[0])
    require(len(set(fps))==1,"signature identity changed")
def verify(bt,apk,pilot,signed=False):
    require(apk.is_file() and not apk.is_symlink() and 0<apk.stat().st_size<=128<<20,"bounded explicit APK")
    package="org.geminert6.cut.colorpilot" if pilot else "org.geminert6.cut"
    checked([bt/"zipalign","-c","-P","16","4",apk])
    badging=checked([bt/"aapt2","dump","badging",apk]);validate_badging(badging,package)
    require("launchable-activity: name='org.geminert6.cut.MainActivity'" in badging,"ordinary desk launcher")
    require(("application-label:'CUT Color Pilot'" if pilot else "application-label:'CUT'") in badging,"display label differs")
    validate_permissions(checked([bt/"aapt2","dump","permissions",apk]),package)
    manifest(checked([bt/"aapt2","dump","xmltree",apk,"--file","AndroidManifest.xml"]),pilot)
    with zipfile.ZipFile(apk) as z:
        names=z.namelist();require(len(names)==len(set(names)) and sum(i.file_size for i in z.infolist())<=128<<20
          and all(i.file_size<=64<<20 for i in z.infolist()) and z.testzip() is None,"bounded unique APK members")
        require(not any(n.startswith("assets/") for n in names),"no fixture or user asset in pilot/ordinary")
        dex=b"".join(z.read(n) for n in names if re.fullmatch(r"classes[0-9]*\.dex",n))
        require((b"Paired Color Pilot" in dex)==pilot,"visible Color Pilot desk entry in wrong build")
        for cls in ("SoftwareCurve1D","SoftwareCube3D","PairedCurveRender","Cube3DRender","PilotCubeKind","LookEditorActivity","LookEditorStore","LookEditorRecipe","PairedReviewPlayer","ReviewLeaseTicket"):
            require((("Lorg/geminert6/cut/"+cls+";").encode() in dex)==pilot,"grade/pilot classes in wrong build")
        for cls in ("LookEditorFixtureProvider","PairEditorFixtureProvider","PairEditorActivity","SoftwareUiFixtureProvider","LookEditorQualification",
                    "Cube3DEditorQualification","PairedCube3DQualification","PairedLookQualification","NativeQualification","PairedAvQualification"):
            require(("Lorg/geminert6/cut/"+cls+";").encode() not in dex,"synthetic QA class in user APK")
        libs={"lib/arm64-v8a/libgojni.so":183,"lib/x86_64/libgojni.so":62}
        require({p for p in names if re.fullmatch(r"lib/[^/]+/[^/]+\.so",p)}==set(libs),"expected both compiled ABIs")
        for n,v in libs.items():validate_elf(z.read(n),v)
    if signed:
        require(pilot,"do not sign ordinary release with disposable pilot key");signature(bt,apk)
    return {"scope":"static package/build verification only; no Files picker, emulator, physical-device, hardware, native launch or distribution qualification",
      "package":package,"apkSha256":sha(apk),"ordinaryDefault":not pilot,"separateColorPilot":pilot,"noDeclaredPermissions":True,
      "noSyntheticFixtureProviderRunnerOrMedia":True,"privateColorActivity":pilot,"sameOrdinaryDeskLauncher":True,
      "appAbis":["arm64-v8a","x86_64"],"minSdk":28,"targetSdk":36,"zipAnd16KiBElfAlignmentVerified":True,"ephemeralPilotSignerVerified":signed}
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--build-tools",type=pathlib.Path,required=True);p.add_argument("--apk",type=pathlib.Path,required=True)
    p.add_argument("--out",type=pathlib.Path,required=True);p.add_argument("--ordinary",action="store_true");p.add_argument("--signed-pilot",action="store_true");a=p.parse_args()
    v=verify(a.build_tools.resolve(),a.apk.absolute(),not a.ordinary,a.signed_pilot)
    with a.out.open("x") as f:json.dump(v,f,sort_keys=True,indent=2);f.write("\n")
    print("Static package scope, manifest, zero permissions, no synthetic fixtures/classes, ABI/ZIP verified:",v["package"])
if __name__=="__main__":
    try:main()
    except RuntimeError as e:sys.exit(str(e))
