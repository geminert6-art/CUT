#!/usr/bin/env python3
"""Pure local recipe/evidence regression tests; no network, adb, or emulator."""
from __future__ import annotations
import hashlib
import io
import os
from contextlib import redirect_stdout
import json
import pathlib
import tempfile
import unittest
from unittest import mock

import provision
import cleanup_owned

from aggregate import aggregate,approved_signing,CHECKS,PHASES,observed_gate,gate_diagnostics
from verify_fixture_media import verify_video,verify_audio
from provision import read_lock, LOCK
from verify_apks import signer,validate_badging,validate_permissions
from source_manifest import build
from loader_packages import packages


class ToolProvisionTest(unittest.TestCase):
    def test_exact_verified_api34_system_image_metadata(self):
        properties=b'Pkg.Desc=Android SDK System Image\nPkg.UserSrc=false\nPkg.Revision=2\nPkg.Dependencies=emulator#29.1.11\nAndroidVersion.ApiLevel=34\nAndroidVersion.ExtensionLevel=7\nAndroidVersion.IsBaseSdk=true\nSystemImage.Abi=x86_64\nSystemImage.GpuSupport=true\nSystemImage.TagId=default\nSystemImage.TagDisplay=Default Android System Image\n'
        self.assertEqual(hashlib.sha256(properties).hexdigest(),provision.API34_IMAGE_PROPERTIES_SHA256)
        with tempfile.TemporaryDirectory() as t:
            p=pathlib.Path(t)/"source.properties"
            p.write_bytes(properties)
            provision.verify_api34_image_properties(p)
            # The original filename-inferred revision check was incorrect.
            # Refuse hypothetical metadata revisions and different guest
            # API/ABI/tag, even same-length altered bytes.
            for changed in (properties.replace(b"Pkg.Revision=2",b"Pkg.Revision=4"),
                            properties.replace(b"ApiLevel=34",b"ApiLevel=35"),
                            properties.replace(b"Abi=x86_64",b"Abi=arm64 "),
                            properties.replace(b"TagId=default",b"TagId=google "),
                            properties+b"\n"):
                p.write_bytes(changed)
                with self.assertRaises(RuntimeError):provision.verify_api34_image_properties(p)
            p.write_bytes(properties)
            link=pathlib.Path(t)/"other.properties";link.symlink_to(p)
            with self.assertRaises(RuntimeError):provision.verify_api34_image_properties(link)

    def test_public_tool_trace_never_copies_arbitrary_failure_text(self):
        with tempfile.TemporaryDirectory() as t:
            p=pathlib.Path(t)/"trace";p.touch();trace=provision.Trace(p)
            with trace.step("lock"):pass
            secret="SYNTHETIC-PRIVATE-EXCEPTION"
            with self.assertRaises(RuntimeError):
                with trace.step("go-download"):raise RuntimeError(secret)
            out=io.StringIO()
            with redirect_stdout(out):self.assertTrue(provision.show_trace(p))
            self.assertEqual(out.getvalue().splitlines(),[
                "Android tooling: lock started","Android tooling: lock passed",
                "Android tooling: go-download started","Android tooling: go-download failed"])
            for malformed in (secret,"lock passed","lock started\nlock started","lock started\nlock failed\ngo-download started", "lock started\n"+secret,"x"*8193):
                p.write_text(malformed)
                out=io.StringIO()
                with redirect_stdout(out):self.assertFalse(provision.show_trace(p))
                self.assertEqual(out.getvalue(),"Android tooling: bounded diagnostics unavailable\n")
            p.write_text("lock started\n")
            with redirect_stdout(io.StringIO()):self.assertTrue(provision.show_trace(p))

    def test_missing_fixture_dependency_only_signed_ubuntu_package(self):
        # Pure local simulation: no sudo, apt, network, guest, external package
        # or real repository write occurs in this test.
        with tempfile.TemporaryDirectory() as t:
            root=pathlib.Path(t);p=root/"trace";p.touch();trace=provision.Trace(p)
            calls=[];installed=False
            real_is_file=pathlib.Path.is_file
            real_access=os.access
            fixture_paths={"/usr/bin/ffmpeg","/usr/bin/ffprobe"}
            def fake_is_file(path):
                if str(path) in fixture_paths:return installed
                if str(path)=="/usr/share/keyrings/ubuntu-archive-keyring.gpg":return True
                return real_is_file(path)
            def fake_access(path,mode):
                return installed if str(path) in fixture_paths else real_access(path,mode)
            def fake_command(args,**kwargs):
                nonlocal installed
                calls.append(args)
                if args[:3]==["sudo","-n","apt-get"]:
                    if args[-1]=="update":return ""
                    self.assertEqual(args[-5:],["install","-y","--no-install-recommends","--no-remove","ffmpeg"])
                    installed=True;return ""
                if args[0]=="/usr/bin/dpkg-query":return "ffmpeg: /usr/bin/ffmpeg\nffmpeg: /usr/bin/ffprobe\n"
                if args==["/usr/bin/ffmpeg","-version"]:return "ffmpeg version 6.1.1-3ubuntu5 Copyright\n"
                if args==["/usr/bin/ffprobe","-version"]:return "ffprobe version 6.1.1-3ubuntu5 Copyright\n"
                if args==["/usr/bin/ffmpeg","-hide_banner","-encoders"]:return " V....D libx264 test\n A....D aac test\n"
                self.fail("Unexpected simulated tool command")
            with mock.patch.object(provision,"hosted_guard",return_value=True), mock.patch.object(pathlib.Path,"is_file",fake_is_file), mock.patch.object(os,"access",fake_access), mock.patch.object(provision,"command",side_effect=fake_command):
                self.assertEqual(provision.fixture_package(root,trace),"6.1.1-3ubuntu5")
            apt=[a for a in calls if a[:3]==["sudo","-n","apt-get"]]
            self.assertEqual(len(apt),2)
            self.assertEqual((root/"fixture-ubuntu.list").read_text(),provision.UBUNTU_FIXTURE_SOURCES)
            for row in provision.UBUNTU_FIXTURE_SOURCES.splitlines():
                self.assertIn("signed-by=/usr/share/keyrings/ubuntu-archive-keyring.gpg",row)
                self.assertIn(row.split()[3],("https://archive.ubuntu.com/ubuntu","https://security.ubuntu.com/ubuntu"))
            for a in apt:
                for option in ("APT::Get::AllowUnauthenticated=false","Acquire::AllowInsecureRepositories=false","Acquire::AllowDowngradeToInsecureRepositories=false","Dir::Etc::sourceparts=-"):
                    self.assertIn(option,a)
            self.assertEqual(os.readlink(root/"fixture-bin/ffmpeg"),"/usr/bin/ffmpeg")
            self.assertEqual(os.readlink(root/"fixture-bin/ffprobe"),"/usr/bin/ffprobe")
            with redirect_stdout(io.StringIO()):self.assertTrue(provision.show_trace(p))

    def test_fixture_guard_refuses_before_any_command(self):
        with tempfile.TemporaryDirectory() as t:
            root=pathlib.Path(t);p=root/"trace";p.touch();trace=provision.Trace(p)
            with mock.patch.object(provision,"hosted_guard",return_value=False), mock.patch.object(provision,"command") as command:
                with self.assertRaises(RuntimeError):provision.fixture_package(root,trace)
                command.assert_not_called()
            self.assertFalse((root/"fixture-ubuntu.list").exists())
            self.assertEqual(p.read_text(),"fixture-presence started\nfixture-presence failed\n")


class CleanupAndDiagnosticsTest(unittest.TestCase):
    def test_refuse_unowned_or_aliased_cleanup_scope(self):
        with tempfile.TemporaryDirectory() as t:
            root=pathlib.Path(t); good=root/"cut-android-ci.ABC12345";good.mkdir(mode=0o700)
            wrong=root/"unrelated";wrong.mkdir(mode=0o700);(wrong/"keep").write_text("synthetic")
            alias=root/"cut-android-ci.AAAAAAAA";alias.symlink_to(wrong)
            for path in (wrong,alias):
                with self.assertRaises(ValueError):cleanup_owned.remove_work(path,root)
            self.assertTrue((wrong/"keep").exists())
            tools=good/"tools";tools.mkdir();(tools/"gopath").symlink_to(wrong)
            with self.assertRaises(ValueError):cleanup_owned.clear_module_cache(good,root)
            self.assertTrue((wrong/"keep").exists())
            cleanup_owned.remove_work(good,root)
            self.assertTrue((wrong/"keep").exists())
            report=root/"cut-android-summary";report.mkdir();p=report/"summary.json"
            p.write_text('{"passed":true}')
            cleanup_owned.finish_summary(p,"failed")
            self.assertEqual(json.loads(p.read_text()),{"passed":False,"cleanup":"failed"})

    def test_qualification_diagnostics_are_bounded_and_informational(self):
        with tempfile.TemporaryDirectory() as t:
            w=pathlib.Path(t);q=w/"qualification";q.mkdir();p=q/"steps.tsv"
            p.write_text("apk-preflight\tstarted\napk-preflight\tpassed\nguest-preflight\tstarted\nguest-preflight\tfailed\n")
            (q/"failure-category.json").write_text('{"failureCategory":"framework-instrumentation-failed","secret":"PRIVATE_SYNTHETIC_DETAIL"}')
            d=gate_diagnostics(w)
            self.assertTrue(d["traceValid"]);self.assertEqual(d["steps"]["guest-preflight"],"failed")
            self.assertEqual(d["failureCategory"],"framework-instrumentation-failed")
            self.assertNotIn("PRIVATE_SYNTHETIC_DETAIL",json.dumps(d))
            (q/"failure-category.json").write_text('{"failureCategory":"PRIVATE_SYNTHETIC_DETAIL"}')
            p.write_text("apk-preflight\tstarted\nPRIVATE_SYNTHETIC_DETAIL\tpassed\n")
            d=gate_diagnostics(w)
            self.assertFalse(d["traceValid"]);self.assertEqual(d["failureCategory"],"unavailable")
            self.assertNotIn("PRIVATE_SYNTHETIC_DETAIL",json.dumps(d))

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
