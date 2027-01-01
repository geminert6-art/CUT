#!/usr/bin/env python3
"""Original synthetic paired chart and independently interpolated RGB 3D LUT oracles."""
from pathlib import Path
from decimal import Decimal as D
import argparse,struct,subprocess,sys,tempfile,zipfile
HERE=Path(__file__).resolve().parent;sys.path.insert(0,str(HERE.parent/"look"))
import look_fixtures as f
SOURCE="cube-source.mp4";CUBE="crossmix.cube";AUDIO="cube-audio.pcm"
ZERO="cube-zero.bin";HALF="cube-half.bin";FULL="cube-full.bin"
NAMES=(SOURCE,CUBE,AUDIO,ZERO,HALF,FULL)
LIMIT={SOURCE:16<<20,CUBE:512<<10,AUDIO:256000,ZERO:3840,HALF:3840,FULL:3840}

def cube(strength):
    """Original analytic, nonseparable cross-channel look sampled red-fastest.
    Independent Decimal controls; not generated from the Java implementation."""
    if strength not in (50,100):raise ValueError("fixed oracle strength")
    q=D(strength)/100;rows=[]
    for bi in range(5):
        b=D(bi)/4
        for gi in range(5):
            g=D(gi)/4
            for ri in range(5):
                r=D(ri)/4
                values=(D('.06')+D('.38')*r+D('.17')*g+D('.27')*r*(1-b)+D('.10')*g*b,
                        D('.05')+D('.22')*r+D('.43')*g+D('.20')*g*(1-r)+D('.09')*r*b,
                        D('.10')+D('.18')*(1-r)+D('.38')*b+D('.24')*g*b+D('.08')*r*g)
                mixed=tuple((1-q)*v+q*m for v,m in zip((r,g,b),values))
                if not all(0<=x<=1 for x in mixed):raise ValueError("oracle cube domain")
                rows.append(" ".join(str(x) for x in mixed))
    return ("TITLE \"Crossmix "+str(strength)+"\"\nLUT_3D_SIZE 5\nDOMAIN_MIN 0 0 0\nDOMAIN_MAX 1 1 1\n"+"\n".join(rows)+"\n").encode("ascii")

def signature(w,strength):
    vf="trim=start_frame=8:end_frame=48,setpts=PTS-STARTPTS"
    if strength not in (0,50,100):raise ValueError("fixed strength")
    if strength:
        name=CUBE if strength==100 else "crossmix-half.cube"
        vf+=",scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=gbrp,lut3d=file="+name+":interp=trilinear,scale=in_range=pc:out_color_matrix=bt709:out_range=tv"
    args=[*f.BASE,*f.MOV,"-i",SOURCE,"-map","0:v:0","-an","-vf",vf+",format=yuv420p","-fps_mode","passthrough","-threads","1","-f","rawvideo","pipe:1"]
    out=bytearray()
    with subprocess.Popen(args,cwd=w,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE) as p:
        try:
            for _ in range(40):
                raw=p.stdout.read(f.N);f.need(len(raw)==f.N,"incomplete decoded chart");out+=f.sample(raw)
            f.need(not p.stdout.read(1) and p.wait(timeout=45)==0,"unexpected independent video output")
        finally:
            if p.poll() is None:p.kill();p.wait()
    return bytes(out)

def audio(w):
    args=[*f.BASE,*f.MOV,"-i",SOURCE,"-map","0:a:0","-vn","-ar","48000","-ac","2","-c:a","pcm_s16le","-f","s16le","pipe:1"]
    data=subprocess.run(args,cwd=w,stdout=subprocess.PIPE,stdin=subprocess.DEVNULL,timeout=45,check=True).stdout
    f.need(len(data)==153600*4,"exact paired PCM grid")
    audio=data[12800*4:76800*4]
    pairs=list(struct.iter_unpack("<hh",audio))
    f.need(len(pairs)==64000 and max(abs(a) for a,_ in pairs)>4000 and max(abs(b) for _,b in pairs)>4000 and sum(abs(a-b) for a,b in pairs)>15_000_000,"asymmetric nonperiodic stereo proof")
    return audio

def references(w):
    f.need((w/CUBE).read_bytes()==cube(100),"unexpected original 3D cube")
    half=w/"crossmix-half.cube";f.new(half,cube(50))
    try:return {ZERO:signature(w,0),HALF:signature(w,50),FULL:signature(w,100),AUDIO:audio(w)}
    finally:half.unlink()
def discriminate(ref):
    for j in range(40):
        k=slice(j*96,(j+1)*96)
        for a,b in ((ZERO,HALF),(ZERO,FULL),(HALF,FULL)):
            f.need(sum(abs(x-y)>12 for x,y in zip(ref[a][k],ref[b][k]))>=2,"wrong strength indistinguishable on a frame")
        for n in (HALF,FULL):
            for other in range(40):
                if other==j:continue
                t=slice(96*other,96*(other+1))
                f.need(sum(abs(x-y)>12 for x,y in zip(ref[n][k],ref[n][t]))>=2,"wrong timestamp indistinguishable on a frame")
def generate(w):
    f.need(w.is_dir() and not any((w/name).exists() for name in NAMES) and not (w/f.CHART).exists(),"new synthetic fixture set required")
    f.fixture(w);(w/f.CHART).rename(w/SOURCE)
    f.new(w/CUBE,cube(100));ref=references(w);discriminate(ref)
    for n,data in ref.items():f.new(w/n,data)
def verify(w):
    ref=references(w);discriminate(ref)
    for n,data in ref.items():f.need((w/n).read_bytes()==data,"embedded independent 3D color/audio reference mismatch")
    print("Three independent strength references: 40 exact selected frame charts x 32 patch locations x 3 channels; 64000 aligned stereo pairs; wrong-strength and wrong-timestamp controls distinct.")
def extract(apk,w):
    f.need(apk.is_file() and not apk.is_symlink() and apk.stat().st_size<=128<<20,"bounded test APK")
    with zipfile.ZipFile(apk) as z:
        for n in NAMES:
            key="assets/"+n;f.need(z.namelist().count(key)==1,"missing/duplicate test asset")
            size=z.getinfo(key).file_size
            f.need((0<size<=LIMIT[n]) if n in (SOURCE,CUBE) else size==LIMIT[n],"bounded isolated 3D asset")
            f.new(w/n,z.read(key))
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("mode",choices=("generate","verify","apk"));p.add_argument("path",type=Path);o=p.parse_args();w=o.path.resolve()
    if o.mode=="generate":generate(w)
    elif o.mode=="verify":verify(w)
    else:
        with tempfile.TemporaryDirectory() as t:
            d=Path(t);extract(w,d);verify(d)
if __name__=="__main__":main()
