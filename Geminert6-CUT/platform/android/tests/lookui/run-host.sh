#!/usr/bin/env bash
# Source+audio reference and independent editable strength host tests, not guest proof.
set -euo pipefail
umask 077
: "${JAVA_HOME:?explicit JDK}" "${ANDROID_HOME:?explicit SDK}" "${1:?exact synthetic test APK}" "${2:?new report file}"
look="$(cd -- "$(dirname -- "$0")" && pwd -P)";w="$(mktemp -d)";trap 'rm -rf -- "$w"' EXIT
apk="$(realpath -e "$1")";report="$2";[[ "$report" == /* && ! -e "$report" && ! -L "$report" ]]
export PYTHONDONTWRITEBYTECODE=1
sha0="$(sha256sum -- "$apk" | cut -d ' ' -f1)"
bash "$look/../look/run-host.sh" "$apk" "$w/base.json"
python3 "$look/look_edit_fixtures.py" apk "$apk"
python3 - "$look" "$apk" "$w" <<'PY'
import sys,zipfile
from pathlib import Path
look,apk,w=map(Path,sys.argv[1:]);sys.path.insert(0,str(look.parent/'look'))
from look_fixtures import extract
extract(apk,w)
with zipfile.ZipFile(apk) as z:
    names=z.namelist();key="assets/look-half.bin"
    assert names.count(key)==1 and z.getinfo(key).file_size==3840
    with (w/'look-half.bin').open('xb') as out:out.write(z.read(key))
PY
"$JAVA_HOME/bin/javac" --release 8 -d "$w" "$look/../look/SoftwareCurve1D.java" "$look/../look/CurveSwatches.java" "$look/LookStrengthHostTest.java"
ffmpeg -v error -nostdin -threads 2 -filter_threads 1 -protocol_whitelist file,pipe -f mov -enable_drefs 0 -use_absolute_path 0 -i "$w/look-source.mp4" -map 0:v:0 -an \
  -vf 'trim=start_frame=8:end_frame=48,setpts=PTS-STARTPTS,format=yuv420p' -fps_mode passthrough -threads 1 -f rawvideo pipe:1 | \
  "$JAVA_HOME/bin/java" -cp "$w" org.geminert6.cut.LookStrengthHostTest "$w"
[[ "$sha0" == "$(sha256sum -- "$apk" | cut -d ' ' -f1)" ]]
python3 - "$sha0" "$w/base.json" "$report" <<'PY'
import json,sys,re
sha,base,out=sys.argv[1:]
b=json.load(open(base))
assert re.fullmatch('[0-9a-f]{64}',sha) and b=={"testSha256":sha,"independentRgbAndStereoReferences":True,"frames":40,"colorComponents":3840,"stereoPairs":64000}
with open(out,'x') as f:json.dump(dict(b,strengths=[0,50,100],wrongStrengthRejected=80),f,sort_keys=True)
PY
