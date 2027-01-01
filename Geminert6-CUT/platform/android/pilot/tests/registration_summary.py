"""Fail-closed registration evidence for one exact installed, separately signed test APK.

AOSP PackageManagerShellCommand.runListInstrumentation emits the component
with ComponentName.flattenToShortString(). Accept only exact full/relative
spellings of the same preselected runner; never use output as a command.
"""
import argparse,json,pathlib,re
TARGET="org.geminert6.cut.colorpilot"
PACKAGE=TARGET+".qualification"
CLASS=PACKAGE+".FilesQualification"
RUNNER=PACKAGE+"/"+CLASS
FULL=f"instrumentation:{RUNNER} (target={TARGET})"
SHORT=f"instrumentation:{PACKAGE}/.FilesQualification (target={TARGET})"
CATEGORIES=("command-failed","missing","over-limit","multiple-or-extra","malformed","wrong-package","wrong-class","wrong-target")
def failure(reason):
    return {"passed":False,"representation":None,"failureCategory":reason}
def parse(raw,rc):
    if type(rc) is not int or rc!=0:return failure("command-failed")
    if not isinstance(raw,bytes) or len(raw)>4096:return failure("over-limit")
    try:s=raw.decode("ascii")
    except UnicodeError:return failure("malformed")
    # One normal optional line terminator only. Preserve internal CRs, spaces,
    # blank rows, source path prefixes and duplicate rows as explicit refusal.
    if s.endswith("\r\n"):s=s[:-2]
    elif s.endswith("\n"):s=s[:-1]
    if not s:return failure("missing")
    if "\n" in s or "\r" in s:return failure("multiple-or-extra")
    if s==FULL:return {"passed":True,"representation":"full","failureCategory":None}
    if s==SHORT:return {"passed":True,"representation":"relative","failureCategory":None}
    m=re.fullmatch(r"instrumentation:([A-Za-z0-9_.]+)/([A-Za-z0-9_.$]+) \(target=([A-Za-z0-9_.]+)\)",s)
    if not m:return failure("malformed")
    if m[1]!=PACKAGE:return failure("wrong-package")
    if m[2] not in (CLASS,".FilesQualification"):return failure("wrong-class")
    if m[3]!=TARGET:return failure("wrong-target")
    return failure("malformed")
def qualified(value):
    return isinstance(value,dict) and set(value)=={"passed","representation","failureCategory"} and value["passed"] is True and value["representation"] in ("full","relative") and value["failureCategory"] is None
def sanitized(value):
    if qualified(value):return {"passed":True,"representation":value["representation"],"failureCategory":None}
    c=value.get("failureCategory") if isinstance(value,dict) else None
    return failure(c if isinstance(c,str) and c in CATEGORIES else "unavailable")
def main():
    p=argparse.ArgumentParser();p.add_argument("--log",type=pathlib.Path,required=True);p.add_argument("--exit-code",type=int,required=True)
    p.add_argument("--out",type=pathlib.Path,required=True);a=p.parse_args()
    if not a.log.is_file() or a.log.is_symlink() or a.log.stat().st_size>4096:
        out=failure("over-limit")
    else:
        with a.log.open("rb") as src:out=parse(src.read(4097),a.exit_code)
    with a.out.open("x") as dst:json.dump(out,dst,sort_keys=True)
    return not qualified(out)
if __name__=="__main__":raise SystemExit(main())
