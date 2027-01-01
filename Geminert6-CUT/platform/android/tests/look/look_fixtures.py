#!/usr/bin/env python3
"""Synthetic QA only: create/independently decode a frame-specific motion chart + distinct stereo.
No downloads, phone discovery, caller-supplied media, or external references."""
from pathlib import Path
import argparse, random, struct, subprocess, tempfile, zipfile

HERE=Path(__file__).resolve().parent
F=40
W,H=1280,720
N=W*H*3//2
CHART="look-source.mp4"
LUT="amber-print.cube"
AUDIO="look-audio.pcm"
RAW="look-plain.bin"
EXPECTED="look-expected.bin"
ALL=(CHART,LUT,AUDIO,RAW,EXPECTED)
MAX={CHART:16<<20,LUT:32768,AUDIO:256000,RAW:F*32*3,EXPECTED:F*32*3}
MOV=["-protocol_whitelist","file,pipe","-f","mov","-enable_drefs","0","-use_absolute_path","0"]
BASE=["ffmpeg","-v","error","-nostdin","-threads","2","-filter_threads","1"]
# Nonmusical channel-specific verification signals at different times and frequencies.
BEEPS=(r"aevalsrc=0.45*sin(2*PI*613*t)*between(t\,0.34\,0.52)+0.28*sin(2*PI*1133*t)*between(t\,1.16\,1.35)"
       r"|0.37*sin(2*PI*839*t)*between(t\,0.74\,0.94)+0.23*sin(2*PI*1451*t)*between(t\,1.46\,1.57):s=48000:d=3.2")

def need(value,message):
    if not value:raise RuntimeError(message)
def new(path,data):
    with path.open("xb") as f:f.write(data)
def fixture(w,editable_calibration=False):
    rng=random.Random(193759)
    # Preserve the original qualified 100%-look chart exactly. The editable
    # oracle additionally needs stable, high-separation RGB patches between
    # 0/50/100%. The old test had just two marginal >12-code differences
    # on several frames; four chroma-rich controls provide independent
    # redundant separation without changing the guest tolerance.
    cal=([(128,0,192),(120,0,184),(144,0,192),(128,8,184),(0,0,0),(255,255,255),(116,117,117),(78,165,187)]
         if editable_calibration else [(238,32,21),(23,231,43),(25,38,226),(116,117,117),(0,0,0),(255,255,255),(218,123,39),(78,165,187)])
    pixels=bytearray()
    for _ in range(96):
        for c in cal+[(rng.randrange(16,240),rng.randrange(16,240),rng.randrange(16,240)) for _ in range(24)]:
            pixels.extend(c)
    subprocess.run([*BASE,"-f","rawvideo","-pixel_format","rgb24","-video_size","8x4","-framerate","30","-i","pipe:0",
        "-f","lavfi","-i",BEEPS,"-map","0:v:0","-map","1:a:0","-t","3.2","-vf","scale=1280:720:flags=neighbor:out_color_matrix=bt709:out_range=tv,format=yuv420p,setsar=1",
        "-c:v","libx264","-profile:v","baseline","-g","30","-bf","0","-crf","18","-threads","2",
        "-colorspace","bt709","-color_primaries","bt709","-color_trc","bt709","-color_range","tv",
        "-x264-params","colorprim=bt709:transfer=bt709:colormatrix=bt709:fullrange=off",
        "-movflags","+write_colr","-video_track_timescale","90000","-c:a","aac","-ar","48000","-ac","2","-b:a","160k",CHART],
        input=bytes(pixels),cwd=w,timeout=60,check=True)

def renderargs(look,filename="amber-print.cube"):
    need(filename in ("amber-print.cube","amber-half.cube"),"fixed oracle filenames only")
    vf="trim=start_frame=8:end_frame=48,setpts=PTS-STARTPTS"
    if look:
        vf+=",scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=gbrp,lut1d=file="+filename+":interp=linear,scale=in_range=pc:out_color_matrix=bt709:out_range=tv"
    return [*BASE,*MOV,"-i",CHART,"-map","0:v:0","-an","-vf",vf+",format=yuv420p","-fps_mode","passthrough","-threads","1","-f","rawvideo","pipe:1"]

def sample(frame):
    result=bytearray()
    for y in range(4):
        for x in range(8):
            for plane in range(3):
                d=1 if plane==0 else 2; pw=W//d; off=(0,W*H,W*H*5//4)[plane]
                row=(90+y*180)//d;col=(80+x*160)//d
                a=sum(frame[off+(row+j)*pw+col+i] for j in (-2,-1,0,1) for i in (-2,-1,0,1))
                result.append((a+8)//16)
    return bytes(result)
def reference(w,look,filename="amber-print.cube"):
    # stdout bounded by exact 40 frames; process each before reading another.
    sig=bytearray()
    with subprocess.Popen(renderargs(look,filename),stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,cwd=w) as p:
        try:
            for _ in range(F):
                raw=p.stdout.read(N);need(len(raw)==N,"incomplete independent 720p frame")
                sig+=sample(raw)
            need(not p.stdout.read(1),"extraneous independent video frame")
            need(p.wait(timeout=45)==0,"independent video decoder failed")
        finally:
            if p.poll() is None:p.kill();p.wait()
    return bytes(sig)

def audio(w):
    args=[*BASE,*MOV,"-i",CHART,"-map","0:a:0","-vn","-ar","48000","-ac","2","-c:a","pcm_s16le","-f","s16le","pipe:1"]
    full=subprocess.run(args,cwd=w,stdout=subprocess.PIPE,stdin=subprocess.DEVNULL,timeout=45,check=True).stdout
    need(len(full)==153600*4,"unbounded or incomplete stereo presentation")
    a=full[12800*4:76800*4]
    pairs=list(struct.iter_unpack("<hh",a))
    need(len(pairs)==64000 and max(abs(l) for l,_ in pairs)>4000 and max(abs(r) for _,r in pairs)>4000,"muted or incomplete stereo reference")
    need(sum(abs(l-r) for l,r in pairs)>15_000_000,"swapped channels could be indistinguishable")
    return a

def discriminate(ungraded,graded):
    need(len(ungraded)==len(graded)==F*96,"wrong reference dimensions")
    least=255
    for f in range(F):
        a=graded[f*96:(f+1)*96]
        for b in [ungraded[f*96:(f+1)*96]]+[graded[k*96:(k+1)*96] for k in range(F) if k!=f]:
            diff=sum(abs(i-j) for i,j in zip(a,b))/96
            least=min(least,diff)
            need(diff>8,"chart fails to separate a no-op grade or misplaced frame")
    return least
def extract(apk,w):
    need(apk.is_file() and not apk.is_symlink() and apk.stat().st_size<=128<<20,"bounded APK required")
    with zipfile.ZipFile(apk) as z:
        for n in ALL:
            key="assets/"+n; need(z.namelist().count(key)==1,"missing or duplicate QA fixture")
            info=z.getinfo(key);need(0<info.file_size<=MAX[n],"fixture cap")
            new(w/n,z.read(info))
def verify(w):
    need((w/LUT).read_bytes()==(HERE/LUT).read_bytes(),"unknown fixture grade")
    a=reference(w,False);b=reference(w,True);c=audio(w)
    need(a==(w/RAW).read_bytes() and b==(w/EXPECTED).read_bytes() and c==(w/AUDIO).read_bytes(),"embedded refs disagree with independently decoded AV")
    d=discriminate(a,b)
    print(f"40 independently decoded graded frame charts; 32 RGB-patch locations per frame; all timeline permutations/no-op apart by mean >{int(d)} code units. 64000 stereo pairs.")

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("mode",choices=("generate","verify","apk"));p.add_argument("path",type=Path);p.add_argument("--editable-calibration",action="store_true");o=p.parse_args()
    need(not o.editable_calibration or o.mode=="generate","editable geometry only on explicit generation")
    w=o.path.resolve()
    if o.mode=="generate":
        need(w.is_dir() and not any((w/n).exists() for n in ALL),"need fresh private fixture outputs")
        new(w/LUT,(HERE/LUT).read_bytes());fixture(w,o.editable_calibration);a=reference(w,False);b=reference(w,True)
        discriminate(a,b);new(w/RAW,a);new(w/EXPECTED,b);new(w/AUDIO,audio(w))
    elif o.mode=="verify":verify(w)
    else:
        with tempfile.TemporaryDirectory() as t:
            dest=Path(t);extract(w,dest);verify(dest)

if __name__=="__main__":main()
