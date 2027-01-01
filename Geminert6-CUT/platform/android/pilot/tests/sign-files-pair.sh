#!/usr/bin/env bash
# Only freshly built separate pilot and test-only APK; local disposable test key.
set -euo pipefail
umask 077
: "${JAVA_HOME:?explicit local JDK}" "${ANDROID_BUILD_TOOLS:?explicit pinned build tools}"
[[ ${CUT_QA_MODE:-} == color-pilot-files && ${CUT_ANDROID_COLOR_PILOT:-0} == 1 && $# == 4 ]]
app=$1;testapk=$2;out=$3;report=$4
[[ "$app" == /* && "$testapk" == /* && "$out" == /* && "$report" == /* && "${app##*/}" == CUT-Color-Pilot-android-unsigned.apk && "${testapk##*/}" == CUT-Color-Pilot-Files-qualification-unsigned.apk && -f "$app" && ! -L "$app" && -f "$testapk" && ! -L "$testapk" && ! -e "$out" && ! -e "$report" ]]
here="$(cd -- "$(dirname -- "$0")" && pwd -P)"
mkdir -m 700 "$out";keydir="$(mktemp -d "$out/.key.XXXXXX")"
trap 'rm -rf -- "$keydir"' EXIT
python3 -B "$here/../verify_color_pilot.py" --apk "$app" --build-tools "$ANDROID_BUILD_TOOLS" --out "$keydir/unsigned-verification.json"
python3 -B "$here/verify_files_pair.py" --build-tools "$ANDROID_BUILD_TOOLS" --test "$testapk" --unsigned-test
python3 -B - "$keydir" <<'PY'
from pathlib import Path
import secrets,sys
d=Path(sys.argv[1]);p=secrets.token_hex(32)+"\n"
for name in ("store-pass","key-pass"):
 with (d/name).open("x") as f:f.write(p)
PY
"$JAVA_HOME/bin/keytool" -genkeypair -keystore "$keydir/pilot.p12" -storetype PKCS12 -storepass:file "$keydir/store-pass" -keypass:file "$keydir/key-pass" -alias cutcolorpilot -dname 'CN=CUT Disposable Color Pilot,O=Geminert6 Synthetic Local QA' -keyalg RSA -keysize 2048 -validity 2 -noprompt >"$keydir/keytool.log" 2>&1
apk_sign(){
 "$ANDROID_BUILD_TOOLS/apksigner" sign --ks "$keydir/pilot.p12" --ks-key-alias cutcolorpilot --ks-pass "file:$keydir/store-pass" --key-pass "file:$keydir/key-pass" --min-sdk-version 28 --v1-signing-enabled false --v2-signing-enabled true --v3-signing-enabled true --v4-signing-enabled false --out "$2" "$1" >"$keydir/sign.log" 2>&1
}
apk_sign "$app" "$out/app.apk"
apk_sign "$testapk" "$out/test.apk"
python3 -B "$here/verify_files_pair.py" --build-tools "$ANDROID_BUILD_TOOLS" --app "$out/app.apk" --test "$out/test.apk" --out "$report"
