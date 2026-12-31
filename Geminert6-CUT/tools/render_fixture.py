#!/usr/bin/env python3
"""Linux-side development verifier for synthetic CUT slates only.

This is NOT a shipping video exporter. It uses separately provisioned
FFmpeg/ffprobe executables (with libx264/AAC), Python stdlib, and bounded
new scratch paths. No media file from the user is accepted.
"""
import argparse
import array
import hashlib
import json
import math
import pathlib
import subprocess
import sys
import wave

W,H=320,180
COLORS=[(30,60,200),(60,180,70),(210,150,50)]
RANGES=[(15,105),(0,150),(30,150)]
LENGTHS=[120,150,180]
PULSE_FRAMES=[[1,45,110],[60],[5,60,120,155]]
RATE=48000
FPS=30
ROOT=pathlib.Path(__file__).resolve().parent.parent
FF=["ffmpeg","-hide_banner","-loglevel","error","-nostdin","-n"]
def run(args,**kw):
    return subprocess.run([str(x) for x in args],check=True,timeout=120,**kw)
def result(args):
    return subprocess.check_output([str(x) for x in args],timeout=120)
def digest(p):
    h=hashlib.sha256()
    with p.open("rb") as f:
        for x in iter(lambda:f.read(1<<20),b""): h.update(x)
    return h.hexdigest()
def frame(i,n):
    left,right=RANGES[i]
    bg=COLORS[i] if left<=n<right else ((255,0,230) if n<left else (255,10,0))
    block=bytearray(bytes(bg)*(W*H))
    # Burn the absolute original frame number into independent black/white
    # binary blocks. Every decoded frame, not only cut boundaries, is checked.
    for bit in range(8):
        color=255 if n&(1<<bit) else 0
        row=bytes((color,color,color))*16
        for y in range(8,24):
            x=(y*W+8+bit*20)*3
            block[x:x+48]=row
    return block
def make_source(out,i):
    n=LENGTHS[i];a=out/f"{chr(65+i)}.wav";v=out/f"{chr(65+i)}.mov"
    samples=array.array("h",[0])*(n*1600*2)
    for f in PULSE_FRAMES[i]:
        # Alignment clicks only, no music. 96 sample rectangular impulse,
        # same phase on both channels; each source carries distinct timings.
        for j in range(f*1600+200, f*1600+296):
            samples[j*2]=12000;samples[j*2+1]=-12000
    if sys.byteorder!="little":samples.byteswap()
    with wave.open(str(a),"wb") as wav:
        wav.setnchannels(2);wav.setsampwidth(2);wav.setframerate(RATE);wav.writeframes(samples.tobytes())
    args=FF+["-f","rawvideo","-pix_fmt","rgb24","-video_size",f"{W}x{H}","-framerate","30","-i","pipe:0","-i",str(a),"-map","0:v:0","-map","1:a:0","-vf","scale=out_color_matrix=bt709,setsar=1","-c:v","libx264","-preset","fast","-crf","12","-pix_fmt","yuv420p","-colorspace","bt709","-color_primaries","bt709","-color_trc","bt709","-x264-params","colorprim=bt709:transfer=bt709:colormatrix=bt709","-video_track_timescale","30000","-c:a","pcm_s16le","-map_metadata","-1","-movflags","+faststart+write_colr",str(v)]
    p=subprocess.Popen(args,stdin=subprocess.PIPE,stderr=subprocess.PIPE)
    try:
        for j in range(n):p.stdin.write(frame(i,j))
        p.stdin.close()
        err=p.stderr.read()
        if p.wait(timeout=120)!=0:raise RuntimeError(err.decode(errors="replace"))
    finally:
        if p.poll() is None:p.kill();p.wait()
    a.unlink()
    return v
def probe(p):return json.loads(result(["ffprobe","-v","error","-count_packets","-show_streams","-show_format","-of","json",p]))
def verify_original(p,i):
    a=probe(p)["streams"];assert len(a)==2
    v,s=a;assert v["codec_name"]=="h264" and v["width"]==320 and v["height"]==180
    assert v["color_space"]==v["color_transfer"]==v["color_primaries"]=="bt709"
    assert v["r_frame_rate"]==v["avg_frame_rate"]=="30/1" and v["time_base"]=="1/30000"
    assert int(v["start_pts"])==0 and int(v["duration_ts"])==1000*LENGTHS[i] and int(v["nb_read_packets"])==LENGTHS[i]
    assert s["codec_name"]=="pcm_s16le" and int(s["sample_rate"])==RATE and s["channels"]==2
    assert int(s["start_pts"])==0 and int(s["duration_ts"])==1600*LENGTHS[i]
    frames=json.loads(result(["ffprobe","-v","error","-select_streams","v:0","-show_frames","-show_entries","frame=best_effort_timestamp,interlaced_frame","-of","json",p]))["frames"]
    assert [int(f["best_effort_timestamp"]) for f in frames]==list(range(0,1000*LENGTHS[i],1000))
    assert all(f.get("interlaced_frame",0)==0 for f in frames)
def source_index(asset):return int(asset.split("-")[-1])-1
def render(plan,paths,dest):
    assert plan["frameRate"]=={"numerator":30,"denominator":1} and plan["sampleRate"]==RATE
    assert "voiceover" not in plan and plan["width"]==1280 and plan["height"]==720
    args=FF+["-filter_complex_threads","2"];filters=[];labels=[]
    for j,s in enumerate(plan["segments"]):
        n=s["outputEndFrame"]-s["outputFirstFrame"]
        m=s["outputEndSample"]-s["outputFirstSample"]
        assert s["sourceEndFrame"]-s["sourceFirstFrame"]==n and m==n*1600 and s["rotation"]==0
        args+=["-i",str(paths[source_index(s["assetId"])])]
        filters+=[f"[{j}:v:0]trim=start_frame={s['sourceFirstFrame']}:end_frame={s['sourceEndFrame']},setpts=PTS-STARTPTS,scale=1280:720:flags=neighbor,setsar=1[v{j}]"]
        audio=s.get("originalAudio")
        if audio:
            delay=audio["outputStartSample"]-s["outputFirstSample"]
            assert delay>=0
            gain=audio["gainMilliDb"]/1000
            filters+=[f"[{j}:a:0]atrim=start_sample={audio['sourceStartSample']}:end_sample={audio['sourceEndSample']},asetpts=PTS-STARTPTS,volume={gain}dB,adelay={delay}S:all=1,apad=whole_len={m},atrim=end_sample={m}[a{j}]"]
        else:filters+=[f"anullsrc=r=48000:cl=stereo,atrim=end_sample={m},asetpts=PTS-STARTPTS[a{j}]"]
        labels+=[f"[v{j}][a{j}]"]
    filters+=[f"{''.join(labels)}concat=n={len(labels)}:v=1:a=1[v][a]"]
    args+=["-filter_complex",";".join(filters),"-map","[v]","-map","[a]","-c:v","libx264","-preset","fast","-threads","2","-crf","16","-pix_fmt","yuv420p","-colorspace","bt709","-color_primaries","bt709","-color_trc","bt709","-x264-params","colorprim=bt709:transfer=bt709:colormatrix=bt709","-r","30","-c:a","aac","-b:a","160k","-ar","48000","-map_metadata","-1","-map_chapters","-1","-movflags","+faststart",str(dest)]
    run(args)
def verify_video(plan,dest,raw_stored):
    want=[]
    for s in plan["segments"]:
        i=source_index(s["assetId"]);want.extend((i,frame) for frame in range(s["sourceFirstFrame"],s["sourceEndFrame"]))
    opts=["-ignore_editlist","1"] if raw_stored else []
    p=subprocess.Popen(["ffmpeg","-hide_banner","-loglevel","error",*opts,"-i",str(dest),"-map","0:v:0","-vf","scale=320:180:flags=neighbor","-pix_fmt","rgb24","-fps_mode","passthrough","-f","rawvideo","pipe:1"],stdout=subprocess.PIPE,stderr=subprocess.PIPE)
    count=0
    try:
        for i,n in want:
            b=p.stdout.read(W*H*3);assert len(b)==W*H*3
            pos=(90*W+160)*3;color=b[pos:pos+3]
            assert all(abs(x-y)<=18 for x,y in zip(color,COLORS[i])),(raw_stored,count,color,COLORS[i])
            found=0
            for bit in range(8):
                off=(16*W+16+20*bit)*3;rgb=b[off:off+3]
                assert max(rgb)<=30 or min(rgb)>=225
                if min(rgb)>=225:found|=1<<bit
            assert found==n,(raw_stored,count,found,n);count+=1
        assert not p.stdout.read(1),"hidden or extra video sample"
        assert not p.stderr.read()
        assert p.wait(timeout=120)==0
    finally:
        if p.poll() is None:p.kill();p.wait()
    return count
def verify_audio(plan,dest,raw_stored=False):
    opts=["-ignore_editlist","1"] if raw_stored else []
    raw=result(["ffmpeg","-hide_banner","-loglevel","error",*opts,"-i",dest,"-map","0:a:0","-f","s16le","-ac","2","-ar","48000","pipe:1"])
    v=array.array("h");v.frombytes(raw)
    if sys.byteorder!="little":v.byteswap()
    assert len(v)%2==0 and abs(len(v)//2-plan["samples"])<=(2048 if raw_stored else 1024)
    expected=[]
    for s in plan["segments"]:
        a=s.get("originalAudio")
        if not a:continue
        for f in PULSE_FRAMES[source_index(s["assetId"])]:
            src=f*1600+200
            if a["sourceStartSample"]<=src<a["sourceEndSample"]:
                expected.append((a["outputStartSample"]+src-a["sourceStartSample"],12000*10**(a["gainMilliDb"]/20000)))
    groups=[]
    for i in range(len(v)//2):
        amp=abs(v[i*2])
        if amp<1800:continue
        if not groups or i-groups[-1][1]>1000:groups.append([i,i,i,amp])
        else:
            g=groups[-1];g[1]=i
            if amp>g[3]:g[2:]=[i,amp]
    assert len(groups)==len(expected),(groups,expected)
    errors=[];peaks=[]
    for g,(pos,amp) in zip(groups,expected):
        drift=abs(g[2]-pos);assert drift<=1600,(g,pos)
        assert 0.60*amp<g[3]<1.6*amp,(g,amp)
        errors.append(drift);peaks.append(g[3])
    return {"decodedAudioSamples":len(v)//2,"expectedPresentationSamples":plan["samples"],"pulseErrorsSamples":errors,"peakMagnitudes":peaks}
def verify(plan,dest):
    p=probe(dest);streams=p["streams"]
    assert len(streams)==2 and streams[0]["codec_name"]=="h264" and streams[1]["codec_name"]=="aac"
    assert streams[0]["width"]==1280 and streams[0]["height"]==720
    assert streams[0]["avg_frame_rate"]=="30/1" and int(streams[0]["nb_read_packets"])==plan["frames"]
    assert not streams[0].get("side_data_list"),"unexpected display transform"
    v=verify_video(plan,dest,False);stored=verify_video(plan,dest,True)
    return {"presentedVideoFrames":v,"storedVideoFramesIgnoringEditLists":stored,"videoBoundaries":[s["outputEndFrame"] for s in plan["segments"]],"sha256":digest(dest),**verify_audio(plan,dest),"storedAudioIgnoringEditLists":verify_audio(plan,dest,True)}
def main():
    ap=argparse.ArgumentParser(description=__doc__);ap.add_argument("cutctl",type=pathlib.Path);ap.add_argument("new_output",type=pathlib.Path);a=ap.parse_args()
    cli=a.cutctl.resolve(strict=True);out=a.new_output.resolve();out.mkdir(mode=0o700)
    paths=[make_source(out,i) for i in range(3)]
    for i,p in enumerate(paths):verify_original(p,i)
    original_hashes={p.name:digest(p) for p in paths}
    print("Generated and probed three synthetic originals",flush=True)
    doc=ROOT/"fixtures/12-second.json";plan=json.loads(result([cli,"plan",doc]));assert plan["frames"]==360 and plan["samples"]==576000
    baseline=out/"12-second.mp4";render(plan,paths,baseline);reports={"baseline":verify(plan,baseline)}
    print("Baseline: 360 decoded frames, both normal and without edit lists",flush=True)
    journal=out/"journal";run([cli,"init",journal,doc],stdout=subprocess.DEVNULL)
    clip_ids=[s["clipId"] for s in plan["segments"]];new_id="00000000-0000-4000-8000-000000000999"
    for args in [["trim",journal,clip_ids[0],"1/1","7/2"],["split",journal,clip_ids[2],"3/1",new_id],["reorder",journal,new_id,"1"],["audio",journal,clip_ids[0],"false","-6000"],["audio",journal,clip_ids[1],"true","0"],["undo",journal],["redo",journal]]:
        run([cli,*args],stdout=subprocess.DEVNULL)
    edited=out/"edited.json";edited.write_bytes(result([cli,"document",journal]))
    ed=json.loads(result([cli,"plan",edited]));assert ed["frames"]==345
    second=out/"edited.mp4";render(ed,paths,second);reports["edited"]=verify(ed,second)
    assert original_hashes=={p.name:digest(p) for p in paths}
    reports["originalSHA256"]=original_hashes
    reports["developmentEncoder"]=result(["ffmpeg","-version"]).decode().splitlines()[0]
    reports["scope"]="Linux fixture-only reference; source bytes unchanged; not a shipping exporter or native host certification"
    (out/"verification.json").write_text(json.dumps(reports,indent=2)+"\n")
    print(json.dumps(reports,indent=2))
if __name__=="__main__":main()
