#!/usr/bin/env bash
# Read only our fixed synthetic media from a known just-built paired QA APK.
set -euo pipefail
: "${JAVA_HOME:?Set JAVA_HOME}" "${ANDROID_HOME:?Set ANDROID_HOME}" "${1:?Pass paired QA instrumentation APK}"
here="$(cd -- "$(dirname -- "$0")" && pwd)";src="$here/../src/main/java/org/geminert6/cut"
w="$(mktemp -d)";trap 'rm -rf -- "$w"' EXIT
python3 - "$1" "$w" <<'PY'
import sys,zipfile,pathlib
p=pathlib.Path(sys.argv[1]);w=pathlib.Path(sys.argv[2]);assert p.is_file() and not p.is_symlink() and p.stat().st_size<=128<<20
with zipfile.ZipFile(p) as z:
 for n,b in [('paired-av.mp4',96<<20),('paired-reference-trim.pcm',256000)]:
  es=[a for a in z.infolist() if a.filename=='assets/'+n];assert len(es)==1 and 0<es[0].file_size<=b
  data=z.read(es[0]);assert len(data)==es[0].file_size
  with (w/n).open('xb') as out:out.write(data)
PY
# Independently decode every video frame and the audio presentation only from
# the fixed synthetic source; then byte-compare the exact independently produced
# reference range. No network protocols or user media are accepted.
PYTHONDONTWRITEBYTECODE=1 python3 - "$here/../../../qa/android/ci" "$w" <<'VERIFY'
import pathlib,sys,subprocess
sys.path.insert(0,sys.argv[1]);from verify_fixture_media import verify,MOV
w=pathlib.Path(sys.argv[2]);src=w/"paired-av.mp4";ref=w/"paired-reference-trim.pcm"
v=verify(src,True);assert v["videoFrames"]==96 and v["audioSamples"]==153600
p=subprocess.run(["ffmpeg","-v","error","-nostdin","-threads","2",*MOV,"-i",str(src),"-map","0:a:0","-vn","-ar","48000","-ac","2","-c:a","pcm_s16le","-f","s16le","pipe:1"],stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,timeout=45,check=True)
if len(p.stdout)!=153600*4 or p.stdout[12800*4:76800*4]!=ref.read_bytes():raise RuntimeError("source presentation/reference mismatch")
VERIFY
jar="$ANDROID_HOME/platforms/android-36/android.jar"
"$JAVA_HOME/bin/javac" --release 8 -cp "$jar" -d "$w" "$src"/{NativeMedia,AacCalibration,AacEditProof,AacOutputEdit,AacPresentationClock,HighPairFormat}.java "$here/host/HighPairFixtureContractTest.java"
"$JAVA_HOME/bin/java" -cp "$w:$jar" org.geminert6.cut.HighPairFixtureContractTest "$w/paired-av.mp4" "$w/paired-reference-trim.pcm"
