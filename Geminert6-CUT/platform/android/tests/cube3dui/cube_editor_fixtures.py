"""Only the explicit rejected LUT documents for the separate 3D editor QA mode."""
from pathlib import Path
import argparse,sys,zipfile
HERE=Path(__file__).resolve().parent;sys.path.insert(0,str(HERE.parent/"cube3d"))
from cube_fixtures import cube
INVALID={
    "unsupported-1d.cube":b"LUT_1D_SIZE 2\n0 0 0\n1 1 1\n",
    "unsupported-domain.cube":cube(100).replace(b"DOMAIN_MIN 0 0 0",b"DOMAIN_MIN 0 1e-99 0"),
}
def main():
    p=argparse.ArgumentParser();p.add_argument("mode",choices=("generate","apk"));p.add_argument("path",type=Path);a=p.parse_args()
    if INVALID["unsupported-domain.cube"]==cube(100):raise ValueError("unaltered invalid-domain fixture")
    if a.mode=="generate":
        for n,data in INVALID.items():
            with (a.path/n).open("xb") as f:f.write(data)
    else:
        if not a.path.is_file() or a.path.is_symlink() or a.path.stat().st_size>128<<20:raise ValueError("bounded QA APK required")
        with zipfile.ZipFile(a.path) as z:
            for n,data in INVALID.items():
                k="assets/"+n
                if z.namelist().count(k)!=1 or z.getinfo(k).file_size!=len(data) or z.read(k)!=data:raise ValueError("unexpected rejected-LUT fixture")
        print("Exact unsupported 1D and nonunit-domain fixture identities verified.")
if __name__=="__main__":main()
