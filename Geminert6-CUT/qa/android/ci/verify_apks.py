#!/usr/bin/env python3
"""Validate exact signed synthetic CUT app and qualification APKs; summary only."""
from __future__ import annotations
import argparse
import hashlib
import json
import pathlib
import re
import struct
import subprocess
import sys
import zipfile


def require(ok, message):
    if not ok:raise RuntimeError(message)


def checked(args):
    p=subprocess.run([str(x) for x in args],stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True,timeout=90,check=False)
    require(p.returncode==0,"APK verification tool failed: "+pathlib.Path(args[0]).name)
    return p.stdout


def sha(path):
    h=hashlib.sha256()
    with path.open("rb") as f:
        for b in iter(lambda:f.read(1<<20),b""):h.update(b)
    return h.hexdigest()


def signer(text, scheme):
    fps=re.findall(r"^Signer #1 certificate SHA-256 digest: ([0-9a-f]{64})\s*$",text,re.M)
    counts=re.findall(r"^Number of signers:\s*(\d+)\s*$",text,re.M)
    require(counts==["1"] and len(fps)==1,"expected exactly one APK signer")
    require(re.search(r"^Signer #1 certificate DN:.*\bCN=CUT Disposable CI QA\b",text,re.M) is not None,"unexpected signer identity label")
    require(re.search(r"^Verified using "+scheme+r" scheme \(APK Signature Scheme "+scheme+r"\): true\s*$",text,re.M) is not None,"required signature scheme verification failed")
    return fps[0]


def validate_badging(txt, package):
    require(re.findall(r"^package:\s+name='([^']+)'",txt,re.M)==[package],"unexpected APK package ID")
    require(re.findall(r"^minSdkVersion:\s*'(\d+)'\s*$",txt,re.M)==["28"],"minimum SDK not 28")
    require(re.findall(r"^targetSdkVersion:\s*'(\d+)'\s*$",txt,re.M)==["36"],"target SDK not 36")
    require("application-debuggable" not in txt,"APK unexpectedly debuggable")


def validate_permissions(txt, package):
    lines=[x.strip() for x in txt.splitlines() if x.strip()]
    require(lines==["package: "+package],"unexpected declared APK permissions")


def validate_elf(b,machine):
    require(len(b)>=64 and b[:7]==b"\x7fELF\x02\x01\x01","native library not 64-bit little-endian ELF")
    typ,arch=struct.unpack_from("<HH",b,16)
    require(typ==3 and arch==machine,"unexpected native ELF architecture/type")
    phoff,=struct.unpack_from("<Q",b,32)
    entsize,num=struct.unpack_from("<HH",b,54)
    require(entsize==56 and 0<num<=512 and phoff+entsize*num<=len(b),"invalid native program header table")
    loads=0
    for i in range(num):
        ptype,_,offset,vaddr,_,filesz,memsz,align=struct.unpack_from("<IIQQQQQQ",b,phoff+i*entsize)
        if ptype==1: # PT_LOAD
            loads+=1
            require(align>=16384 and align&(align-1)==0 and offset%align==vaddr%align and filesz<=memsz and offset+filesz<=len(b),
                    "native load segment is not valid >=16KiB aligned")
    require(loads>0,"ELF contains no loadable segments")


NATIVE_RUNNERS = {"org.geminert6.cut.NativeQualification", "org.geminert6.cut.HighProfileNativeQualification", "org.geminert6.cut.SoftwareOnlyNativeQualification", "org.geminert6.cut.SoftwareUiEditorQualification"}

PAIRED_RUNNER = "org.geminert6.cut.PairedAvQualification"

PAIRED_EDITOR_RUNNER = "org.geminert6.cut.PairedEditorQualification"

LOOK_RUNNER = "org.geminert6.cut.PairedLookQualification"

LOOK_UI_RUNNER = "org.geminert6.cut.LookEditorQualification"
CUBE3D_RUNNER = "org.geminert6.cut.PairedCube3DQualification"
CUBE3D_UI_RUNNER="org.geminert6.cut.Cube3DEditorQualification"
def validate_instrumentation(xml,paired_av=False,paired_ui=False,look=False,look_ui=False,cube3d=False,cube_ui=False):
    require(sum(map(bool,(paired_av,paired_ui,look,look_ui,cube3d,cube_ui)))<=1,"separate paired runner identities required")
    expected = NATIVE_RUNNERS | ({PAIRED_RUNNER} if paired_av else set()) | ({PAIRED_EDITOR_RUNNER} if paired_ui else set()) | ({LOOK_RUNNER} if look else set()) | ({LOOK_UI_RUNNER} if look_ui else set()) | ({CUBE3D_RUNNER} if cube3d else set()) | ({CUBE3D_UI_RUNNER} if cube_ui else set())
    starts=list(re.finditer(r"(?m)^([ \t]*)E: instrumentation\b[^\n]*$",xml))
    require(len(starts)==len(expected),"qualification instrumentation runner count mismatch")
    names=set()
    for m in starts:
        indentation=len(m.group(1));lines=[]
        for line in xml[m.end():].splitlines():
            if re.match(r"^\s*E:",line) and len(line)-len(line.lstrip())<=indentation:break
            lines.append(line)
        block="\n".join(lines)
        name=re.findall(r'android:name\([^)]*\)="([^"]+)"',block)
        target=re.findall(r'android:targetPackage\([^)]*\)="([^"]+)"',block)
        require(len(name)==1 and name[0] in expected and name[0] not in names and target==["org.geminert6.cut"],
                "qualification instrumentation runner/target mismatch")
        names.add(name[0])
    require(names==expected,"exact qualification runner identities differ")
    return names


def validate_qa_provider(xml,expected,paired_ui=False,look_ui=False):
    starts=list(re.finditer(r"(?m)^([ \t]*)E: provider\b[^\n]*$",xml))
    require(len(starts)==(1 if expected else 0),"unexpected QA-only provider registration")
    if not expected:return False
    m=starts[0];indentation=len(m.group(1));lines=[]
    for line in xml[m.end():].splitlines():
        if re.match(r"^\s*E:",line) and len(line)-len(line.lstrip())<=indentation:break
        lines.append(line)
    block="\n".join(lines)
    attrs=re.findall(r'android:([A-Za-z]+)\([^)]*\)=([^\n]+)',block)
    require(len(attrs)==4 and {n for n,_ in attrs}=={"name","exported","authorities","grantUriPermissions"},"unexpected QA provider attributes")
    require(re.findall(r'android:name\([^)]*\)="([^"]+)"',block)==([".LookEditorFixtureProvider"] if look_ui else [".PairEditorFixtureProvider"] if paired_ui else [".SoftwareUiFixtureProvider"]),"unexpected QA provider class")
    require(re.findall(r'android:authorities\([^)]*\)="([^"]+)"',block)==(["org.geminert6.cut.qa.lookedit"] if look_ui else ["org.geminert6.cut.qa.paired"] if paired_ui else ["org.geminert6.cut.qa.fixture"]),"unexpected QA provider authority")
    require(re.findall(r'android:exported\([^)]*\)=([^\s]+)',block)==["false"] and
            re.findall(r'android:grantUriPermissions\([^)]*\)=([^\s]+)',block)==["false"],"QA provider must remain app-private")
    return True


def validate_paired_editor_entry(xml, expected):
    # Scope individual XML blocks so unrelated exported flags or intent actions cannot qualify this entry.
    def entries(element):
        for m in re.finditer(r"(?m)^([ \t]*)E: "+element+r"(?: |$)[^\n]*$",xml):
            indent=len(m.group(1));ls=[]
            for l in xml[m.end():].splitlines():
                if re.match(r"^\s*E:",l) and len(l)-len(l.lstrip())<=indent:break
                ls.append(l)
            yield "\n".join(ls)
    lab=[b for b in entries("activity") if '=".PairEditorActivity"' in b]
    alias=[b for b in entries("activity-alias") if '=".PairEditorLabLauncher"' in b]
    require(len(lab)==len(alias)==int(expected),"paired editor or launcher in wrong build")
    if expected:
        require(len(list(entries("activity")))==3 and len(list(entries("activity-alias")))==1 and not any(list(entries(k)) for k in ("service","receiver")),"unexpected extra disposable app component")
        require(re.search(r'android:exported\([^)]*\)=false',lab[0]) is not None and "E: intent-filter" not in lab[0],"paired editor must not be directly exported")
        require(re.findall(r'android:targetActivity\([^)]*\)="([^"]+)"',alias[0])==[".PairEditorActivity"] and re.search(r'android:exported\([^)]*\)=true',alias[0]) is not None and
                alias[0].count("E: intent-filter")==1 and alias[0].count("E: action")==1 and alias[0].count("E: category")==1 and
                '="android.intent.action.MAIN"' in alias[0] and '="android.intent.category.LAUNCHER"' in alias[0] and "E: data" not in alias[0],
                "paired editor needs one launcher-only disposable alias with no external file handler")
    return expected


def validate_look_editor_entry(xml, expected):
    # Validate the same narrow launcher-only shape, but for distinct Look Lab
    # identities. Conversion uses only exact literal component names.
    mapped=xml.replace('=".LookEditorActivity"','=".PairEditorActivity"').replace('=".LookEditorLabLauncher"','=".PairEditorLabLauncher"')
    if expected:
        require('=".PairEditorActivity"' not in xml and '=".PairEditorLabLauncher"' not in xml,"unexpected legacy paired editor in look build")
    else:
        require(mapped==xml,"look editor entries outside dedicated build")
        return False
    return validate_paired_editor_entry(mapped,True)

def actual(bt,app,test,software_ui=False,paired_av=False,paired_ui=False,look=False,look_ui=False,cube3d=False,cube_ui=False):
    require(sum(map(bool,(software_ui,paired_av,paired_ui,look,look_ui,cube3d,cube_ui)))<=1,"separate software QA scopes are exclusive")
    fps=[]
    for p,package in ((app,"org.geminert6.cut"),(test,"org.geminert6.cut.qualification")):
        require(p.is_file() and not p.is_symlink() and 0<p.stat().st_size<=128<<20,"bounded regular signed QA APK required")
        checked([bt/"zipalign","-c","-P","16","4",p])
        # API 28+ selects v3; separately check v2 on the crypto verifier's
        # 24–27 range. This does not claim CUT supports those Android releases.
        v3=checked([bt/"apksigner","verify","--min-sdk-version","28","--verbose","--print-certs",p])
        v2=checked([bt/"apksigner","verify","--min-sdk-version","24","--max-sdk-version","27","--verbose","--print-certs",p])
        a,b=signer(v3,"v3"),signer(v2,"v2")
        require(a==b,"signature scheme signer mismatch")
        fps.append(a)
        badging=checked([bt/"aapt2","dump","badging",p]);validate_badging(badging,package)
        validate_permissions(checked([bt/"aapt2","dump","permissions",p]),package)
        with zipfile.ZipFile(p) as z:
            names=z.namelist()
            info=z.infolist()
            require(0<len(names)<=10000 and len(names)==len(set(names)) and
                    all(i.file_size<=64<<20 and i.compress_type in (zipfile.ZIP_STORED,zipfile.ZIP_DEFLATED) for i in info) and
                    sum(i.file_size for i in info)<=256<<20,"APK member budget, duplicates, or compression unsupported")
            require(z.testzip() is None,"APK ZIP CRC failure")
            if p==app:
                require("launchable-activity: name='org.geminert6.cut.MainActivity'" in badging,"application launcher missing")
                xml=checked([bt/"aapt2","dump","xmltree",p,"--file","AndroidManifest.xml"])
                validate_paired_editor_entry(xml,paired_ui)
                validate_look_editor_entry(xml,look_ui or cube_ui)
                provider_private=validate_qa_provider(xml,software_ui or paired_ui or look_ui or cube_ui,paired_ui,look_ui or cube_ui)
                # Read only bounded dex members; the actual UI classes belong to
                # this disposable APK and cannot appear in the normal builds.
                dex=b"".join(z.read(n) for n in names if re.fullmatch(r"classes[0-9]*\.dex",n))
                for name in (b"Lorg/geminert6/cut/LookEditorActivity;",b"Lorg/geminert6/cut/LookEditorStore;",b"Lorg/geminert6/cut/LookEditorFixtureProvider;"):
                    require((name in dex)==(look_ui or cube_ui),"look UI code in wrong build")
                for name in (b"Lorg/geminert6/cut/SoftwareCube3D;",b"Lorg/geminert6/cut/Cube3DRender;"):
                    require((name in dex)==(cube3d or cube_ui),"3D grade code in wrong build")
                require(b"Lorg/geminert6/cut/PilotCubeKind;" not in dex,"Color Pilot is not an ordinary or disposable QA build")
                if cube_ui:
                    require(b"Lorg/geminert6/cut/LookEditorRecipe;" in dex and b"Lorg/geminert6/cut/PairedCurveRender;" not in dex
                        and b"Lorg/geminert6/cut/SoftwareCurve1D;" not in dex,"editable 3D recipe must not contain 1D fallback classes")
                expected={"lib/arm64-v8a/libgojni.so":183,"lib/x86_64/libgojni.so":62}
                libs={n for n in names if re.fullmatch(r"lib/[^/]+/[^/]+\.so",n)}
                require(libs==set(expected),"expected exactly arm64 and x86_64 native bridge libraries")
                for n,m in expected.items():
                    require(1<=z.getinfo(n).file_size<=64<<20,"native library budget exceeded")
                    validate_elf(z.read(n),m)
            else:
                require("assets/silent.mp4" in names and "assets/tone.mp4" in names and "assets/tone-reference.pcm" in names,"synthetic qualification media missing")
                xml=checked([bt/"aapt2","dump","xmltree",p,"--file","AndroidManifest.xml"])
                validate_instrumentation(xml,paired_av,paired_ui,look,look_ui,cube3d,cube_ui)
                looks={"assets/amber-print.cube":32768,"assets/look-source.mp4":16<<20,"assets/look-plain.bin":3840,"assets/look-expected.bin":3840,"assets/look-audio.pcm":256000}
                require(set(names)&set(looks)==(set(looks) if look or look_ui else set()),"look fixtures outside their dedicated APK")
                if look or look_ui:
                    for n,limit in looks.items():
                        size=z.getinfo(n).file_size
                        require((0<size<=limit) if n.endswith((".mp4",".cube")) else size==limit,"look fixture bounds")
                edit_files={"assets/look-half.bin","assets/unsupported-3d.cube"}
                require(set(names)&edit_files==(edit_files if look_ui else set()),"editable grade fixtures in wrong scope")
                if look_ui:require(z.getinfo("assets/look-half.bin").file_size==3840 and 0<z.getinfo("assets/unsupported-3d.cube").file_size<=1024,"editable fixture bounds")
                cube_assets={"assets/cube-source.mp4":16<<20,"assets/crossmix.cube":512<<10,"assets/cube-audio.pcm":256000,"assets/cube-zero.bin":3840,"assets/cube-half.bin":3840,"assets/cube-full.bin":3840}
                require(set(names)&set(cube_assets)==(set(cube_assets) if cube3d or cube_ui else set()),"3D assets outside their separate build")
                if cube3d or cube_ui:
                    for n,limit in cube_assets.items():
                        size=z.getinfo(n).file_size
                        require((0<size<=limit) if n.endswith((".mp4",".cube")) else size==limit,"3D fixture bounds")
                cube_edit_assets={"assets/unsupported-1d.cube","assets/unsupported-domain.cube"}
                require(set(names)&cube_edit_assets==(cube_edit_assets if cube_ui else set()),"editable 3D negative fixtures in wrong scope")
                if cube_ui:
                    require(all(0<z.getinfo(n).file_size<=512<<10 for n in cube_edit_assets),"invalid 3D rejection fixture bounds")
                pairfiles={"assets/paired-av.mp4","assets/paired-reference-trim.pcm"}
                require((set(names)&pairfiles)==(pairfiles if paired_av or paired_ui else set()),"isolated paired fixtures in wrong scope")
                if paired_av or paired_ui:require(0<z.getinfo("assets/paired-av.mp4").file_size<=96<<20 and z.getinfo("assets/paired-reference-trim.pcm").file_size==256000,"invalid isolated paired fixture bounds")
    require(fps[0]==fps[1],"app/test QA signer differs")
    return {"appSha256":sha(app),"testSha256":sha(test),"sameDisposableSigner":True,
            "signatureSchemes":["v2","v3"],"minSdk":28,"targetSdk":36,
            "appAbis":["arm64-v8a","x86_64"],"nativeLoadAlignmentAtLeast16384":True,
            "zipAlignmentVerified":True,"noDeclaredAppOrTestPermissions":True,
            "instrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification",
            "highProfileInstrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.HighProfileNativeQualification",
            "softwareOnlyInstrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.SoftwareOnlyNativeQualification",
            "softwareUiInstrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.SoftwareUiEditorQualification",
            "softwareUiQaBuild":software_ui,"softwareUiFixtureProviderPrivate":bool(software_ui and provider_private),
            **({"pairedUiQaBuild":True,"pairedUiLauncherVerified":True,"pairedUiFixtureProviderPrivate":provider_private,"pairedUiInstrumentationRunner":"org.geminert6.cut.qualification/"+PAIRED_EDITOR_RUNNER} if paired_ui else {}),
            **({"pairedCube3dEditorQaBuild":True,"pairedCube3dEditorRunner":"org.geminert6.cut.qualification/"+CUBE3D_UI_RUNNER,"pairedCube3dEditorProviderPrivate":provider_private,"pairedCube3dEditorLauncherVerified":True} if cube_ui else {}),
            **({"pairedCube3dQaBuild":True,"pairedCube3dRunner":"org.geminert6.cut.qualification/"+CUBE3D_RUNNER} if cube3d else {}),
            **({"pairedLookEditorQaBuild":True,"pairedLookEditorRunner":"org.geminert6.cut.qualification/"+LOOK_UI_RUNNER,"pairedLookEditorProviderPrivate":provider_private,"pairedLookEditorLauncherVerified":True} if look_ui else {}),
            **({"pairedLookQaBuild":True,"pairedLookInstrumentationRunner":"org.geminert6.cut.qualification/"+LOOK_RUNNER} if look else {}),
            **({"pairedAvQaBuild":True,"pairedAvInstrumentationRunner":"org.geminert6.cut.qualification/"+PAIRED_RUNNER} if paired_av else {})}


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for n in ("build-tools","app","test","out"):p.add_argument("--"+n,type=pathlib.Path,required=True)
    p.add_argument("--software-ui",action="store_true")
    p.add_argument("--paired-av",action="store_true")
    p.add_argument("--paired-ui",action="store_true")
    p.add_argument("--paired-look",action="store_true")
    p.add_argument("--paired-look-ui",action="store_true")
    p.add_argument("--paired-cube3d",action="store_true")
    p.add_argument("--paired-cube3d-ui",action="store_true")
    a=p.parse_args();v=actual(a.build_tools.resolve(),a.app.absolute(),a.test.absolute(),a.software_ui,a.paired_av,a.paired_ui,a.paired_look,a.paired_look_ui,a.paired_cube3d,a.paired_cube3d_ui)
    with a.out.open("x") as f:json.dump(v,f,sort_keys=True,indent=2);f.write("\n")
    print("Matched disposable signer, actual APK signatures/SDK/ABIs/16KiB ELF and ZIP alignment, no permissions, qualification runner verified.")

if __name__=="__main__":
    try:main()
    except RuntimeError as e:sys.exit(str(e))
