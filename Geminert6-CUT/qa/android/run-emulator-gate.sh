#!/usr/bin/env bash
# Run the real already-booted *fresh disposable* emulator only. No public CI
# setup, signing, downloads, actual phone access or product installation outside
# this explicit emulator job. Keep raw runner output private; summary only.
set -euo pipefail
umask 077
HERE="$(cd -- "$(dirname -- "$0")" && pwd)"
MODE="${CUT_QA_MODE:-r0}"
case "$MODE" in
 r0) RUNNER=org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification ;;
 high-profile) RUNNER=org.geminert6.cut.qualification/org.geminert6.cut.HighProfileNativeQualification ;;
 software-only) RUNNER=org.geminert6.cut.qualification/org.geminert6.cut.SoftwareOnlyNativeQualification ;;
 software-pair-ui) RUNNER=org.geminert6.cut.qualification/org.geminert6.cut.PairedEditorQualification ;;
 software-pair-cube3d-ui) RUNNER=org.geminert6.cut.qualification/org.geminert6.cut.Cube3DEditorQualification ;;
 software-pair-cube3d) RUNNER=org.geminert6.cut.qualification/org.geminert6.cut.PairedCube3DQualification ;;
 software-pair-look-ui) RUNNER=org.geminert6.cut.qualification/org.geminert6.cut.LookEditorQualification ;;
 software-pair-look) RUNNER=org.geminert6.cut.qualification/org.geminert6.cut.PairedLookQualification ;;
 software-pair) RUNNER=org.geminert6.cut.qualification/org.geminert6.cut.PairedAvQualification ;;
 software-ui) RUNNER=org.geminert6.cut.qualification/org.geminert6.cut.SoftwareUiEditorQualification ;;
 *) echo 'Unrecognized fixed Android runner mode.' >&2;exit 1 ;;
esac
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
if [[ "$MODE" == software-pair-ui || "$MODE" == software-pair-look || "$MODE" == software-pair-look-ui || "$MODE" == software-pair-cube3d || "$MODE" == software-pair-cube3d-ui ]];then
  [[ "$SDK" == 34 && "$(adb shell getprop ro.product.cpu.abi | tr -d '\r')" == x86_64 ]]
  hw="$(adb shell getprop ro.hardware | tr -d '\r')";[[ "$hw" == ranchu || "$hw" == goldfish ]]
fi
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
if ((status!=0)) || ! tr -d '\r' <"$LOGDIR/registered" | grep -Fxq "instrumentation:$RUNNER (target=org.geminert6.cut)";then
  # Report only a fixed classification for the absent expected registration.
  printf '%s\n' 'instrumentation registration missing' >"$LOGDIR/registration-result"
  diagnose "$status" "$LOGDIR/registration-result"
  exit 1
fi
done_stage
stage capture-instrumentation
set +e
guest_timeout=600;if [[ "$MODE" == software-pair-ui || "$MODE" == software-pair-look || "$MODE" == software-pair-look-ui || "$MODE" == software-pair-cube3d || "$MODE" == software-pair-cube3d-ui ]];then guest_timeout=1200;fi
timeout "$guest_timeout" "$CUT_QA_ADB" -s "$CUT_QA_SERIAL" shell am instrument -w -r --no-test-api-access "$RUNNER" > "$LOGDIR/instrumentation" 2>&1
rc=$?
set -e
# The capture step records completion of output collection, not test success.
done_stage
record_identity(){
  python3 - "$SDK" "$CUT_QA_APP_SHA256" "$CUT_QA_TEST_SHA256" "$CUT_QA_REPORT" "$MODE" <<'PY2'
import json, pathlib, sys
sdk,app,test,path,mode=sys.argv[1:];p=pathlib.Path(path)/'identity.json'
data={'androidApi':int(sdk),'appSha256':app,'testSha256':test,'scope':'explicit disposable emulator install and instrumentation only'}
if mode in ('high-profile','software-only','software-ui','software-pair','software-pair-ui','software-pair-look','software-pair-look-ui','software-pair-cube3d','software-pair-cube3d-ui'):
    data['mode']=mode;data['postApkShaVerified']=True
with p.open('x') as f:f.write(json.dumps(data,sort_keys=True,indent=2)+'\n')
PY2
}
stage native-result
if [[ "$MODE" == high-profile || "$MODE" == software-only || "$MODE" == software-ui || "$MODE" == software-pair || "$MODE" == software-pair-ui || "$MODE" == software-pair-look || "$MODE" == software-pair-look-ui || "$MODE" == software-pair-cube3d || "$MODE" == software-pair-cube3d-ui ]];then
  status=0
  PARSER=high_profile_summary.py
  if [[ "$MODE" == software-only ]];then PARSER=software_profile_summary.py;fi
  if [[ "$MODE" == software-ui ]];then PARSER=software_ui_summary.py;fi
  if [[ "$MODE" == software-pair ]];then PARSER=paired_av_summary.py;fi
  if [[ "$MODE" == software-pair-ui ]];then PARSER=paired_editor_summary.py;fi
  if [[ "$MODE" == software-pair-look ]];then PARSER=look_summary.py;fi
  if [[ "$MODE" == software-pair-look-ui ]];then PARSER=look_editor_summary.py;fi
  if [[ "$MODE" == software-pair-cube3d ]];then PARSER=cube3d_summary.py;fi
  if [[ "$MODE" == software-pair-cube3d-ui ]];then PARSER=cube3d_editor_summary.py;fi
  python3 "$HERE/$PARSER" --log "$LOGDIR/instrumentation" --exit-code "$rc" --out "$CUT_QA_REPORT/qualification.json" || status=$?
  # For an actual unsupported/failed result, independently check the exact
  # installed pair digests and record identity before returning nonzero. The
  # native-result trace still fails and later phases are not marked passed.
  if ((status!=0));then
    check_sha "$CUT_QA_APP" "$CUT_QA_APP_SHA256"
    check_sha "$CUT_QA_TEST" "$CUT_QA_TEST_SHA256"
    record_identity
    exit "$status"
  fi
else
  python3 "$HERE/qualification_summary.py" --log "$LOGDIR/instrumentation" --exit-code "$rc" --out "$CUT_QA_REPORT/qualification.json"
fi
done_stage
stage post-apk-sha
check_sha "$CUT_QA_APP" "$CUT_QA_APP_SHA256"
check_sha "$CUT_QA_TEST" "$CUT_QA_TEST_SHA256"
done_stage
stage record-identity
record_identity
done_stage
