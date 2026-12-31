#!/usr/bin/env python3
"""Pure local recipe/evidence regression tests; no network, adb, or emulator."""
from __future__ import annotations
import hashlib
import json
import pathlib
import tempfile
import unittest

from aggregate import aggregate,approved_signing,CHECKS,PHASES,observed_gate
from verify_fixture_media import verify_video,verify_audio
from provision import read_lock, LOCK
from verify_apks import signer,validate_badging,validate_permissions
from source_manifest import build
from loader_packages import packages

class GateTest(unittest.TestCase):
    def setUp(self):
        self.a="a"*64;self.b="b"*64
        self.sign={"appSha256":self.a,"testSha256":self.b,"sameDisposableSigner":True,"signatureSchemes":["v2","v3"],"minSdk":28,"targetSdk":36,"appAbis":["arm64-v8a","x86_64"],"nativeLoadAlignmentAtLeast16384":True,"zipAlignmentVerified":True,"noDeclaredAppOrTestPermissions":True,"instrumentationRunner":"org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification"}
        self.q={"checks":{x:"passed" for x in CHECKS},"instrumentExit":0,"resultCode":"-1","explicitFailure":False,"passed":True}
        self.identity={"androidApi":34,"appSha256":self.a,"testSha256":self.b}
    def test_requires_actual_markers_and_identity(self):
        self.assertTrue(observed_gate(self.q,self.identity,self.sign)["passed"])
        for change in ({"passed":False},{"instrumentExit":1},{"instrumentExit":False},{"resultCode":"0"},{"explicitFailure":True},{"checks":{}}):
            self.assertFalse(observed_gate({**self.q,**change},self.identity,self.sign)["passed"])
        self.assertFalse(observed_gate(self.q,{**self.identity,"androidApi":35},self.sign)["passed"])
        self.assertFalse(observed_gate(self.q,{**self.identity,"appSha256":"x"*64},self.sign)["passed"])
        self.assertFalse(observed_gate(self.q,{**self.identity,"testSha256":self.a},self.sign)["passed"])
        self.assertFalse(approved_signing({**self.sign,"noDeclaredAppOrTestPermissions":False}))
    def test_full_gate_and_failed_phase_is_sticky(self):
        with tempfile.TemporaryDirectory() as t:
            w=pathlib.Path(t);(w/"qualification").mkdir()
            def save(n,d): (w/n).write_text(json.dumps(d))
            save("signing.json",self.sign);save("qualification/identity.json",self.identity);save("qualification/qualification.json",self.q)
            rows=[{"path":"Geminert6-CUT/go.mod","size":10,"mode":0o644,"sha256":"c"*64},{"path":"Geminert6-Suite-Format/go.mod","size":20,"mode":0o644,"sha256":"d"*64}]
            src={"files":rows,"fileCount":2,"manifestSha256":hashlib.sha256(json.dumps(rows,sort_keys=True,separators=(",",":")).encode()).hexdigest()}
            save("source-before.json",src);save("source-after.json",src)
            save("source-identity.json",{"commit":"d"*40,"tree":"e"*40,"archiveSha256":"f"*64})
            lock,h=read_lock()
            save("tools.json",{"lockSha256":h,"go":lock["goVersion"],"jdk":lock["jdkVersion"],"xMobile":lock["xMobile"],"androidPlatform":lock["androidPlatform"],"androidBuildTools":lock["androidBuildTools"],"androidPlatformTools":lock["androidPlatformTools"],"androidNDK":lock["androidNDK"],"emulatorPin":lock["emulator"],"systemImagePin":lock["systemImage"],"fixtureFFmpeg":"synthetic-parser-test"})
            fixtures={}
            for n,samples,channels,rate in (("silent.mp4",0,0,0),("tone.mp4",153600,2,48000)):
                fixtures[n]={"sha256":"a"*64,"videoFrames":96,"fps":30,"width":1280,"height":720,"progressive":True,"color":"bt709-limited-8bit","audioSamples":samples,"audioChannels":channels,"sampleRate":rate,"actualDecodedProfileVerified":True}
            save("fixtures.json",{"fixtures":fixtures,"passed":True})
            save("boot.json",{"emulator":lock["emulator"],"guestApi":34,"guestAbi":"x86_64","kernelQemu":True,"kvmUsable":True,"onlyOwnedGuest":True})
            rows="".join(f"{p}\tpassed\n" for p in PHASES)
            (w/"results.tsv").write_text(rows)
            self.assertTrue(aggregate(w,0,LOCK)["passed"])
            self.assertFalse(aggregate(w,1,LOCK)["passed"])
            (w/"results.tsv").write_text(rows+"instrumentation\tfailed\ninstrumentation\tpassed\n")
            self.assertFalse(aggregate(w,0,LOCK)["passed"])
            (w/"results.tsv").write_text(rows)
            save("source-after.json",{**src,"manifestSha256":"0"*64})
            self.assertFalse(aggregate(w,0,LOCK)["passed"])
            save("source-after.json",src); (w/"qualification/qualification.json").unlink()
            self.assertFalse(aggregate(w,0,LOCK)["passed"])
    def test_source_manifest_rejects_links(self):
        with tempfile.TemporaryDirectory() as t:
            root=pathlib.Path(t)
            for n in ("Geminert6-CUT","Geminert6-Suite-Format"):
                (root/n).mkdir();(root/n/"source.txt").write_text(n)
            m=build(root);self.assertEqual(m["fileCount"],2)
            (root/"Geminert6-CUT/source.txt").write_text("changed")
            self.assertNotEqual(build(root)["manifestSha256"],m["manifestSha256"])
            (root/"Geminert6-CUT/link").symlink_to(root/"Geminert6-Suite-Format/source.txt")
            with self.assertRaises(ValueError):build(root)
    def test_actual_fixture_color_clock_profile(self):
        v={"codec_type":"video","codec_name":"h264","width":1280,"height":720,"pix_fmt":"yuv420p","sample_aspect_ratio":"1:1","r_frame_rate":"30/1","avg_frame_rate":"30/1","time_base":"1/90000","start_pts":0,"duration_ts":288000,"color_space":"bt709","color_primaries":"bt709","color_transfer":"bt709","color_range":"tv","field_order":"progressive"}
        frames=[{"best_effort_timestamp":i*3000,"interlaced_frame":0} for i in range(96)]
        verify_video(v,frames)
        for change in ({"color_primaries":"unknown"},{"color_transfer":"unknown"},{"color_range":"pc"},{"start_pts":1}):
            with self.assertRaises(RuntimeError):verify_video({**v,**change},frames)
        with self.assertRaises(RuntimeError):verify_video(v,frames[:-1])
        with self.assertRaises(RuntimeError):verify_video(v,frames[:-1]+[{"best_effort_timestamp":1,"interlaced_frame":0}])
        a={"codec_type":"audio","codec_name":"aac","sample_rate":"48000","channels":2,"time_base":"1/48000","start_pts":0,"duration_ts":153600}
        verify_audio(a)
        with self.assertRaises(RuntimeError):verify_audio({**a,"duration_ts":153599})
    def test_loader_repair_allowlist(self):
        good="error while loading shared libraries: libX11.so.6: cannot open shared object file"
        self.assertEqual(packages(good,127),["libx11-6"])
        self.assertEqual(packages(good,1),[])
        self.assertEqual(packages(good+"\nerror while loading shared libraries: libUnknown.so.1: cannot open shared object file",127),[])
        self.assertEqual(packages("Permission denied; apt install arbitrary-package",127),[])
    def test_apk_metadata_parser_refuses_non_qa(self):
        sig="Number of signers: 1\nSigner #1 certificate DN: CN=CUT Disposable CI QA, O=Geminert6 Synthetic QA\nSigner #1 certificate SHA-256 digest: "+self.a+"\nVerified using v3 scheme (APK Signature Scheme v3): true\n"
        self.assertEqual(signer(sig,"v3"),self.a)
        for bad in (sig.replace("Number of signers: 1","Number of signers: 2"),sig.replace("CUT Disposable CI QA","release key"),sig.replace(": true",": false")):
            with self.assertRaises(RuntimeError):signer(bad,"v3")
        package="org.geminert6.cut"
        v=f"package: name='{package}' versionCode='1'\nminSdkVersion:'28'\ntargetSdkVersion:'36'\n"
        validate_badging(v,package);validate_permissions("package: "+package+"\n",package)
        with self.assertRaises(RuntimeError):validate_badging(v+"application-debuggable\n",package)
        with self.assertRaises(RuntimeError):validate_permissions("package: "+package+"\nuses-permission: name='android.permission.INTERNET'\n",package)

if __name__=="__main__":unittest.main()
