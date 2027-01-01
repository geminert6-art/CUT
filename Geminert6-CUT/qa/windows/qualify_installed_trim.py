"""Opt-in native *installed-host* acceptance on a dedicated, clean x64 Windows
test account. Never install anything, download software, print login receipts,
send test artifacts, or clean an application-owned directory. A separate human
gate covers the Start Menu, native dialogs, and unsigned installer.
"""
import argparse, ctypes, hashlib, importlib.util, json, os, platform, queue, re, subprocess, sys, tempfile, threading, zipfile
from pathlib import Path
from urllib.parse import urlsplit,parse_qs
from trim_browser_smoke import run as browser_run
from installed_trim_inventory import verify_install,pinned_file,ordinary,ancestry,installed_files,InventoryError
PIN="d760e1b3574402ed18b4865851f87d87e73965a982e6453212df8621fed1c508"
class QualificationError(Exception):pass
def check(v,msg):
    if not v:raise QualificationError(msg)
def sha(path):
    with path.open("rb") as f:return hashlib.file_digest(f,"sha256").hexdigest()
def ff(cmd,**kw):
    return subprocess.run(cmd,check=True,stdin=subprocess.DEVNULL,stderr=subprocess.PIPE,stdout=subprocess.PIPE,timeout=90,**kw).stdout
def markers(exe,file,n):
    out=ff([str(exe),"-nostdin","-hide_banner","-loglevel","error","-threads","2","-filter_threads","1","-protocol_whitelist","file,pipe","-format_whitelist","mov,mp4,m4a,3gp,3g2,mj2","-f","mov","-i",str(file),"-map","0:v:0","-sn","-dn","-an","-vf","scale=16:9:flags=area","-pix_fmt","rgb24","-fps_mode","passthrough","-threads","1","-f","rawvideo","pipe:1"])
    k=16*9*3;check(len(out)==k*n,"unexpected decoded frame count");return [out[i:i+k]for i in range(0,len(out),k)]
def standard_windows():
    check(sys.platform=="win32" and platform.machine().lower() in ("amd64","x86_64"),"native x64 Windows qualification required")
    kernel=ctypes.WinDLL("kernel32",use_last_error=True);adv=ctypes.WinDLL("advapi32",use_last_error=True)
    current=kernel.GetCurrentProcess;current.restype=ctypes.c_void_p
    wow=kernel.IsWow64Process2;wow.argtypes=(ctypes.c_void_p,ctypes.POINTER(ctypes.c_uint16),ctypes.POINTER(ctypes.c_uint16));wow.restype=ctypes.c_int
    proc,native=ctypes.c_uint16(),ctypes.c_uint16()
    check(wow(current(),ctypes.byref(proc),ctypes.byref(native)) and proc.value==0 and native.value==0x8664,"emulated or unknown Windows architecture")
    op=adv.OpenProcessToken;op.argtypes=(ctypes.c_void_p,ctypes.c_uint32,ctypes.POINTER(ctypes.c_void_p));op.restype=ctypes.c_int
    ti=adv.GetTokenInformation;ti.argtypes=(ctypes.c_void_p,ctypes.c_int,ctypes.c_void_p,ctypes.c_uint32,ctypes.POINTER(ctypes.c_uint32));ti.restype=ctypes.c_int
    close=kernel.CloseHandle;close.argtypes=(ctypes.c_void_p,);close.restype=ctypes.c_int
    token=ctypes.c_void_p();check(op(current(),0x8,ctypes.byref(token)),"current token unavailable")
    try:
        elevated,n=ctypes.c_uint32(),ctypes.c_uint32()
        check(ti(token,20,ctypes.byref(elevated),ctypes.sizeof(elevated),ctypes.byref(n)) and n.value==ctypes.sizeof(elevated) and elevated.value==0 and not ctypes.windll.shell32.IsUserAnAdmin(),"use a non-elevated disposable account")
    finally:close(token)
    return kernel
def known_folder(id):
    local=ctypes.create_unicode_buffer(260)
    check(ctypes.windll.shell32.SHGetFolderPathW(None,id,None,0,local)==0,"known-folder unavailable")
    return Path(local.value)
def edge_and_shortcut(kernel,browser,edge_sha,installed):
    pinned_file(browser,edge_sha)
    allowed=[]
    for folder_id in (0x2a,0x26):
        try:allowed.append(known_folder(folder_id)/"Microsoft"/"Edge"/"Application"/"msedge.exe")
        except QualificationError:pass
    check(browser in allowed,"browser is not the OS-resolved installed Microsoft Edge path")
    link=known_folder(0x2)/"Geminert6 CUT Trim Pilot (experimental).lnk"
    check(ancestry(link) and ordinary(link),"separate pilot Start Menu shortcut missing")
    system=ctypes.create_unicode_buffer(32768);n=kernel.GetSystemDirectoryW(system,len(system))
    check(0<n<len(system),"system directory unavailable")
    power=Path(system.value)/"WindowsPowerShell"/"v1.0"/"powershell.exe"
    check(ancestry(power) and ordinary(power),"local Windows signature verification unavailable")
    # Run only the documented OS-local verifier on explicitly selected files.
    # No user-provided code, no installed app launch in this inspection.
    script=r"""
$ErrorActionPreference='Stop'
$signature=Get-AuthenticodeSignature -LiteralPath $env:CUT_QA_SIGNED_EDGE
if ($signature.Status -ne 'Valid' -or !$signature.SignerCertificate -or $signature.SignerCertificate.Subject -notmatch '(^|,\s*)CN=Microsoft Corporation(,|$)') {exit 5}
$shortcut=(New-Object -ComObject WScript.Shell).CreateShortcut($env:CUT_QA_LINK)
if ($shortcut.TargetPath -ne $env:CUT_QA_TARGET -or $shortcut.Arguments -ne '--windows-trim-pilot') {exit 6}
exit 0
"""
    env={**os.environ,"CUT_QA_SIGNED_EDGE":str(browser),"CUT_QA_LINK":str(link),"CUT_QA_TARGET":str(installed/"CUT.exe")}
    check(subprocess.run([str(power),"-NoLogo","-NoProfile","-NonInteractive","-Command",script],cwd=system.value,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,timeout=60).returncode==0,"Edge signature or installed shortcut target/args refused")
def reviewed_source():
    builder=Path(__file__).resolve().parents[2]/"packaging"/"build_desktop.py"
    spec=importlib.util.spec_from_file_location("reviewed_cut_packager",builder)
    module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
    return module.source_inventory()
def host_receipt(child):
    q=queue.Queue();threading.Thread(target=lambda:q.put(child.stdout.readline(4097)),daemon=True).start();line=q.get(timeout=120)
    check(0<len(line)<=4096,"installed pilot exited or excessive startup receipt");ready=json.loads(line)
    check(ready.get("scope")=="CUT local Windows 720p30 trim pilot" and ready.get("url"),"installed host refused qualification prerequisites")
    u=urlsplit(ready["url"]);check(u.scheme=="http" and u.hostname=="127.0.0.1" and u.port and not u.username and u.path=="/" and not u.fragment and len(parse_qs(u.query).get("open",[""])[0])==43 and ready["origin"]=="http://"+u.netloc,"invalid loopback receipt")
    return ready
def saved_native_proofs(pilot,selected,source_sha,output_sha):
    check(isinstance(selected,str) and re.fullmatch(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}",selected),"invalid returned disposable project")
    files=installed_files(pilot/"projects"/selected)
    sources=[p for n,p in files.items() if re.fullmatch(r"assets/[0-9a-f-]+/original\.mp4",n)]
    exports=[p for n,p in files.items() if re.fullmatch(r"exports/[0-9a-f-]+/output\.mp4",n)]
    check(len(sources)==len(exports)==1,"retained synthetic source/output inventory changed")
    check(all(0<p.stat().st_size<=4<<20 for p in sources+exports) and sha(sources[0])==source_sha and sha(exports[0])==output_sha,"retained native bytes changed")
def main():
    ap=argparse.ArgumentParser(description=__doc__);ap.add_argument("--disposable-account",action="store_true",required=True)
    for arg in ("archive","ffmpeg","ffprobe","browser","build-archive","installer"):ap.add_argument("--"+arg,type=Path,required=True)
    for arg in ("build-archive-sha256","installer-sha256","edge-sha256"):ap.add_argument("--"+arg,required=True)
    a=ap.parse_args();kernel=standard_windows()
    check(all(p.is_absolute() and p.is_file() and not p.is_symlink() for p in (a.archive,a.ffmpeg,a.ffprobe,a.browser,a.build_archive,a.installer)),"absolute local files required")
    base=known_folder(28);installed=base/"Programs"/"Geminert6"/"CUT-dev";host=installed/"cutdesk.exe";r0=base/"Geminert6"/"CUT"/"projects";pilot=base/"Geminert6-CUT-Windows-Trim-Pilot-v1"
    check(host.is_file() and (installed/"CUT.exe").is_file() and (installed/".cut-dev-install").is_file(),"separately installed qualification build required")
    check(not r0.exists() and not pilot.exists(),"refuse existing R0 or trim data: use a new disposable Windows profile")
    inventory=verify_install(a.build_archive,a.build_archive_sha256,a.installer,a.installer_sha256,installed,reviewed_source())
    edge_and_shortcut(kernel,a.browser,a.edge_sha256,installed)
    check(a.archive.stat().st_size<=512<<20 and sha(a.archive)==PIN,"archive differs from approved distribution")
    trusted={}
    with zipfile.ZipFile(a.archive) as z:
        for p,name in ((a.ffmpeg,"ffmpeg.exe"),(a.ffprobe,"ffprobe.exe")):
            file=z.getinfo("ffmpeg-7.1.1-full_build/bin/"+name);check(p.name==name and p.stat().st_size==file.file_size and file.file_size<=512<<20,"wrong selected program")
            with z.open(file) as src:trusted[p]=hashlib.file_digest(src,"sha256").hexdigest()
            check(trusted[p]==sha(p),"local program differs from approved archive")
    with tempfile.TemporaryDirectory() as tmp:
        wd=Path(tmp);src=wd/"Twelve gray frames.mp4";out=wd/"selected-trim.mp4"
        hostargs=[str(host),"--windows-trim-pilot","--approved-media-archive",str(a.archive),"--ffmpeg",str(a.ffmpeg),"--ffprobe",str(a.ffprobe)]
        # Verify refusal before any collection is created; synthetic invalid
        # stand-ins are never executed. Only the disposable test dir is written.
        wrong=wd/"wrong-tools";wrong.mkdir()
        for name in ("ffmpeg.exe","ffprobe.exe"):(wrong/name).write_bytes(b"synthetic invalid dependency")
        badargs=[str(host),"--windows-trim-pilot","--approved-media-archive",str(a.archive),"--ffmpeg",str(wrong/"ffmpeg.exe"),"--ffprobe",str(wrong/"ffprobe.exe")]
        refused=subprocess.run(badargs,cwd=installed,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,timeout=120)
        check(refused.returncode!=0 and b'"url"' not in refused.stdout and not pilot.exists() and not r0.exists(),"wrong media tools did not fail before collection creation")
        child=subprocess.Popen(hostargs,cwd=installed,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL)
        try:
            ready=host_receipt(child)
            second=subprocess.run(hostargs,cwd=installed,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,timeout=120)
            check(second.returncode!=0 and b'"url"' not in second.stdout,"duplicate trim host admitted while the first held its collection")
            # Use programs only after the actual pilot has accepted and pinned
            # the pair. Synthetic silent source; no existing user media.
            ff([str(a.ffmpeg),"-nostdin","-v","error","-f","lavfi","-i","nullsrc=s=1280x720:r=30,geq=lum=16+18*N:cb=128:cr=128","-frames:v","12","-vf","setsar=1,format=yuv420p","-c:v","libx264","-threads","2","-preset","ultrafast","-bf","0","-x264-params","colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv","-color_range","tv","-color_primaries","bt709","-color_trc","bt709","-colorspace","bt709","-video_track_timescale","30000","-movflags","+frag_keyframe+delay_moov+default_base_moof",str(src)])
            first=sha(src);selected=browser_run({"url":ready["url"],"origin":ready["origin"],"chrome":str(a.browser),"file":str(src),"native_output":str(out)})
            check(child.wait(timeout=20)==0,"installed host did not quit cleanly");check(not r0.exists() and pilot.is_dir(),"pilot touched R0 or missed its separate collection")
            downloaded=sha(out);saved_native_proofs(pilot,selected,first,downloaded)
            # New host process, independent fresh receipt and browser context;
            # reopen saved [3,9), and confirm no stale download is restored.
            check(inventory==verify_install(a.build_archive,a.build_archive_sha256,a.installer,a.installer_sha256,installed,reviewed_source()),"installed payload changed")
            child=subprocess.Popen(hostargs,cwd=installed,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL)
            ready2=host_receipt(child)
            check(ready2["url"]!=ready["url"],"old bootstrap was reused")
            browser_run({"url":ready2["url"],"origin":ready2["origin"],"chrome":str(a.browser),"reopen_project":selected})
            check(child.wait(timeout=20)==0 and not r0.exists(),"cold reopen/quit changed R0")
            saved_native_proofs(pilot,selected,first,downloaded)
            check(sha(src)==first and out.is_file() and 0<out.stat().st_size<=4<<20 and sha(out)==downloaded,"source/output bounds or identity lost")
            # Reconfirm selected bytes before running test readers after host exit.
            for p,v in trusted.items():check(sha(p)==v,"test decoder changed")
            streams=json.loads(ff([str(a.ffprobe),"-v","error","-show_entries","stream=index,codec_type,codec_name,width,height,avg_frame_rate","-of","json",str(out)]))["streams"]
            check(len(streams)==1 and (streams[0]["codec_type"],streams[0]["codec_name"],streams[0]["width"],streams[0]["height"],streams[0]["avg_frame_rate"])==("video","h264",1280,720,"30/1"),"output geometry/rate/silence failed")
            original,actual=markers(a.ffmpeg,src,12),markers(a.ffmpeg,out,6)
            for index,frame in enumerate(actual):
                distances=sorted((sum(abs(a-b)for a,b in zip(frame,candidate)),n)for n,candidate in enumerate(original))
                check(distances[0][1]==index+3 and distances[1][0]-distances[0][0]>len(frame)*8,"output is not an independently identifiable source frame")
            check(inventory==verify_install(a.build_archive,a.build_archive_sha256,a.installer,a.installer_sha256,installed,reviewed_source()),"installed payload changed")
            print(json.dumps(inventory,sort_keys=True))
            print("PASS installed Windows x64 trim HOST only: exact reviewed payload, pinned approved installer and Edge, inspected shortcut target/args, non-elevated token, wrong tools refused before creation, exact six source frames [3,9), original and committed output preserved through cancellation and cold restart, R0 absent, authenticated cold quit/relaunch/reopen/quit. The actual CUT.exe launcher, Start Menu launch, and native file-dialog behavior have NOT been exercised.")
        finally:
            if child.poll() is None:child.terminate()
            child.wait(timeout=20)
if __name__=="__main__":
    try:main()
    except (QualificationError,InventoryError) as failure:
        print("FAIL installed trim: "+str(failure),file=sys.stderr);sys.exit(1)
    except Exception as failure:
        print("FAIL installed trim: "+type(failure).__name__+" (local details omitted; no release claim)",file=sys.stderr);sys.exit(1)
