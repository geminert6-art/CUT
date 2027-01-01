#!/usr/bin/env bash
# Disposable private signer for a separate local/emulator candidate only. No
# production signing, install, user file access, or external communication.
set -euo pipefail
umask 077
: "${JAVA_HOME:?explicit local JDK}" "${ANDROID_BUILD_TOOLS:?explicit pinned build tools}"
[[ ${CUT_ANDROID_COLOR_PILOT:-0} == 1 && $# == 2 ]]
src=$1;out=$2
[[ "$src" == /* && "$out" == /* && "${src##*/}" == CUT-Color-Pilot-android-unsigned.apk && -f "$src" && ! -L "$src" && ! -e "$out" && ! -L "$out" ]]
here="$(cd -- "$(dirname -- "$0")" && pwd -P)"
mkdir -m 700 "$out";keydir="$(mktemp -d "$out/.key.XXXXXX")"
trap 'rm -rf -- "$keydir"' EXIT
python3 "$here/verify_color_pilot.py" --apk "$src" --build-tools "$ANDROID_BUILD_TOOLS" --out "$out/unsigned-verification.json"
python3 - "$keydir" <<'PY'
from pathlib import Path
import secrets,sys
d=Path(sys.argv[1]);p=secrets.token_hex(32)+"\n"
for name in ("store-pass","key-pass"):
    with (d/name).open("x") as f:f.write(p)
PY
"$JAVA_HOME/bin/keytool" -genkeypair -keystore "$keydir/pilot.p12" -storetype PKCS12 -storepass:file "$keydir/store-pass" -keypass:file "$keydir/key-pass" \
    -alias cutcolorpilot -dname 'CN=CUT Disposable Color Pilot,O=Geminert6 Synthetic Local QA' -keyalg RSA -keysize 2048 -validity 2 -noprompt >"$keydir/keytool.log" 2>&1
"$ANDROID_BUILD_TOOLS/apksigner" sign --ks "$keydir/pilot.p12" --ks-key-alias cutcolorpilot --ks-pass "file:$keydir/store-pass" --key-pass "file:$keydir/key-pass" \
    --min-sdk-version 28 --v1-signing-enabled false --v2-signing-enabled true --v3-signing-enabled true --v4-signing-enabled false \
    --out "$out/CUT-Color-Pilot-disposable.apk" "$src" >"$keydir/sign.log" 2>&1
python3 "$here/verify_color_pilot.py" --apk "$out/CUT-Color-Pilot-disposable.apk" --build-tools "$ANDROID_BUILD_TOOLS" --signed-pilot --out "$out/signed-verification.json"
