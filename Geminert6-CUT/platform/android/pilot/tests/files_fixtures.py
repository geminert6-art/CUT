"""Original synthetic documents and independent FFmpeg result oracle.
No external media, arbitrary provider, user storage, or network input.
"""
import argparse,hashlib,json,math,pathlib,struct,subprocess,sys
from fractions import Fraction
HERE=pathlib.Path(__file__).resolve().parent
ANDROID=HERE.parents[1]
CUT=HERE.parents[3]
sys.path[:0]=[str(ANDROID/"tests/look"),str(ANDROID/"tests/lookui"),str(ANDROID/"tests/cube3d"),str(CUT/"qa/android/ci")]
import look_fixtures as f
import look_edit_fixtures as e
import cube_fixtures as c
from verify_fixture_media import verify,local_json
DOCS=("look-source.mp4","amber-print.cube","crossmix.cube","bad-domain.cube")
OUTPUTS={"cut-pilot-1d-half.mp4":("1D",50),"cut-pilot-1d-full.mp4":("1D",100),"cut-pilot-3d-half.mp4":("3D",50),"cut-pilot-3d-full.mp4":("3D",100)}
BAD=b"DOMAIN_MAX 1 .99999999999999999999999 1\nLUT_1D_SIZE 2\n0 0 0\n1 1 1\n"
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def bounded(p,size):
    f.need(p.is_file() and not p.is_symlink() and 0<p.stat().st_size<=size,"bounded owned document required")
def references(w):
    f.need((w/f.LUT).read_bytes()==(f.HERE/f.LUT).read_bytes(),"fixed 1D synthetic LUT")
    f.need((w/c.CUBE).read_bytes()==c.cube(100) and (w/DOCS[3]).read_bytes()==BAD,"fixed 3D/invalid synthetic LUT")
    zero=f.reference(w,False);one=f.reference(w,True);half=e.half(w)
    # Same exact original for both engines. Temporary second known name is
    # needed by the previously reviewed independent 3D FFmpeg oracle.
    link=w/c.SOURCE;f.new(link,(w/f.CHART).read_bytes())
    try:cube=c.references(w);c.discriminate(cube)
    finally:link.unlink()
    f.need(zero==cube[c.ZERO] and f.audio(w)==cube[c.AUDIO],"same exact source/PCM reference")
    f.discriminate(zero,one)
    refs={("1D",50):half,("1D",100):one,("3D",50):cube[c.HALF],("3D",100):cube[c.FULL]}
    # Every exact frame must reject bypass and the other strength, and
    # wrong-time samples. Check same set of actual 96 swatch components.
    for (kind,strength),v in refs.items():
        for j in range(40):
            a=v[j*96:(j+1)*96]
            alternatives=[zero[j*96:(j+1)*96]]+[r[j*96:(j+1)*96] for key,r in refs.items() if key!=(kind,strength)]
            alternatives += [v[k*96:(k+1)*96] for k in range(40) if k!=j]
            f.need(all(sum(abs(x-y)>12 for x,y in zip(a,b))>=2 for b in alternatives),"ambiguous independent color oracle")
    return refs,cube[c.AUDIO],zero
def generate(w,out):
    f.need(w.is_dir() and not any(w.iterdir()),"fresh synthetic fixture directory")
    f.fixture(w,editable_calibration=True)
    f.new(w/f.LUT,(f.HERE/f.LUT).read_bytes())
    f.new(w/c.CUBE,c.cube(100));f.new(w/DOCS[3],BAD)
    profile=verify(w/f.CHART,True)
    refs,audio,_=references(w)
    f.need(len(refs)==4 and len(audio)==64000*4,"independent exact reference count")
    with out.open("x") as x:json.dump({"passed":True,"documents":{n:digest(w/n) for n in DOCS},"sourceProfile":profile,"referenceCount":4,"framesPerReference":40,"componentsPerReference":3840,"stereoPairs":64000},x,sort_keys=True)
def actual_frames(path,v):
    p=local_json(["ffprobe","-v","error","-threads","2","-select_streams","v:0","-show_frames","-show_entries","frame=best_effort_timestamp,interlaced_frame","-of","json",*f.MOV,"-i",str(path)])
    frames=p.get("frames",[])
    t=Fraction(v["time_base"])
    f.need(t>0 and t<=Fraction(1,90000) and len(frames)==40,"exact 40-frame video timebase")
    for i,frame in enumerate(frames):
        stamp=frame.get("best_effort_timestamp")
        f.need(type(stamp) is int and frame.get("interlaced_frame")==0 and abs(stamp*t-Fraction(i,30))<=t,"frame ordinal/clock mismatch")
    f.need(v.get("start_pts")==0 and type(v.get("duration_ts")) is int and abs(v["duration_ts"]*t-Fraction(40,30))<=t,"video presentation duration mismatch")
def colors(path):
    args=[*f.BASE,*f.MOV,"-i",str(path),"-map","0:v:0","-an","-vf","format=yuv420p","-fps_mode","passthrough","-threads","1","-f","rawvideo","pipe:1"]
    sig=bytearray()
    with subprocess.Popen(args,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL) as p:
        try:
            for _ in range(40):
                raw=p.stdout.read(f.N);f.need(len(raw)==f.N,"incomplete readback frame");sig+=f.sample(raw)
            f.need(not p.stdout.read(1) and p.wait(timeout=45)==0,"extra decoded picture")
        finally:
            if p.poll() is None:p.kill();p.wait()
    return bytes(sig)
def matches(ref,got):
    if len(ref)!=3840 or len(got)!=3840:return False
    for j in range(40):
        for plane in range(3):
            d=[abs(ref[i]-got[i]) for i in range(j*96+plane,(j+1)*96,3)]
            if max(d)>6 or sum(d)>80:return False
    return True
def pcm(path,a,expected):
    f.need(a.get("codec_name")=="aac" and a.get("sample_rate")=="48000" and a.get("channels")==2 and Fraction(a["time_base"])*48000==1 and a.get("start_pts")==0 and a.get("duration_ts")==64000,"exact 64000 stereo presentation pairs")
    args=[*f.BASE,*f.MOV,"-i",str(path),"-map","0:a:0","-vn","-ar","48000","-ac","2","-c:a","pcm_s16le","-f","s16le","pipe:1"]
    # Independent FFmpeg may expose at most one final AAC frame's terminal
    # padding after the exact MP4 presentation edit, never align by search.
    cap=(64000+1023)*4
    with subprocess.Popen(args,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL) as p:
        try:
            data=p.stdout.read(cap+1);f.need(64000*4<=len(data)<=cap and len(data)%4==0,"bounded actual PCM readback")
            f.need(not p.stdout.read(1) and p.wait(timeout=45)==0,"unexpected extra audio")
        finally:
            if p.poll() is None:p.kill();p.wait()
    if len(data)>64000*4:
        f.need(all(abs(v[0])<=1000 for v in struct.iter_unpack("<h",data[64000*4:])),"non-silent trailing padding")
    src=list(struct.iter_unpack("<hh",expected));got=list(struct.iter_unpack("<hh",data[:64000*4]))
    for off in range(0,64000,2048):
        x=src[off:off+2048];y=got[off:off+2048]
        for ch in (0,1):
            r=math.sqrt(sum(a[ch]**2 for a in x)/len(x))
            err=math.sqrt(sum((a[ch]-b[ch])**2 for a,b in zip(x,y))/len(x))
            f.need(err<=max(220,r*.4),"independent aligned stereo drift")
    return len(got)
def readback(path,expected,wrong_references,zero,audio):
    bounded(path,16<<20)
    streams=local_json(["ffprobe","-v","error","-show_streams","-of","json",*f.MOV,"-i",str(path)]).get("streams",[])
    f.need(len(streams)==2 and {v.get("codec_type") for v in streams}=={"video","audio"},"exact paired stream layout")
    v=next(s for s in streams if s["codec_type"]=="video");a=next(s for s in streams if s["codec_type"]=="audio")
    f.need(v.get("codec_name")=="h264" and v.get("width")==1280 and v.get("height")==720 and v.get("pix_fmt")=="yuv420p"
      and v.get("color_space")=="bt709" and v.get("color_primaries")=="bt709" and v.get("color_transfer")=="bt709" and v.get("color_range")=="tv","qualified 720p SDR profile")
    f.need(all(x.get("rotation",0)==0 for x in v.get("side_data_list",[])),"unexpected rotated readback")
    actual_frames(path,v);got=colors(path)
    f.need(matches(expected,got) and all(not matches(wrong,got) for wrong in wrong_references) and not matches(zero,got),"wrong kind/strength color readback")
    shifted=bytearray(expected);shifted[:96]=shifted[96:192];f.need(not matches(shifted,got),"wrong frame accepted")
    pairs=pcm(path,a,audio)
    return {"sha256":digest(path),"frames":40,"components":len(got),"stereoPairs":pairs,"channels":2,"exactClock":True,"wrongStrengthAndOrdinalRejected":True}
def results(w,read,fixture_report,out):
    report=json.loads(fixture_report.read_text())
    f.need(report.get("passed") is True and set(report.get("documents",{}))==set(DOCS),"qualified fixture identity")
    for n in DOCS:
        bounded(w/n,16<<20);bounded(read/n,16<<20)
        f.need(digest(w/n)==report["documents"][n]==digest(read/n),"original synthetic media or LUT changed")
    refs,audio,zero=references(w)
    rows={}
    for member,(kind,strength) in OUTPUTS.items():
        rows[member]=readback(read/member,refs[(kind,strength)],[r for key,r in refs.items() if key!=(kind,strength)],zero,audio)
        rows[member].update(kind=kind,strength=strength)
    f.need(len({r["sha256"] for r in rows.values()})==4,"duplicate actual edited output")
    with out.open("x") as dst:json.dump({"passed":True,"sourceDocumentsUnchanged":True,"outputs":rows},dst,sort_keys=True)
def main():
    p=argparse.ArgumentParser();p.add_argument("mode",choices=("generate","results"));p.add_argument("--fixtures",type=pathlib.Path,required=True)
    p.add_argument("--readback",type=pathlib.Path);p.add_argument("--fixture-report",type=pathlib.Path);p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    if a.mode=="generate":generate(a.fixtures,a.out)
    else:results(a.fixtures,a.readback,a.fixture_report,a.out)
if __name__=="__main__":main()
