#!/usr/bin/env bash
# ONLY private standard owner-dispatched hosted disposable API34 guest. No phone,
# user data, permissions, shell-driven picker results or provider impersonation.
set -euo pipefail
umask 077
HERE="$(cd -- "$(dirname -- "$0")" && pwd -P)"
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted &&
   "${GITHUB_REPOSITORY,,}" == geminert6-art/cut && "${CUT_CI_PUBLIC:-}" == true &&
   "${GITHUB_ACTOR:-}" == "${GITHUB_REPOSITORY_OWNER:-}" && -n "${GITHUB_ACTOR:-}" &&
   "${RUNNER_OS:-}" == Linux && "${RUNNER_ARCH:-}" == X64 &&
   "${CUT_QA_MODE:-}" == color-pilot-files && "${CUT_QA_SERIAL:-}" == emulator-5584 && "${ADB_SERVER_SOCKET:-}" == tcp:localhost:5038 ]]
case "${GITHUB_EVENT_NAME:-}" in
  workflow_dispatch) ;;
  push) python3 -B "$HERE/../../../../qa/ci/reviewed_auto_scope.py" color-pilot-files ;;
  *) exit 1 ;;
esac
: "${CUT_QA_ADB:?}" "${CUT_QA_APP:?}" "${CUT_QA_TEST:?}" "${CUT_QA_APP_SHA256:?}" "${CUT_QA_TEST_SHA256:?}" "${CUT_QA_REPORT:?}"
: "${CUT_FILES_FIXTURES:?}" "${CUT_FILES_FIXTURE_REPORT:?}" "${RUNNER_TEMP:?}"
[[ "$CUT_QA_ADB" = /* && -x "$CUT_QA_ADB" && "$CUT_QA_REPORT" == "$RUNNER_TEMP"/cut-android-ci.*/qualification && ! -e "$CUT_QA_REPORT" ]]
[[ "$CUT_QA_APP_SHA256" =~ ^[a-f0-9]{64}$ && "$CUT_QA_TEST_SHA256" =~ ^[a-f0-9]{64}$ ]]
[[ -d "$CUT_FILES_FIXTURES" && ! -L "$CUT_FILES_FIXTURES" && -f "$CUT_FILES_FIXTURE_REPORT" && ! -L "$CUT_FILES_FIXTURE_REPORT" ]]
mkdir -m 700 "$CUT_QA_REPORT"
TRACE="$CUT_QA_REPORT/steps.tsv";: > "$TRACE"
PRIVATE="$(mktemp -d "$(dirname -- "$CUT_QA_REPORT")/cut-files-private.XXXXXXXX")"
PHASE=
finish(){ local rc=$?;trap - EXIT;if ((rc!=0))&&[[ -n "$PHASE" ]];then printf '%s\tfailed\n' "$PHASE" >> "$TRACE";fi
 rm -rf -- "$PRIVATE";exit "$rc"; }
trap finish EXIT
stage(){ PHASE="$1";printf '%s\tstarted\n' "$PHASE" >> "$TRACE"; }
pass(){ printf '%s\tpassed\n' "$PHASE" >> "$TRACE";PHASE=; }
adb(){ timeout 60 "$CUT_QA_ADB" -s "$CUT_QA_SERIAL" "$@"; }
sha_match(){ [[ -f "$1" && ! -L "$1" && "$(sha256sum -- "$1" | cut -d ' ' -f1)" == "$2" ]]; }
APP=org.geminert6.cut.colorpilot
TEST=org.geminert6.cut.colorpilot.qualification
RUNNER=$TEST/$TEST.FilesQualification
DOCS=(look-source.mp4 amber-print.cube crossmix.cube bad-domain.cube)
OUTPUTS=(cut-pilot-1d-half.mp4 cut-pilot-1d-full.mp4 cut-pilot-3d-half.mp4 cut-pilot-3d-full.mp4)
DIR=/storage/emulated/0/Download/CUT-Pilot-QA
stage apk-preflight
sha_match "$CUT_QA_APP" "$CUT_QA_APP_SHA256";sha_match "$CUT_QA_TEST" "$CUT_QA_TEST_SHA256"
pass
stage guest-preflight
[[ "$(adb get-state | tr -d '\r')" == device && "$(adb shell getprop ro.kernel.qemu | tr -d '\r')" == 1 &&
   "$(adb shell getprop sys.boot_completed | tr -d '\r')" == 1 && "$(adb shell getprop ro.build.version.sdk | tr -d '\r')" == 34 &&
   "$(adb shell getprop ro.product.cpu.abi | tr -d '\r')" == x86_64 ]]
hw="$(adb shell getprop ro.hardware | tr -d '\r')";[[ "$hw" == ranchu || "$hw" == goldfish ]]
pass
stage actual-system-documentsui
# Only explicit pinned platform package. No install/fallback/alternate provider.
[[ "$(adb shell pm list packages -s com.android.documentsui | tr -d '\r')" == package:com.android.documentsui ]]
for mime in video/mp4 '*/*';do
  resolved="$(adb shell cmd package resolve-activity --brief -a android.intent.action.OPEN_DOCUMENT -c android.intent.category.OPENABLE -t "'$mime'" | tr -d '\r' | tail -1)"
  [[ "$resolved" == com.android.documentsui/* ]]
done
resolved="$(adb shell cmd package resolve-activity --brief -a android.intent.action.CREATE_DOCUMENT -c android.intent.category.OPENABLE -t video/mp4 | tr -d '\r' | tail -1)"
[[ "$resolved" == com.android.documentsui/* ]]
pass
stage fresh-target
for package in org.geminert6.cut org.geminert6.cut.qualification "$APP" "$TEST";do
 if adb shell pm path "$package" 2>/dev/null | grep -q '^package:';then exit 4;fi
done
adb shell test ! -e "$DIR";adb shell test ! -L "$DIR"
pass
stage seed-only-owned-documents
python3 -B "$HERE/seed_owned_documents.py" --adb "$CUT_QA_ADB" --fixtures "$CUT_FILES_FIXTURES" --fixture-report "$CUT_FILES_FIXTURE_REPORT" --trace "$CUT_QA_REPORT/seed-steps.tsv"
exact_members(){ local n;for n in "$@";do printf '%s\n' "$n";done | LC_ALL=C sort; }
pass
install(){ local apk="$1" log="$2";adb install "$apk" > "$log" 2>&1 && tr -d '\r' < "$log" | grep -Fxq Success; }
installed_sha(){ local package="$1" wanted="$2" path line
 line="$(adb shell pm path "$package" | tr -d '\r')";[[ "$line" =~ ^package:/data/app/[a-zA-Z0-9._~+/=-]+/base\.apk$ ]]
 path="${line#package:}";[[ "$(adb shell sha256sum "$path" | tr -d '\r' | cut -d ' ' -f1)" == "$wanted" ]]
}
stage install-app
install "$CUT_QA_APP" "$PRIVATE/install-app";installed_sha "$APP" "$CUT_QA_APP_SHA256"
pass
stage install-test
install "$CUT_QA_TEST" "$PRIVATE/install-test";installed_sha "$TEST" "$CUT_QA_TEST_SHA256"
pass
stage registration
registration_rc=0
adb shell pm list instrumentation "$APP" > "$PRIVATE/registration.log" 2>&1 || registration_rc=$?
python3 -B "$HERE/registration_summary.py" --log "$PRIVATE/registration.log" --exit-code "$registration_rc" --out "$CUT_QA_REPORT/registration.json"
pass
stage actual-files-ui
rc=0
timeout 2400 "$CUT_QA_ADB" -s "$CUT_QA_SERIAL" shell am instrument -w -r --no-test-api-access "$RUNNER" > "$PRIVATE/runner.log" 2>&1 || rc=$?
python3 -B "$HERE/files_guest_summary.py" --log "$PRIVATE/runner.log" --exit-code "$rc" --out "$CUT_QA_REPORT/qualification.json"
pass
stage exact-local-readback
[[ "$(adb shell ls -1A "$DIR" | tr -d '\r' | LC_ALL=C sort)" == "$(exact_members "${DOCS[@]}" "${OUTPUTS[@]}")" ]]
mkdir -m 700 "$PRIVATE/readback"
for file in "${DOCS[@]}" "${OUTPUTS[@]}";do
 adb shell test -f "$DIR/$file";adb shell test ! -L "$DIR/$file"
 size="$(adb shell stat -c %s "$DIR/$file" | tr -d '\r')";[[ "$size" =~ ^[0-9]+$ ]] && ((size>0&&size<=16*1024*1024))
 adb pull "$DIR/$file" "$PRIVATE/readback/$file"
 [[ "$(stat -c %s "$PRIVATE/readback/$file")" == "$size" ]]
done
python3 -B "$HERE/files_fixtures.py" results --fixtures "$CUT_FILES_FIXTURES" --readback "$PRIVATE/readback" --fixture-report "$CUT_FILES_FIXTURE_REPORT" --out "$CUT_QA_REPORT/output-proof.json"
pass
stage identity
sha_match "$CUT_QA_APP" "$CUT_QA_APP_SHA256";sha_match "$CUT_QA_TEST" "$CUT_QA_TEST_SHA256"
installed_sha "$APP" "$CUT_QA_APP_SHA256";installed_sha "$TEST" "$CUT_QA_TEST_SHA256"
python3 -B - "$CUT_QA_REPORT/identity.json" "$CUT_QA_APP_SHA256" "$CUT_QA_TEST_SHA256" <<'PY'
import json,pathlib,sys
with pathlib.Path(sys.argv[1]).open("x") as f:json.dump({"androidApi":34,"mode":"color-pilot-files","appSha256":sys.argv[2],"testSha256":sys.argv[3],"installedAndPostApkDigestsVerified":True},f,sort_keys=True)
PY
pass
stage cleanup-owned-documents
# No recursive deletion or uninstall of any user data. The outer owned
# emulator cleanup handles its private sandbox, including failure cases.
for file in "${DOCS[@]}" "${OUTPUTS[@]}";do adb shell rm "$DIR/$file";done
adb shell rmdir "$DIR";adb shell test ! -e "$DIR"
pass
