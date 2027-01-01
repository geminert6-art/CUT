#!/usr/bin/env bash
# Independently qualify the actual embedded synthetic 3D chart, not a native Android run.
set -euo pipefail
umask 077
: "${JAVA_HOME:?explicit JDK}" "${ANDROID_HOME:?explicit SDK}" "${1:?exact signed test APK}" "${2:?fresh report path}"
cube="$(cd -- "$(dirname -- "$0")" && pwd -P)";w="$(mktemp -d)";trap 'rm -rf -- "$w"' EXIT
apk="$(realpath -e "$1")";report="$2";[[ "$report" == /* && ! -e "$report" && ! -L "$report" ]]
export PYTHONDONTWRITEBYTECODE=1
sha0="$(sha256sum -- "$apk" | cut -d ' ' -f1)"
python3 - "$cube" "$apk" "$w" <<'PY'
import sys
from pathlib import Path
cube,apk,w=map(Path,sys.argv[1:])
sys.path.insert(0,str(cube))
from cube_fixtures import extract,verify
extract(apk,w);verify(w)
sys.path.insert(0,str(cube.parents[3]/"qa/android/ci"))
from verify_fixture_media import verify as source
v=source(w/"cube-source.mp4",True);assert v["videoFrames"]==96 and v["audioSamples"]==153600
PY
jar="$ANDROID_HOME/platforms/android-36/android.jar";src="$cube/../../src/main/java/org/geminert6/cut"
"$JAVA_HOME/bin/javac" --release 8 -cp "$jar" -d "$w" "$cube"/{SoftwareCube3D,Cube3DHostTest}.java "$cube/../look/CurveSwatches.java" \
  "$src"/{NativeMedia,AacCalibration,AacEditProof,AacOutputEdit,AacPresentationClock,HighPairFormat}.java "$cube/../host/HighPairFixtureContractTest.java"
"$JAVA_HOME/bin/java" -cp "$w:$jar" org.geminert6.cut.HighPairFixtureContractTest "$w/cube-source.mp4" "$w/cube-audio.pcm"
ffmpeg -v error -nostdin -threads 2 -filter_threads 1 -protocol_whitelist file,pipe -f mov -enable_drefs 0 -use_absolute_path 0 -i "$w/cube-source.mp4" -map 0:v:0 -an \
  -vf 'trim=start_frame=8:end_frame=48,setpts=PTS-STARTPTS,format=yuv420p' -fps_mode passthrough -threads 1 -f rawvideo pipe:1 | \
  "$JAVA_HOME/bin/java" -cp "$w" org.geminert6.cut.Cube3DHostTest "$w"
[[ "$sha0" == "$(sha256sum -- "$apk" | cut -d ' ' -f1)" ]]
python3 - "$sha0" "$report" <<'PY'
import json,re,sys
sha,out=sys.argv[1:];assert re.fullmatch('[a-f0-9]{64}',sha)
with open(out,'x') as f:json.dump({"testSha256":sha,"independentTrilinearAndStereoReferences":True,"frames":40,"colorComponents":3840,"stereoPairs":64000,
    "hostStrengths":[0,50,100],"wrongStrengthControlsRejected":240,"wrongOrdinalControlsRejected":3120,"analyticRgbPoints":4104},f,sort_keys=True)
PY
