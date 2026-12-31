#!/usr/bin/env python3
"""Read-only byte/path/mode manifest of the explicit reviewed source tree."""
from __future__ import annotations
import argparse
import hashlib
import json
import pathlib
import stat


def build(root):
    rows=[]
    for prefix in ("Geminert6-CUT","Geminert6-Suite-Format"):
        base=root/prefix
        if not base.is_dir() or base.is_symlink():raise ValueError("expected ordinary sibling source directory")
        for p in sorted(base.rglob("*")):
            s=p.lstat()
            if stat.S_ISDIR(s.st_mode):continue
            if not stat.S_ISREG(s.st_mode):raise ValueError("source member must be ordinary regular file")
            # Source tree, not .toolchain, APK output, or a generated private store.
            rel=p.relative_to(root).as_posix()
            h=hashlib.sha256()
            with p.open("rb") as f:
                for b in iter(lambda:f.read(1<<20),b""):h.update(b)
            rows.append({"path":rel,"size":s.st_size,"mode":stat.S_IMODE(s.st_mode),"sha256":h.hexdigest()})
    if not rows:raise ValueError("empty source tree")
    rows.sort(key=lambda r:r["path"])
    canonical=json.dumps(rows,sort_keys=True,separators=(",",":")).encode()
    return {"fileCount":len(rows),"manifestSha256":hashlib.sha256(canonical).hexdigest(),"files":rows}


def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--tree",type=pathlib.Path,required=True);p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    v=build(a.tree.resolve())
    with a.out.open("x") as f:json.dump(v,f,sort_keys=True,indent=2);f.write("\n")
    print("Verified source member count:",v["fileCount"])

if __name__=="__main__":main()
