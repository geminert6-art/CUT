#!/usr/bin/env python3
"""Independently decode the fixed original synthetic high-profile fixture pair."""
from __future__ import annotations
import argparse
import hashlib
import json
import pathlib
import re
import subprocess
import sys
import tempfile
import zipfile

from verify_fixture_media import MOV, local_json, require, verify as verify_baseline

FIXTURES={"silent.mp4":(1280,720,30,96,90000,3000),"high-uhd240.mp4":(3840,2160,240,24,240000,1000)}
MAX_FIXTURE=16<<20

def verify_uhd(path):
    p=local_json(["ffprobe","-v","error","-show_streams","-of","json",*MOV,"-i",str(path)])
    rows=p.get("streams",[])
    require(len(rows)==1,"UHD fixture is not video-only")
    v=rows[0]
    fields={"codec_type":"video","codec_name":"h264","width":3840,"height":2160,
       "pix_fmt":"yuv420p","sample_aspect_ratio":"1:1","r_frame_rate":"240/1","avg_frame_rate":"240/1",
       "time_base":"1/240000","start_pts":0,"duration_ts":24000,"color_space":"bt709","color_primaries":"bt709",
       "color_transfer":"bt709","color_range":"tv","field_order":"progressive"}
    require(all(v.get(k)==x for k,x in fields.items()),"UHD fixture metadata differs")
    require(all(d.get("rotation",0)==0 for d in v.get("side_data_list",[])),"UHD rotation differs")
    p=local_json(["ffprobe","-v","error","-threads","2","-select_streams","v:0","-show_frames","-show_entries","frame=best_effort_timestamp,interlaced_frame","-of","json",*MOV,"-i",str(path)])
    frames=p.get("frames",[])
    require(len(frames)==24 and all(f.get("best_effort_timestamp")==i*1000 and f.get("interlaced_frame")==0 for i,f in enumerate(frames)),"UHD decoded frame count/grid differs")

def motion(path,count):
    p=subprocess.run(["ffmpeg","-v","error","-nostdin","-threads","2",*MOV,"-i",str(path),"-map","0:v:0","-an","-c:v","rawvideo","-f","framemd5","pipe:1"],
        stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,timeout=60,check=False)
    require(p.returncode==0 and 0<len(p.stdout)<=65536,"actual fixture motion decode failed")
    lines=[line.strip() for line in p.stdout.decode("ascii").splitlines() if line.strip() and not line.startswith("#")]
    require(len(lines)==count,"actual fixture motion frame count differs")
    hashes=[]
    for line in lines:
        fields=[x.strip() for x in line.split(",")]
        require(len(fields)==6 and re.fullmatch(r"[a-f0-9]{32}",fields[5]) is not None,"invalid actual decoded motion evidence")
        hashes.append(fields[5])
    unique=len(set(hashes));require(unique==count,"synthetic fixture contains a repeated decoded image")
    return unique

def temporal_marker(path):
    # The UHD fixture has a deliberate high-contrast parity marker occupying
    # an entire quadrant. Decode the actual pixels independently and refuse
    # missing, repeated or swapped adjacent visual markers.
    p=subprocess.run(["ffmpeg","-v","error","-nostdin","-threads","2",*MOV,"-i",str(path),
         "-map","0:v:0","-an","-filter_threads","1","-vf","crop=1920:1080:0:0,signalstats,metadata=print:file=-","-f","null","-"],
         stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,timeout=60,check=False)
    require(p.returncode==0 and 0<len(p.stdout)<=65536,"UHD temporal marker decode failed")
    values=re.findall(rb"^lavfi\.signalstats\.YAVG=([0-9]+(?:\.[0-9]+)?)$",p.stdout,re.M)
    require(len(values)==24 and all((float(v)<=32 if i%2==0 else float(v)>=200) for i,v in enumerate(values)),
            "UHD temporal marker order or contrast differs")
    return True


def verify_file(path,name):
    w,h,fps,n,tb,step=FIXTURES[name]
    require(path.is_file() and not path.is_symlink() and 0<path.stat().st_size<=MAX_FIXTURE,"bounded regular high-profile synthetic fixture required")
    if name=="silent.mp4":verify_baseline(path,False)
    else:verify_uhd(path)
    distinct=motion(path,n)
    marker=temporal_marker(path) if name=="high-uhd240.mp4" else None
    return {"sha256":hashlib.sha256(path.read_bytes()).hexdigest(),"width":w,"height":h,"fps":fps,"frames":n,
            "timeBaseDenominator":tb,"frameStep":step,"distinctFrames":distinct,"videoOnly":True,
            "color":"bt709-limited-8bit","temporalMarkerVerified":marker,"actualDecodedProfileVerified":True}

def check_apk(apk):
    require(apk.is_file() and not apk.is_symlink() and 0<apk.stat().st_size<=128<<20,"bounded qualification APK required")
    with tempfile.TemporaryDirectory(prefix="cut-high-fixtures-") as d,zipfile.ZipFile(apk) as z:
        root=pathlib.Path(d)
        for name in FIXTURES:
            key="assets/"+name
            require(z.namelist().count(key)==1 and 0<z.getinfo(key).file_size<=MAX_FIXTURE,"required high fixture missing or oversized")
            (root/name).write_bytes(z.read(key))
        return {"fixtures":{n:verify_file(root/n,n) for n in FIXTURES},"passed":True}

def main():
    p=argparse.ArgumentParser(description=__doc__)
    g=p.add_mutually_exclusive_group(required=True);g.add_argument("--qualification-apk",type=pathlib.Path);g.add_argument("--directory",type=pathlib.Path)
    p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    data=check_apk(a.qualification_apk.absolute()) if a.qualification_apk else {"fixtures":{n:verify_file(a.directory/n,n) for n in FIXTURES},"passed":True}
    with a.out.open("x") as f:json.dump(data,f,sort_keys=True,indent=2);f.write("\n")
    print("Independent synthetic high-profile clocks, video-only profile and motion hashes passed.")
if __name__=="__main__":
    try:main()
    except (OSError,ValueError,KeyError,RuntimeError,UnicodeError,subprocess.SubprocessError,zipfile.BadZipFile):sys.exit("Independent high-profile fixture verification failed.")
