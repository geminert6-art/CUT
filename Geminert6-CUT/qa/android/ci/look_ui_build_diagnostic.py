"""Allowlisted location of the editable QA app build only. Never emit raw log text."""
import argparse,json,pathlib,re
STAGES=("setup","native-bridge","app-config","app-java","app-package","base-fixtures","editable-chart",
        "editable-half-reference","editable-manifest","test-java","test-package","cleanup","complete")
MARKER=re.compile(r"^CUT_LOOK_UI_BUILD_V1 stage=([a-z-]+) result=(passed|failed)$")
def blank(rc=None):
    return {"phase":"unavailable","result":"unavailable","exitCode":rc if type(rc) is int and 0<=rc<=255 else None,"markerValid":False}
def sanitize(v):
    if type(v) is not dict or set(v)!=set(blank()):return blank()
    phase=v.get("phase");result=v.get("result");rc=v.get("exitCode")
    if v.get("markerValid") is not True or phase not in STAGES or type(rc) is not int or not 0<=rc<=255:return blank(rc)
    if (result=="passed" and rc==0 and phase=="complete") or (result=="failed" and rc>0):
        return {"phase":phase,"result":result,"exitCode":rc,"markerValid":True}
    return blank(rc)
def parse(log,rc):
    # Exact single literal marker. Any duplicate, malformed or unknown-looking
    # marker invalidates the diagnosis rather than relaying arbitrary content.
    candidates=[line for line in log.splitlines() if line.startswith("CUT_LOOK_UI_BUILD_V1")]
    if len(candidates)!=1:return blank(rc)
    match=MARKER.fullmatch(candidates[0])
    if not match:return blank(rc)
    p,s=match.groups();return sanitize({"phase":p,"result":s,"exitCode":rc,"markerValid":True})
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--log",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True);p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    try:
        if not a.log.is_file() or a.log.is_symlink() or a.log.stat().st_size>2<<20:raise ValueError()
        result=parse(a.log.read_text(errors="replace"),a.exit_code)
    except(ValueError,OSError):result=blank(a.exit_code)
    with a.out.open("x") as f:json.dump(result,f,sort_keys=True);f.write("\n")
    # Result is a fixed stage location, not evidence of runtime. The original
    # build exit code remains the CI failure gate in run-reviewed.sh.
if __name__=="__main__":main()
