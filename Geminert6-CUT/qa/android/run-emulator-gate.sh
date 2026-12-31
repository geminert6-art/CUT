#!/usr/bin/env bash
# Run the real already-booted *fresh disposable* emulator only. No public CI
# setup, signing, downloads, actual phone access or product installation outside
# this explicit emulator job. Keep raw runner output private; summary only.
set -euo pipefail
umask 077
HERE="$(cd -- "$(dirname -- "$0")" && pwd)"
: "${CUT_QA_ADB:?Provide absolute adb executable}"
: "${CUT_QA_SERIAL:?Provide explicit disposable emulator serial}"
: "${CUT_QA_APP:?Provide exact matched signed QA app APK}"
: "${CUT_QA_TEST:?Provide exact matched signed qualification APK}"
: "${CUT_QA_APP_SHA256:?Provide reviewed APK digest}"
: "${CUT_QA_TEST_SHA256:?Provide reviewed qualification APK digest}"
: "${CUT_QA_REPORT:?Provide a new report directory}"
[[ "$CUT_QA_ADB" = /* && -x "$CUT_QA_ADB" ]]
[[ "$CUT_QA_SERIAL" =~ ^emulator-[0-9]{4,5}$ ]]
[[ "$CUT_QA_APP_SHA256" =~ ^[0-9a-f]{64}$ && "$CUT_QA_TEST_SHA256" =~ ^[0-9a-f]{64}$ ]]
[[ -f "$CUT_QA_APP" && -f "$CUT_QA_TEST" && ! -e "$CUT_QA_REPORT" ]]
check_sha(){ [[ "$(sha256sum -- "$1" | cut -d ' ' -f1)" == "$2" ]]; }
check_sha "$CUT_QA_APP" "$CUT_QA_APP_SHA256"
check_sha "$CUT_QA_TEST" "$CUT_QA_TEST_SHA256"
adb(){ timeout 60 "$CUT_QA_ADB" -s "$CUT_QA_SERIAL" "$@"; }
[[ "$(adb get-state | tr -d '\r')" == device ]]
[[ "$(adb shell getprop ro.kernel.qemu | tr -d '\r')" == 1 ]]
[[ "$(adb shell getprop sys.boot_completed | tr -d '\r')" == 1 ]]
SDK="$(adb shell getprop ro.build.version.sdk | tr -d '\r')"; [[ "$SDK" =~ ^[0-9]+$ && "$SDK" -ge 28 ]]
# No replacement, data clear or uninstall. If any app already exists the
# caller must provision a fresh emulator rather than touch existing projects.
if adb shell pm path org.geminert6.cut 2>/dev/null | grep -q '^package:' || adb shell pm path org.geminert6.cut.qualification 2>/dev/null | grep -q '^package:'; then
  echo 'Existing CUT installation detected. Use a fresh disposable test emulator.' >&2; exit 4
fi
mkdir "$CUT_QA_REPORT"
LOG="$(mktemp)";trap 'rm -f -- "$LOG"' EXIT
install_app="$(adb install "$CUT_QA_APP")"; [[ "$install_app" == *Success* ]]
install_test="$(adb install "$CUT_QA_TEST")"; [[ "$install_test" == *Success* ]]
set +e
timeout 600 "$CUT_QA_ADB" -s "$CUT_QA_SERIAL" shell am instrument -w org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification > "$LOG" 2>&1
rc=$?
set -e
python3 "$HERE/qualification_summary.py" --log "$LOG" --exit-code "$rc" --out "$CUT_QA_REPORT/qualification.json"
check_sha "$CUT_QA_APP" "$CUT_QA_APP_SHA256"
check_sha "$CUT_QA_TEST" "$CUT_QA_TEST_SHA256"
python3 - "$SDK" "$CUT_QA_APP_SHA256" "$CUT_QA_TEST_SHA256" "$CUT_QA_REPORT" <<'PY'
import json, pathlib, sys
sdk,app,test,path=sys.argv[1:];p=pathlib.Path(path)/'identity.json'
p.write_text(json.dumps({'androidApi':int(sdk),'appSha256':app,'testSha256':test,'scope':'explicit disposable emulator install and instrumentation only'},sort_keys=True,indent=2)+'\n')
PY
