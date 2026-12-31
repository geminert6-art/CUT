#!/usr/bin/env python3
"""Qualify actual embedded CUT test fixtures before emulator execution.

Only two explicit original synthetic MP4s; no arbitrary archive extraction or
network media. Independent FFmpeg/ffprobe are fixture tools, not app runtime.
"""
from __future__ import annotations
import argparse
import hashlib
import json
import pathlib
import re
import struct
import subprocess
import sys
import tempfile
import zipfile

NAMES=("silent.mp4","tone.mp4")
FRAMES=96
SAMPLES=153600
MAX_FIXTURE=16<<20
MOV=["-protocol_whitelist","file,pipe","-f","mov","-enable_drefs","0","-use_absolute_path","0"]


def require(ok, message):
    if not ok:raise RuntimeError(message)


def local_json(args):
    p=subprocess.run(args,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,timeout=45,check=False)
    require(p.returncode==0 and 0<len(p.stdout)<=2<<20,"fixture metadata/decode probe failed")
    return json.loads(p.stdout)


def verify_video(v,frames):
    require(v.get("codec_type")=="video" and v.get("codec_name")=="h264" and
            v.get("width")==1280 and v.get("height")==720 and
            v.get("pix_fmt")=="yuv420p" and v.get("sample_aspect_ratio")=="1:1" and
            v.get("r_frame_rate")=="30/1" and v.get("avg_frame_rate")=="30/1" and
            v.get("time_base")=="1/90000" and v.get("start_pts")==0 and v.get("duration_ts")==288000 and
            v.get("color_space")=="bt709" and v.get("color_primaries")=="bt709" and
            v.get("color_transfer")=="bt709" and v.get("color_range")=="tv" and
            v.get("field_order")=="progressive","fixture does not meet exact 720p progressive 30fps limited Rec.709 profile")
    require(all(d.get("rotation",0)==0 for d in v.get("side_data_list",[])),"synthetic source retained rotation")
    require(len(frames)==FRAMES,"actual decoded fixture frame count not 96")
    for index,f in enumerate(frames):
        require(f.get("best_effort_timestamp")==index*3000 and f.get("interlaced_frame")==0,
                "fixture decoded presentation grid or interlace mismatch")


def verify_audio(a):
    require(a.get("codec_type")=="audio" and a.get("codec_name")=="aac" and
            a.get("sample_rate")=="48000" and a.get("channels")==2 and
            a.get("time_base")=="1/48000" and a.get("start_pts")==0 and a.get("duration_ts")==SAMPLES,
            "fixture audio does not meet exact zero-origin 48kHz stereo AAC presentation count")


def verify(path, tone, reference=None):
    require(path.is_file() and not path.is_symlink() and 0<path.stat().st_size<=MAX_FIXTURE,"bounded synthetic fixture required")
    probe=local_json(["ffprobe","-v","error","-show_streams","-of","json",*MOV,"-i",str(path)])
    streams=probe.get("streams",[])
    require(len(streams)==(2 if tone else 1),"fixture has unexpected stream layout")
    decoded=local_json(["ffprobe","-v","error","-threads","2","-select_streams","v:0","-show_frames","-show_entries","frame=best_effort_timestamp,interlaced_frame","-of","json",*MOV,"-i",str(path)])
    verify_video(streams[0],decoded.get("frames",[]))
    if tone:
        verify_audio(streams[1])
        args=["ffmpeg","-v","error","-nostdin","-threads","2",*MOV,"-i",str(path),"-map","0:a:0","-vn","-ac","2","-ar","48000","-c:a","pcm_s16le","-f","s16le","pipe:1"]
        # Declared fixture duration/size is verified first. This actual independent
        # decoder verifies every output sample for a small synthetic fixture.
        p=subprocess.run(args,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,timeout=45,check=False)
        require(p.returncode==0 and len(p.stdout)==SAMPLES*4,"actual decoded stereo PCM sample count mismatch")
        peak=max(abs(v[0]) for v in struct.iter_unpack("<h",p.stdout))
        require(peak>=1000,"synthetic tone unexpectedly silent")
        if reference is not None:
            require(reference.is_file() and not reference.is_symlink() and reference.stat().st_size==SAMPLES*4 and reference.read_bytes()==p.stdout,"independent embedded source PCM reference mismatch")
    return {"sha256":hashlib.sha256(path.read_bytes()).hexdigest(),"videoFrames":FRAMES,"fps":30,
        "width":1280,"height":720,"progressive":True,"color":"bt709-limited-8bit",
        "audioSamples":SAMPLES if tone else 0,"audioChannels":2 if tone else 0,
        "sampleRate":48000 if tone else 0,"actualDecodedProfileVerified":True}


def check_apk(apk):
    require(apk.is_file() and not apk.is_symlink() and 0<apk.stat().st_size<=128<<20,"bounded synthetic qualification APK required")
    with tempfile.TemporaryDirectory(prefix="cut-ci-fixtures-") as d,zipfile.ZipFile(apk) as z:
        root=pathlib.Path(d)
        for name in NAMES:
            key="assets/"+name;require(z.namelist().count(key)==1,"missing or duplicate synthetic fixture member")
            info=z.getinfo(key);require(0<info.file_size<=MAX_FIXTURE,"synthetic compressed fixture exceeds budget")
            # No extraction paths from the APK are trusted; fixed output names.
            (root/name).write_bytes(z.read(info))
        key="assets/tone-reference.pcm";require(z.namelist().count(key)==1 and z.getinfo(key).file_size==SAMPLES*4,"missing or invalid PCM qualification reference")
        reference=root/"tone-reference.pcm";reference.write_bytes(z.read(key))
        return {"fixtures":{n:verify(root/n,n=="tone.mp4",reference if n=="tone.mp4" else None) for n in NAMES},"passed":True}


def main():
    p=argparse.ArgumentParser(description=__doc__);group=p.add_mutually_exclusive_group(required=True)
    group.add_argument("--qualification-apk",type=pathlib.Path);group.add_argument("--directory",type=pathlib.Path,help="explicit directory containing freshly generated synthetic fixtures for local parser verification")
    p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    data=check_apk(a.qualification_apk.absolute()) if a.qualification_apk else {"fixtures":{n:verify(a.directory/n,n=="tone.mp4",a.directory/"tone-reference.pcm" if n=="tone.mp4" else None) for n in NAMES},"passed":True}
    with a.out.open("x") as f:json.dump(data,f,sort_keys=True,indent=2);f.write("\n")
    print("Actual generated fixture metadata + every decoded video frame + tone sample count verified.")

if __name__=="__main__":
    try:main()
    except RuntimeError as e:sys.exit(str(e))
    except (OSError,ValueError,KeyError,subprocess.SubprocessError,zipfile.BadZipFile):sys.exit("Synthetic fixture independent validation failed.")
