#!/usr/bin/env bash
# Offline FFmpeg is the independent visual oracle, not Android runtime.
set -euo pipefail
umask 077
: "${JAVA_HOME:?explicit JDK}" "${ANDROID_HOME:?explicit SDK}" "${1:?isolated test APK}" "${2:?new output report}"
look="$(cd -- "$(dirname -- "$0")" && pwd)"; w="$(mktemp -d)";trap 'rm -rf -- "$w"' EXIT
apk="$(realpath -e "$1")";report="$2";[[ "$report" == /* && ! -e "$report" && ! -L "$report" ]]
export PYTHONDONTWRITEBYTECODE=1
sha0="$(sha256sum -- "$apk" | cut -d ' ' -f1)"
python3 - "$look" "$apk" "$w" <<'PY'
import sys
from pathlib import Path
look,apk,w=map(Path,sys.argv[1:]);sys.path.insert(0,str(look))
from look_fixtures import extract,verify
extract(apk,w);verify(w)
sys.path.insert(0,str(look.parents[3]/'qa/android/ci'))
from verify_fixture_media import verify as avfacts
if avfacts(w/'look-source.mp4',True)['videoFrames']!=96:raise ValueError('original chart video profile')
PY
jar="$ANDROID_HOME/platforms/android-36/android.jar"
src="$look/../../src/main/java/org/geminert6/cut"
"$JAVA_HOME/bin/javac" --release 8 -cp "$jar" -d "$w" "$look"/{SoftwareCurve1D,CurveSwatches,CurveHostTest}.java \
  "$src"/{NativeMedia,AacCalibration,AacEditProof,AacOutputEdit,AacPresentationClock,HighPairFormat}.java "$look/../host/HighPairFixtureContractTest.java"
"$JAVA_HOME/bin/java" -cp "$w:$jar" org.geminert6.cut.HighPairFixtureContractTest "$w/look-source.mp4" "$w/look-audio.pcm"
ffmpeg -v error -nostdin -threads 2 -filter_threads 1 -protocol_whitelist file,pipe -f mov -enable_drefs 0 -use_absolute_path 0 -i "$w/look-source.mp4" -map 0:v:0 -an \
    -vf 'trim=start_frame=8:end_frame=48,setpts=PTS-STARTPTS,format=yuv420p' -fps_mode passthrough -threads 1 -f rawvideo pipe:1 | \
    "$JAVA_HOME/bin/java" -cp "$w" org.geminert6.cut.CurveHostTest "$w"
[[ "$sha0" == "$(sha256sum -- "$apk" | cut -d ' ' -f1)" ]]
python3 - "$sha0" "$report" <<'PY'
import json,re,sys
if not re.fullmatch('[0-9a-f]{64}',sys.argv[1]):raise ValueError('invalid test APK identity')
with open(sys.argv[2],'x') as f:json.dump({'testSha256':sys.argv[1],'independentRgbAndStereoReferences':True,'frames':40,'colorComponents':3840,'stereoPairs':64000},f,sort_keys=True)
PY
