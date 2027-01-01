#!/usr/bin/env bash
# Ephemeral signing of the explicit two unsigned synthetic QA APKs only.
# The output APKs remain inside the disposable runner; no release/public key.
set -euo pipefail
umask 077
HERE="$(cd -- "$(dirname -- "$0")" && pwd -P)"
if [[ $# != 3 ]]; then echo 'Usage: sign-and-verify.sh ABS_UNSIGNED_BUILD_DIR ABS_NEW_SIGNED_DIR ABS_AGGREGATE_JSON' >&2;exit 2;fi
: "${JAVA_HOME:?Explicit installed JDK required}"
: "${ANDROID_BUILD_TOOLS:?Explicit pinned build-tools directory required}"
BUILD=$1;OUT=$2;REPORT=$3
[[ "$BUILD" = /* && "$OUT" = /* && "$REPORT" = /* && ! -e "$OUT" && ! -L "$OUT" && ! -e "$REPORT" && ! -L "$REPORT" ]]
[[ -x "$JAVA_HOME/bin/keytool" && -x "$ANDROID_BUILD_TOOLS/apksigner" ]]
APP="$BUILD/CUT-android-unsigned.apk";TEST="$BUILD/CUT-android-qualification-unsigned.apk"
[[ -f "$APP" && ! -L "$APP" && -f "$TEST" && ! -L "$TEST" ]]
mkdir -m 700 "$OUT"
KEYDIR="$(mktemp -d "$OUT/.signing.XXXXXXXX")";trap 'rm -rf -- "$KEYDIR"' EXIT
# Apksigner consumes successive password entries from a file handle; use
# two separate files with matching PKCS12 store/key password values.
python3 - "$KEYDIR/store-pass" "$KEYDIR/key-pass" <<'PY'
import pathlib,secrets,sys
value=secrets.token_hex(32)+"\n"
for name in sys.argv[1:]:
    with pathlib.Path(name).open("x") as f:f.write(value)
PY
"$JAVA_HOME/bin/keytool" -genkeypair -keystore "$KEYDIR/disposable.p12" -storetype PKCS12 \
    -storepass:file "$KEYDIR/store-pass" -keypass:file "$KEYDIR/key-pass" -alias cutqa \
    -dname 'CN=CUT Disposable CI QA,O=Geminert6 Synthetic QA' -keyalg RSA -keysize 2048 -validity 2 -noprompt \
    >"$KEYDIR/keytool.log" 2>&1 || { echo 'Disposable QA key generation failed.' >&2; exit 1; }
for target in app test; do
  source="$APP";if [[ "$target" == test ]];then source="$TEST";fi
  "$ANDROID_BUILD_TOOLS/apksigner" sign --ks "$KEYDIR/disposable.p12" --ks-key-alias cutqa \
      --ks-pass "file:$KEYDIR/store-pass" --key-pass "file:$KEYDIR/key-pass" \
      --min-sdk-version 28 --v1-signing-enabled false --v2-signing-enabled true \
      --v3-signing-enabled true --v4-signing-enabled false --out "$OUT/$target.apk" "$source" \
      >"$KEYDIR/sign-$target.log" 2>&1 || { echo "Disposable QA signing failed: $target" >&2; exit 1; }
done
args=()
case "${CUT_ANDROID_SOFTWARE_UI_QA:-0}" in
  0) ;;
  1) args+=(--software-ui) ;;
  *) echo 'Unknown software UI QA signature verification flag.' >&2;exit 1 ;;
esac
case "${CUT_ANDROID_PAIRED_AV_QA:-0}" in
  0) ;;
  1) [[ "${CUT_ANDROID_SOFTWARE_UI_QA:-0}" == 0 ]] || exit 1; args+=(--paired-av) ;;
  *) echo 'Unknown isolated paired QA signature verification flag.' >&2; exit 1 ;;
esac
case "${CUT_ANDROID_PAIRED_UI_QA:-0}" in
  0) ;;
  1) [[ "${CUT_ANDROID_SOFTWARE_UI_QA:-0}" == 0 && "${CUT_ANDROID_PAIRED_AV_QA:-0}" == 0 ]] || exit 1; args+=(--paired-ui) ;;
  *) echo 'Unknown paired editor QA flag.' >&2;exit 1 ;;
esac
case "${CUT_ANDROID_PAIRED_LOOK_QA:-0}" in
  0) ;;
  1) [[ "${#args[@]}" == 0 ]] || exit 1; args+=(--paired-look) ;;
  *) echo 'Unknown paired look QA flag.' >&2;exit 1 ;;
esac
case "${CUT_ANDROID_PAIRED_LOOK_UI_QA:-0}" in
  0) ;;
  1) [[ "${#args[@]}" == 0 ]] || exit 1; args+=(--paired-look-ui) ;;
  *) echo 'Unknown editable look QA flag.' >&2;exit 1 ;;
esac
case "${CUT_ANDROID_PAIRED_CUBE3D_QA:-0}" in
  0) ;;
  1) [[ "${#args[@]}" == 0 ]] || exit 1; args+=(--paired-cube3d) ;;
  *) echo 'Unknown isolated 3D grade signature verification flag.' >&2;exit 1 ;;
esac
case "${CUT_ANDROID_PAIRED_CUBE3D_UI_QA:-0}" in
  0) ;;
  1) [[ "${#args[@]}" == 0 ]] || exit 1; args+=(--paired-cube3d-ui) ;;
  *) echo 'Unknown editable 3D grade QA flag.' >&2;exit 1 ;;
esac
python3 "$HERE/verify_apks.py" "${args[@]}" --build-tools "$ANDROID_BUILD_TOOLS" --app "$OUT/app.apk" --test "$OUT/test.apk" --out "$REPORT"
# EXIT trap removes key, password and private signing logs even on failure.
