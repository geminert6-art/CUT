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
# Fixed phase trace and fixed-vocabulary classifier are the only new evidence.
# Install/runner command output stays in a fresh private temporary directory
# and is removed even on failure.
mkdir "$CUT_QA_REPORT"
TRACE="$CUT_QA_REPORT/steps.tsv"; : > "$TRACE"
PHASE=
LOGDIR="$(mktemp -d)"
stage(){ PHASE="$1";printf '%s	started
' "$PHASE" >> "$TRACE"; }
done_stage(){ printf '%s	passed
' "$PHASE" >> "$TRACE";PHASE=; }
finish(){
  local rc=$?
  trap - EXIT
  if ((rc!=0)) && [[ -n "$PHASE" ]];then printf '%s	failed
' "$PHASE" >> "$TRACE";fi
  rm -rf -- "$LOGDIR"
  exit "$rc"
}
trap finish EXIT
diagnose(){
  python3 "$HERE/qualification_summary.py" --diagnose-only --exit-code "$1"     --log "$2" --out "$CUT_QA_REPORT/failure-category.json"
}
check_sha(){ [[ "$(sha256sum -- "$1" | cut -d ' ' -f1)" == "$2" ]]; }
stage apk-preflight
check_sha "$CUT_QA_APP" "$CUT_QA_APP_SHA256"
check_sha "$CUT_QA_TEST" "$CUT_QA_TEST_SHA256"
done_stage
adb(){ timeout 60 "$CUT_QA_ADB" -s "$CUT_QA_SERIAL" "$@"; }
stage guest-preflight
[[ "$(adb get-state | tr -d '\r')" == device ]]
[[ "$(adb shell getprop ro.kernel.qemu | tr -d '\r')" == 1 ]]
[[ "$(adb shell getprop sys.boot_completed | tr -d '\r')" == 1 ]]
SDK="$(adb shell getprop ro.build.version.sdk | tr -d '\r')"; [[ "$SDK" =~ ^[0-9]+$ && "$SDK" -ge 28 ]]
done_stage
stage fresh-target
# No replacement, data clear or uninstall. If any app already exists the
# caller must provision a fresh emulator rather than touch existing projects.
if adb shell pm path org.geminert6.cut 2>/dev/null | grep -q '^package:' || adb shell pm path org.geminert6.cut.qualification 2>/dev/null | grep -q '^package:'; then
  echo 'Existing CUT installation detected. Use a fresh disposable test emulator.' >&2; exit 4
fi
done_stage
install_exact(){
  local apk="$1" output="$2" status=0
  adb install "$apk" >"$output" 2>&1 || status=$?
  if ((status!=0)) || ! tr -d '\r' <"$output" | grep -Fxq 'Success';then
    diagnose "$status" "$output"
    return 1
  fi
}
stage install-app
install_exact "$CUT_QA_APP" "$LOGDIR/install-app"
done_stage
stage install-test
install_exact "$CUT_QA_TEST" "$LOGDIR/install-test"
done_stage
stage runner-registration
status=0
adb shell pm list instrumentation org.geminert6.cut >"$LOGDIR/registered" 2>&1 || status=$?
if ((status!=0)) || ! tr -d '\r' <"$LOGDIR/registered" | grep -Fxq 'instrumentation:org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification (target=org.geminert6.cut)';then
  # Report only a fixed classification for the absent expected registration.
  printf '%s\n' 'instrumentation registration missing' >"$LOGDIR/registration-result"
  diagnose "$status" "$LOGDIR/registration-result"
  exit 1
fi
done_stage
stage capture-instrumentation
set +e
timeout 600 "$CUT_QA_ADB" -s "$CUT_QA_SERIAL" shell am instrument -w -r --no-test-api-access org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification > "$LOGDIR/instrumentation" 2>&1
rc=$?
set -e
# The capture step records completion of output collection, not test success.
done_stage
stage native-result
python3 "$HERE/qualification_summary.py" --log "$LOGDIR/instrumentation" --exit-code "$rc" --out "$CUT_QA_REPORT/qualification.json"
done_stage
stage post-apk-sha
check_sha "$CUT_QA_APP" "$CUT_QA_APP_SHA256"
check_sha "$CUT_QA_TEST" "$CUT_QA_TEST_SHA256"
done_stage
stage record-identity
python3 - "$SDK" "$CUT_QA_APP_SHA256" "$CUT_QA_TEST_SHA256" "$CUT_QA_REPORT" <<'PY2'
import json, pathlib, sys
sdk,app,test,path=sys.argv[1:];p=pathlib.Path(path)/'identity.json'
p.write_text(json.dumps({'androidApi':int(sdk),'appSha256':app,'testSha256':test,'scope':'explicit disposable emulator install and instrumentation only'},sort_keys=True,indent=2)+'\n')
PY2
done_stage
