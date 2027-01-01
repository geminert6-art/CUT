#!/usr/bin/env python3
"""Independent 50% RGB curve oracle for the existing bounded synthetic motion-chart source."""
import argparse,pathlib,sys,tempfile,zipfile
from decimal import Decimal
HERE=pathlib.Path(__file__).resolve().parent;sys.path.insert(0,str(HERE.parent/"look"))
import look_fixtures as f
HALF="look-half.bin";INVALID="unsupported-3d.cube"
INVALID_BYTES=b"LUT_3D_SIZE 2\n0 0 0\n1 1 1\n"
def half(w):
    # Independently mix identity with the fixed controls using Decimal, not
    # the Java 8-bit table. FFmpeg then performs the linear interpolation.
    cube=(w/f.LUT).read_text().splitlines()
    f.need((w/f.LUT).read_bytes()==(f.HERE/f.LUT).read_bytes(),"unexpected fixed test look")
    rows=[[Decimal(a) for a in ln.split()]for ln in cube if len(ln.split())==3 and ln[0].isdigit()]
    f.need(len(rows)==5,"fixed curve controls")
    text="LUT_1D_SIZE 5\n"+"".join(" ".join(str((Decimal(i)/4+a)/2) for a in row)+"\n" for i,row in enumerate(rows))
    path=w/"amber-half.cube"
    f.new(path,text.encode("ascii"))
    try:return f.reference(w,True,path.name)
    finally:path.unlink()
def verify(w):
    f.verify(w);b=half(w);f.need(b==(w/HALF).read_bytes() and (w/INVALID).read_bytes()==INVALID_BYTES,"independent half look mismatch")
    zero=(w/f.RAW).read_bytes();full=(w/f.EXPECTED).read_bytes()
    for j in range(f.F):
        lo=j*96;hi=lo+96
        for wrong in (zero[lo:hi],full[lo:hi]):
            # Entire mean can be small for low-strength color grading;
            # require specific patch components to exceed the guest tolerance.
            f.need(sum(abs(a-b)>12 for a,b in zip(b[lo:hi],wrong))>=2,"half chart could be confused with bypass or full strength")
    print("Independent half-strength 40-frame color chart distinguishes bypass, 50% and full strength on every frame.")
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("mode",choices=("generate","apk"));p.add_argument("path",type=pathlib.Path);a=p.parse_args()
    src=a.path.resolve()
    if a.mode=="generate":
        f.new(src/HALF,half(src));f.new(src/INVALID,INVALID_BYTES);verify(src)
    else:
        with tempfile.TemporaryDirectory() as d:
            w=pathlib.Path(d);f.extract(src,w)
            with zipfile.ZipFile(src) as z:
                for n,size in ((HALF,3840),(INVALID,len(INVALID_BYTES))):
                    key="assets/"+n;f.need(z.namelist().count(key)==1 and z.getinfo(key).file_size==size,"editable fixture size");f.new(w/n,z.read(key))
            verify(w)
if __name__=="__main__":main()
