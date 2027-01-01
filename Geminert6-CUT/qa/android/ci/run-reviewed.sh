#!/usr/bin/env bash
# Execute only inside the authorized public standard GitHub-hosted CUT CI job.
# No external device, existing emulator, paid runner, user files, release key,
# account credential, or project data. Only summary.json survives job cleanup.
set -euo pipefail
umask 077
HERE="$(cd -- "$(dirname -- "$0")" && pwd -P)"
fail(){ printf '%s\n' "$1" >&2;exit 1; }
repo="${GITHUB_REPOSITORY:-}"
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted &&
   "${repo,,}" == geminert6-art/cut && "${CUT_CI_PUBLIC:-}" == true &&
   -n "${GITHUB_ACTOR:-}" && "$GITHUB_ACTOR" == "${GITHUB_REPOSITORY_OWNER:-}" &&
   "${RUNNER_OS:-}" == Linux && "${RUNNER_ARCH:-}" == X64 ]] || fail 'Refusing Android CI outside approved public standard hosted CUT workflow.'
case "${GITHUB_EVENT_NAME:-}" in
  workflow_dispatch) ;; # Existing manual scopes unchanged.
  push) [[ "${CUT_QA_MODE:-}" == color-pilot-files ]] &&
    python3 -B "$HERE/../../ci/reviewed_auto_scope.py" color-pilot-files --full ||
    fail 'Refusing unreviewed automatic Android Color Pilot scope.' ;;
  *) fail 'Refusing unapproved Android CI event.' ;;
esac
[[ "$(uname -m)" == x86_64 ]] || fail 'Expected Linux x86_64 hosted runner.'
grep -Eq '^ID=ubuntu$' /etc/os-release && grep -Eq '^VERSION_ID="24\.04"$' /etc/os-release || fail 'Expected Ubuntu 24.04 hosted runner.'
: "${RUNNER_TEMP:?Hosted runner temp required}"; : "${GITHUB_WORKSPACE:?Exact reviewed checkout required}"; : "${GITHUB_SHA:?Reviewed commit required}"
[[ "$RUNNER_TEMP" = /* && "$GITHUB_WORKSPACE" = /* && "$GITHUB_SHA" =~ ^[a-f0-9]{40}$ ]]
[[ "$HERE" == "$(cd -- "$GITHUB_WORKSPACE/Geminert6-CUT/qa/android/ci" && pwd -P)" ]]
REPORT="$RUNNER_TEMP/cut-android-summary"
[[ ! -e "$REPORT" && ! -L "$REPORT" ]] || fail 'Choose fresh runner report location.'
mkdir -m 700 "$REPORT"
MODE="${CUT_QA_MODE:-r0}"
export CUT_ANDROID_SOFTWARE_UI_QA=0
export CUT_ANDROID_PAIRED_AV_QA=0
export CUT_ANDROID_PAIRED_UI_QA=0
export CUT_ANDROID_PAIRED_LOOK_QA=0
export CUT_ANDROID_PAIRED_LOOK_UI_QA=0
export CUT_ANDROID_PAIRED_CUBE3D_QA=0
export CUT_ANDROID_PAIRED_CUBE3D_UI_QA=0
export CUT_ANDROID_COLOR_PILOT=0
case "$MODE" in
  r0) AGGREGATE=aggregate.py; export CUT_ANDROID_HIGH_FIXTURES=0 ;;
  color-pilot-files) AGGREGATE=aggregate_files_pilot.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_COLOR_PILOT=1 ;;
  high-profile) AGGREGATE=aggregate_high.py; export CUT_ANDROID_HIGH_FIXTURES=1 ;;
  software-only) AGGREGATE=aggregate_software.py; export CUT_ANDROID_HIGH_FIXTURES=0 ;;
  software-pair-ui) AGGREGATE=aggregate_paired_editor.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_PAIRED_UI_QA=1 ;;
  software-pair-cube3d-ui) AGGREGATE=aggregate_cube3d_editor.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_PAIRED_CUBE3D_UI_QA=1 ;;
  software-pair-cube3d) AGGREGATE=aggregate_cube3d.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_PAIRED_CUBE3D_QA=1 ;;
  software-pair-look-ui) AGGREGATE=aggregate_look_editor.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_PAIRED_LOOK_UI_QA=1 ;;
  software-pair-look) AGGREGATE=aggregate_look.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_PAIRED_LOOK_QA=1 ;;
  software-pair) AGGREGATE=aggregate_paired_av.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_PAIRED_AV_QA=1 ;;
  software-ui) AGGREGATE=aggregate_software_ui.py; export CUT_ANDROID_HIGH_FIXTURES=0 CUT_ANDROID_SOFTWARE_UI_QA=1 ;;
  *) fail 'Unrecognized fixed Android QA mode.' ;;
esac
export CUT_QA_MODE="$MODE"
W="$(mktemp -d "$RUNNER_TEMP/cut-android-ci.XXXXXXXX")"
ROWS="$W/results.tsv";touch "$ROWS"
PHASE=source;ADB=;ADB_OWNED=false;EMUPID=;SERIAL=emulator-5584
record(){ printf '%s\t%s\n' "$1" "$2" >> "$ROWS"; printf '%s: %s\n' "$1" "$2"; }
private_step(){ local why="$1" logfile="$2";shift 2; if ! "$@" >"$logfile" 2>&1;then fail "$why failed. Raw development output is not published.";fi; }
cleanup(){
  local rc=$? report_rc=1 cleanup_ok=true report_exit cleanup_state
  trap - EXIT
  set +e
  if ((rc!=0));then record "$PHASE" failed;fi
  # Send shutdown only to the private adb and exact emulator we launched.
  if [[ -n "$EMUPID" ]] && kill -0 "$EMUPID" 2>/dev/null;then
    if [[ "$ADB_OWNED" == true && -n "$ADB" ]];then timeout 10 "$ADB" -s "$SERIAL" emu kill >/dev/null 2>&1 || :;fi
    kill "$EMUPID" 2>/dev/null || :
    for attempt in {1..20};do
      if ! kill -0 "$EMUPID" 2>/dev/null;then break;fi
      sleep 0.5
    done
    if kill -0 "$EMUPID" 2>/dev/null;then kill -KILL "$EMUPID" 2>/dev/null || :;fi
    wait "$EMUPID" 2>/dev/null || :
  fi
  if [[ "$ADB_OWNED" == true && -n "$ADB" ]];then timeout 10 "$ADB" kill-server >/dev/null 2>&1 || :;fi
  # Module downloads contain intentionally read-only Go module directories.
  # Use the exact pinned Go executable and explicitly isolated GOMODCACHE
  # rather than leaking thousands of rm permission/path errors to public logs.
  PYTHONDONTWRITEBYTECODE=1 python3 "$HERE/cleanup_owned.py" clear-modcache "$W" "$RUNNER_TEMP" || cleanup_ok=false
  report_exit=$rc
  if [[ "$cleanup_ok" != true ]];then report_exit=1;fi
  PYTHONDONTWRITEBYTECODE=1 python3 "$HERE/$AGGREGATE" --work "$W" --out "$REPORT/summary.json" --exit-code "$report_exit"
  report_rc=$?
  # Remove only the exact private scratch directory, never other runner files.
  PYTHONDONTWRITEBYTECODE=1 python3 "$HERE/cleanup_owned.py" remove-work "$W" "$RUNNER_TEMP" || cleanup_ok=false
  cleanup_state=passed
  if [[ "$cleanup_ok" != true ]];then cleanup_state=failed;fi
  # Record actual final cleanup result; failed cleanup cannot leave a passing
  # aggregate or successful job. Only this controlled public JSON is retained.
  PYTHONDONTWRITEBYTECODE=1 python3 "$HERE/cleanup_owned.py" finish-summary "$REPORT/summary.json" "$cleanup_state" || { rm -f -- "$REPORT/summary.json" >/dev/null 2>&1;echo 'Could not finalize aggregate-only cleanup evidence.' >&2;exit 1; }
  printf 'Private Android CI cleanup: %s\n' "$cleanup_state"
  if ((rc!=0));then exit "$rc";fi
  [[ "$cleanup_ok" == true ]] || exit 1
  exit "$report_rc"
}
trap cleanup EXIT
cd "$GITHUB_WORKSPACE"
[[ "$(git rev-parse HEAD)" == "$GITHUB_SHA" ]] || fail 'Checked-out commit differs from owner-dispatched SHA.'
[[ -z "$(git status --porcelain --untracked-files=all)" ]] || fail 'Expected exact clean reviewed checkout.'
TREE="$(git rev-parse HEAD^{tree})";[[ "$TREE" =~ ^[a-f0-9]{40}$ ]]
git ls-tree -r -z "$GITHUB_SHA" -- Geminert6-CUT Geminert6-Suite-Format > "$W/tracked"
# Reject symlinks/gitlinks before archival extraction. Only these two explicit
# sibling source trees, never .git, CI environment credentials or ignored state.
python3 - "$W/tracked" <<'PY'
import pathlib,sys
rows=pathlib.Path(sys.argv[1]).read_bytes().split(b'\x00')
records=[r for r in rows if r]
assert records
for r in records:
    meta,path=r.split(b'\t',1);mode,typ,_=meta.split(b' ',2)
    assert mode in (b'100644',b'100755') and typ==b'blob'
    assert path.startswith((b'Geminert6-CUT/',b'Geminert6-Suite-Format/'))
PY
git archive --format=tar "$GITHUB_SHA" -- Geminert6-CUT Geminert6-Suite-Format > "$W/source.tar"
mkdir "$W/tree"; (umask 022; tar -xf "$W/source.tar" -C "$W/tree")
CUT="$W/tree/Geminert6-CUT"; SUITE="$W/tree/Geminert6-Suite-Format"; CI="$CUT/qa/android/ci"
[[ -f "$CUT/go.mod" && -f "$SUITE/go.mod" && -f "$CUT/platform/android/build.sh" && -f "$CUT/qa/android/run-emulator-gate.sh" && -f "$CI/pins.json" ]]
python3 "$CI/source_manifest.py" --tree "$W/tree" --out "$W/source-before.json"
python3 - "$GITHUB_SHA" "$TREE" "$W" <<'PY'
import hashlib,json,pathlib,sys
commit,tree,root=sys.argv[1:]; w=pathlib.Path(root);h=hashlib.sha256()
with (w/'source.tar').open('rb') as f:
    for b in iter(lambda:f.read(1<<20),b''):h.update(b)
(w/'source-identity.json').write_text(json.dumps({'commit':commit,'tree':tree,'archiveSha256':h.hexdigest()})+'\n')
PY
rm -f -- "$W/source.tar"
record source passed

PHASE=kvm
[[ -c /dev/kvm ]] || fail 'Hosted acceleration device /dev/kvm unavailable; no unaccelerated fallback.'
# This action is limited to the disposable GitHub-hosted runner account.
sudo chown "$(id -u):$(id -g)" /dev/kvm
sudo chmod u+rw /dev/kvm
[[ -r /dev/kvm && -w /dev/kvm ]] || fail 'KVM device not accessible.'
# Independently confirm usable KVM with the pinned emulator after provisioning.

PHASE=tools
mkdir -m 700 "$W/home" "$W/tmp"
export HOME="$W/home" TMPDIR="$W/tmp"
unset ANDROID_HOME ANDROID_SDK_ROOT ANDROID_NDK_HOME ANDROID_BUILD_TOOLS JAVA_HOME GOPATH GOMODCACHE GOCACHE GOFLAGS
unset ANDROID_SERIAL ADB_SERVER_SOCKET ADB_VENDOR_KEYS ANDROID_VENDOR_KEYS ANDROID_SDK_HOME ANDROID_ADB_SERVER_ADDRESS
export GOTOOLCHAIN=local GOWORK=off GOENV=off PYTHONDONTWRITEBYTECODE=1
export GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org GOPRIVATE= GONOPROXY= GONOSUMDB= GOINSECURE=
export GOFLAGS=-buildvcs=false
# No runner cleanup or paid larger runner. Remove only our downloaded archive
# after verification/extract (provision.py); insufficient disk is a failure.
free_kb="$(df -Pk "$W" | awk 'END{print $4}')"
[[ "$free_kb" =~ ^[0-9]+$ ]] && (( free_kb >= 9*1024*1024 )) || fail 'Insufficient free space for pinned build/emulator; no paid or destructive fallback.'
tool_rc=0
python3 "$CI/provision.py" --root "$W/tools" --report "$W/tools.json" --diagnostics "$W/tool-steps" >"$W/provision.log" 2>&1 || tool_rc=$?
# Share only separately recorded literal phase names/outcomes, never raw logs.
python3 "$CI/provision.py" --show-diagnostics "$W/tool-steps" || fail 'Tool provisioning diagnostic trace unavailable.'
((tool_rc==0)) || fail 'Pinned Android tool provisioning failed. Raw development output is not published.'
export JAVA_HOME="$W/tools/jdk" ANDROID_HOME="$W/tools/android-sdk"
export ANDROID_SDK_ROOT="$ANDROID_HOME" ANDROID_NDK_HOME="$ANDROID_HOME/ndk/28.2.13676358"
export ANDROID_BUILD_TOOLS="$ANDROID_HOME/build-tools/36.0.0"
export GOPATH="$W/tools/gopath" GOMODCACHE="$W/tools/gopath/pkg/mod" GOCACHE="$W/tools/gocache"
export PATH="$W/tools/fixture-bin:$W/tools/go/bin:$GOPATH/bin:$JAVA_HOME/bin:$ANDROID_HOME/platform-tools:$PATH"
[[ "$(command -v ffmpeg)" == "$W/tools/fixture-bin/ffmpeg" && "$(command -v ffprobe)" == "$W/tools/fixture-bin/ffprobe" ]] || fail 'Verified fixture binaries not active.'
[[ "$(go env GOVERSION)" == go1.27.5 ]] || fail 'Pinned Go version not active.'
record tools passed

PHASE=build
# Known Android source profile and separate host-only bridge tests. No product
# runtime result is inferred from a successful compile/host-only test.
private_step 'Qualification summary unit tests' "$W/parser.log" python3 "$CUT/qa/android/test_summary.py"
private_step 'CI evidence parser unit tests' "$W/ci-parser.log" python3 "$CI/test_ci.py"
for module in "$CUT/platform/android/bridge" "$CUT/bundle" "$SUITE"; do
  (cd "$module" && private_step 'Go module checksum verification' "$W/module.log" go mod verify)
done
private_step 'MediaContract/Go bridge host tests' "$W/host-tests.log" bash "$CUT/platform/android/tests/run-host.sh"
if [[ "$MODE" == high-profile || "$MODE" == software-only || "$MODE" == software-ui || "$MODE" == software-pair || "$MODE" == software-pair-ui || "$MODE" == software-pair-look || "$MODE" == software-pair-look-ui || "$MODE" == software-pair-cube3d || "$MODE" == software-pair-cube3d-ui ]];then
  # The archived build tree deliberately has no .github directory. Read
  # only these two exact reviewed workflow blobs from the checked commit
  # into a separate private folder; the static test must still compare
  # the actual workflow to its reviewed template and check owner guards.
  WORKFLOW_REVIEW="$W/reviewed-workflows"
  mkdir -p "$WORKFLOW_REVIEW/.github/workflows"
  for workflow in android-native-qualification.yml android-high-profile-qualification.yml;do
    if ! git show "$GITHUB_SHA:.github/workflows/$workflow" > "$WORKFLOW_REVIEW/.github/workflows/$workflow" 2>/dev/null;then
      fail 'Exact reviewed Android workflow source unavailable.'
    fi
    [[ -s "$WORKFLOW_REVIEW/.github/workflows/$workflow" ]] || fail 'Reviewed Android workflow source empty.'
  done
  if [[ "$MODE" == high-profile ]];then
    private_step 'High-profile evidence parser unit tests' "$W/high-parser.log" env CUT_QA_WORKFLOW_SOURCE_ROOT="$WORKFLOW_REVIEW" python3 "$CUT/qa/android/test_high_profile.py"
  elif [[ "$MODE" == software-only ]];then
    private_step 'Software-only evidence parser unit tests' "$W/software-parser.log" env CUT_QA_WORKFLOW_SOURCE_ROOT="$WORKFLOW_REVIEW" python3 "$CUT/qa/android/test_software_profile.py"
  elif [[ "$MODE" == software-pair-ui ]];then
    private_step 'Paired editor evidence parser and aggregate tests' "$W/pair-ui-parser.log" env CUT_QA_WORKFLOW_SOURCE_ROOT="$WORKFLOW_REVIEW" python3 "$CUT/qa/android/test_paired_editor.py"
  elif [[ "$MODE" == software-pair-cube3d-ui ]];then
    private_step 'Editable 3D color UI evidence contract tests' "$W/cube3d-ui-parser.log" env CUT_QA_WORKFLOW_SOURCE_ROOT="$WORKFLOW_REVIEW" python3 "$CUT/qa/android/test_cube3d_editor.py"
  elif [[ "$MODE" == software-pair-cube3d ]];then
    private_step 'Isolated 3D RGB lattice evidence contract tests' "$W/cube3d-parser.log" env CUT_QA_WORKFLOW_SOURCE_ROOT="$WORKFLOW_REVIEW" python3 "$CUT/qa/android/test_cube3d.py"
  elif [[ "$MODE" == software-pair-look-ui ]];then
    private_step 'Isolated editable color UI evidence contracts' "$W/look-ui-parser.log" env CUT_QA_WORKFLOW_SOURCE_ROOT="$WORKFLOW_REVIEW" python3 "$CUT/qa/android/test_look_editor.py"
  elif [[ "$MODE" == software-pair-look ]];then
    private_step 'Isolated curve gate contract tests' "$W/look-parser.log" env CUT_QA_WORKFLOW_SOURCE_ROOT="$WORKFLOW_REVIEW" python3 "$CUT/qa/android/test_look.py"
  elif [[ "$MODE" == software-pair ]];then
    private_step 'Isolated software A/V evidence parser and aggregate tests' "$W/pair-parser.log" env CUT_QA_WORKFLOW_SOURCE_ROOT="$WORKFLOW_REVIEW" python3 "$CUT/qa/android/test_paired_av.py"
  else
    private_step 'Separate software UI evidence parser unit tests' "$W/software-ui-parser.log" env CUT_QA_WORKFLOW_SOURCE_ROOT="$WORKFLOW_REVIEW" python3 "$CUT/qa/android/test_software_ui.py"
  fi
  private_step 'High-profile host-only clock and buffer checks' "$W/high-host.log" bash "$CUT/platform/android/tests/run-high-profile-host.sh"
fi
export CUT_ANDROID_WITH_TESTS=1 CUT_ANDROID_OUT="$W/build" CUT_ANDROID_TARGETS=android/arm64,android/amd64
if [[ "$MODE" == color-pilot-files ]];then
  export CUT_ANDROID_WITH_TESTS=0
  WORKFLOW_REVIEW="$W/files-reviewed-workflow"
  mkdir -p "$WORKFLOW_REVIEW/.github/workflows"
  git show "$GITHUB_SHA:.github/workflows/android-native-qualification.yml" > "$WORKFLOW_REVIEW/.github/workflows/android-native-qualification.yml" 2>/dev/null || fail 'Exact reviewed Files workflow missing.'
  private_step 'Separate real Files source and aggregate contracts' "$W/files-parser.log" env CUT_QA_WORKFLOW_SOURCE_ROOT="$WORKFLOW_REVIEW" python3 "$CUT/qa/android/test_files_pilot.py"
  private_step 'Exact user LUT admission and typed parser checks' "$W/files-host.log" bash "$CUT/platform/android/pilot/run-host.sh"
  private_step 'Actual separate Color Pilot APK build, no QA flag or runner' "$W/build.log" bash "$CUT/platform/android/build.sh"
  private_step 'Standalone Files instrumentation APK build' "$W/test-build.log" bash "$CUT/platform/android/pilot/tests/build-test-apk.sh" "$W/test-build"
  [[ -s "$W/build/CUT-Color-Pilot-android-unsigned.apk" && -s "$W/test-build/CUT-Color-Pilot-Files-qualification-unsigned.apk" && ! -e "$W/build/CUT-android-unsigned.apk" && ! -e "$W/build/CUT-android-qualification-unsigned.apk" ]] || fail 'Expected distinct pilot and test-only APKs.'
elif [[ "$MODE" == software-pair-look-ui || "$MODE" == software-pair-cube3d-ui ]];then
  # Keep compiler/fixture output private. Preserve only one reviewed literal
  # failure-location token, even when the build fails before a guest exists.
  build_rc=0
  bash "$CUT/platform/android/build.sh" >"$W/build.log" 2>&1 || build_rc=$?
  private_step 'Editable grade bounded build diagnostic' "$W/build-diagnostic.log" python3 "$CI/look_ui_build_diagnostic.py" \
      --log "$W/build.log" --exit-code "$build_rc" --out "$W/look-ui-build-diagnostic.json"
  ((build_rc==0)) || fail 'Actual CUT Android APK and qualification APK build failed. Raw development output is not published.'
else
  private_step 'Actual CUT Android APK and qualification APK build' "$W/build.log" bash "$CUT/platform/android/build.sh"
fi
if [[ "$MODE" != color-pilot-files ]];then
  [[ -s "$W/build/CUT-android-unsigned.apk" && -s "$W/build/CUT-android-qualification-unsigned.apk" ]] || fail 'Expected two actual unsigned APK build outputs.'
fi
record build passed

PHASE=sign
if [[ "$MODE" == color-pilot-files ]];then
  private_step 'Disposable matched separate Color Pilot and test-only APK verification' "$W/sign.log" bash "$CUT/platform/android/pilot/tests/sign-files-pair.sh" "$W/build/CUT-Color-Pilot-android-unsigned.apk" "$W/test-build/CUT-Color-Pilot-Files-qualification-unsigned.apk" "$W/signed" "$W/signing.json"
else
  private_step 'Disposable matched signing and APK/ELF verification' "$W/sign.log" bash "$CI/sign-and-verify.sh" "$W/build" "$W/signed" "$W/signing.json"
fi
record sign passed
PHASE=fixture-media
if [[ "$MODE" == color-pilot-files ]];then
  export CUT_FILES_FIXTURES="$W/files-fixtures" CUT_FILES_FIXTURE_REPORT="$W/files-fixture.json"
  mkdir -m 700 "$CUT_FILES_FIXTURES"
  private_step 'Original synthetic local documents and four independent color/clock/stereo references' "$W/fixture-media.log" python3 -B "$CUT/platform/android/pilot/tests/files_fixtures.py" generate --fixtures "$CUT_FILES_FIXTURES" --out "$CUT_FILES_FIXTURE_REPORT"
else
  private_step 'Actual embedded synthetic media frame grid/color/sample verification' "$W/fixture-media.log" python3 "$CI/verify_fixture_media.py" --qualification-apk "$W/signed/test.apk" --out "$W/fixtures.json"
fi
if [[ "$MODE" == high-profile ]];then
  private_step 'Independent actual high-profile synthetic fixture clocks and motion' "$W/high-fixture-media.log" python3 "$CI/verify_high_fixture.py" --qualification-apk "$W/signed/test.apk" --out "$W/high-fixtures.json"
elif [[ "$MODE" == software-pair-cube3d-ui ]];then
  private_step 'Independent 3D editor typed grade, rejected LUT fixtures and stereo references' "$W/cube3d-ui-fixture.log" bash "$CUT/platform/android/tests/cube3dui/run-host.sh" "$W/signed/test.apk" "$W/cube3d-ui-fixture.json"
elif [[ "$MODE" == software-pair-cube3d ]];then
  private_step 'Independent trilinear RGB lattice charts and stereo reference' "$W/cube3d-fixture.log" bash "$CUT/platform/android/tests/cube3d/run-host.sh" "$W/signed/test.apk" "$W/cube3d-fixture.json"
elif [[ "$MODE" == software-pair-look-ui ]];then
  private_step 'Independent source color/audio and typed grade references' "$W/look-ui-fixture.log" bash "$CUT/platform/android/tests/lookui/run-host.sh" "$W/signed/test.apk" "$W/look-ui-fixture.json"
elif [[ "$MODE" == software-pair-look ]];then
  private_step 'Independent FFmpeg grade, 40 exact color charts, paired PCM and controls' "$W/look-fixture.log" bash "$CUT/platform/android/tests/look/run-host.sh" "$W/signed/test.apk" "$W/look-fixture.json"
elif [[ "$MODE" == software-pair || "$MODE" == software-pair-ui ]];then
  private_step 'Signed paired fixture actual AAC edit and independent PCM beacon controls' "$W/pair-fixture.log" bash "$CUT/platform/android/tests/run-paired-fixture-host.sh" "$W/signed/test.apk"
  # Stamp the tested APK, never paths, decoded PCM, assets or raw output.
  python3 - "$W/signing.json" "$W/paired-fixture.json" <<'VERIFY'
import json,pathlib,re,sys
h=json.loads(pathlib.Path(sys.argv[1]).read_text())["testSha256"]
if not re.fullmatch(r"[a-f0-9]{64}",h):raise ValueError("invalid private test identity")
with pathlib.Path(sys.argv[2]).open("x") as dst:json.dump({"testSha256":h,"actualReferenceVerified":True},dst,sort_keys=True)
VERIFY
fi
record fixture-media passed

# Normal official Ubuntu runtime dependency repair only when the actual loader
# exits 127 and every reported missing SONAME maps to this fixed reviewed map.
# Never trust arbitrary tool-output URLs or package names.
repair_loader(){
  local code="$1" log="$2" package
  [[ "$code" == 127 ]] || return 1
  if ! python3 "$CI/loader_packages.py" "$code" "$log" > "$W/runtime-packages";then return 1;fi
  local packages=()
  mapfile -t packages < "$W/runtime-packages"
  (("${#packages[@]}" > 0)) || return 1
  for package in "${packages[@]}";do
    case "$package" in libx11-6|libpulse0|libx11-xcb1|libxcb1|libgl1|libxkbcommon0) ;; *) return 1;;esac
  done
  timeout 180 sudo apt-get update > "$W/runtime-apt-update" 2>&1 &&
    timeout 180 sudo apt-get install -y --no-install-recommends "${packages[@]}" > "$W/runtime-apt-install" 2>&1
}
checked_runtime(){
  local log="$1" code
  shift
  if "$@" >"$log" 2>&1;then return 0;else code=$?;fi
  if repair_loader "$code" "$log";then "$@" >"$log" 2>&1;return $?;fi
  return "$code"
}
EMU="$ANDROID_HOME/emulator/emulator"
IMG="$ANDROID_HOME/system-images/android-34/default/x86_64"
ADB="$ANDROID_HOME/platform-tools/adb"
[[ -x "$EMU" && -x "$ADB" && -s "$IMG/system.img" && -x "$ANDROID_HOME/emulator/qemu/linux-x86_64/qemu-system-x86_64-headless" ]]
PHASE=kvm
checked_runtime "$W/emulator-version" timeout 30 "$EMU" -version || fail 'Official emulator launcher failed.'
grep -q '37\.4\.5\.0 (build_id 17302827)' "$W/emulator-version" || fail 'Actual emulator pin did not match.'
checked_runtime "$W/accel" timeout 30 "$EMU" -accel-check || fail 'Actual KVM hardware acceleration check failed.'
grep -Eqi 'KVM.*is installed and usable' "$W/accel" && ! grep -Eqi 'not usable|unusable' "$W/accel" || fail 'Emulator did not explicitly report usable KVM.'
record kvm passed

PHASE=boot
# Fresh private AVD and private local daemon exactly as proven by the reviewed
# OfflineBridge round5 job. Do not use -a, adb connect, sdkmanager or a phone.
export ANDROID_USER_HOME="$W/android-user" ANDROID_AVD_HOME="$W/avd" ANDROID_EMULATOR_HOME="$W/emulator-home"
export ANDROID_ADB_SERVER_PORT=5038 ADB_SERVER_SOCKET=tcp:localhost:5038
unset ANDROID_SDK_HOME ANDROID_I_WANT_MY_TCG ANDROID_SERIAL ADB_VENDOR_KEYS
mkdir -p "$ANDROID_USER_HOME" "$ANDROID_EMULATOR_HOME" "$ANDROID_AVD_HOME/CutCI.avd"
printf 'avd.ini.encoding=UTF-8\npath=%s\npath.rel=CutCI.avd\ntarget=android-34\n' "$ANDROID_AVD_HOME/CutCI.avd" > "$ANDROID_AVD_HOME/CutCI.ini"
cat > "$ANDROID_AVD_HOME/CutCI.avd/config.ini" <<'AVD'
AvdId=CutCI
avd.ini.encoding=UTF-8
avd.ini.displayname=CUT CI
abi.type=x86_64
tag.id=default
tag.display=Default
image.sysdir.1=system-images/android-34/default/x86_64/
PlayStore.enabled=false
hw.cpu.arch=x86_64
hw.cpu.ncore=2
hw.gpu.enabled=yes
hw.gpu.mode=swiftshader
hw.camera.front=none
hw.camera.back=none
hw.audioInput=no
hw.keyboard=yes
hw.ramSize=2048
hw.lcd.width=1080
hw.lcd.height=2160
hw.lcd.density=420
vm.heapSize=256
disk.dataPartition.size=4G
showDeviceFrame=no
AVD
# Refuse occupied ports and non-loopback resolution before starting our own daemon.
python3 - <<'PY'
import ipaddress,socket
sockets=[];seen=set()
try:
    for port in (5038,5584,5585):
        rows=socket.getaddrinfo('localhost',port,type=socket.SOCK_STREAM)
        if not rows or not all(ipaddress.ip_address(a[0]).is_loopback for _,_,_,_,a in rows):
            raise ValueError('existing non-loopback local resolution')
        for family,kind,proto,_,addr in rows:
            key=(family,addr)
            if key in seen:continue
            seen.add(key)
            s=socket.socket(family,kind,proto);sockets.append(s)
            if family==socket.AF_INET6:s.setsockopt(socket.IPPROTO_IPV6,socket.IPV6_V6ONLY,1)
            s.bind(addr)
except (OSError,ValueError):
    raise SystemExit('Private local emulator/ADB port occupied or unavailable.')
finally:
    for s in sockets:s.close()
PY
checked_runtime "$W/adb-start" timeout 30 "$ADB" start-server || fail 'Could not start private local ADB daemon.'
ADB_OWNED=true
checked_runtime "$W/adb-status" timeout 15 "$ADB" server-status || fail 'Private ADB daemon not responsive.'
timeout 15 "$ADB" devices > "$W/adb-before" 2>&1 || fail 'Could not inventory private empty daemon.'
python3 - "$W/adb-before" <<'PY'
import pathlib,sys
lines=[s.strip() for s in pathlib.Path(sys.argv[1]).read_text().splitlines() if s.strip()]
if lines!=['List of devices attached']:
    raise SystemExit('Unexpected preexisting ADB device or daemon output; refuse to continue.')
PY
launch_guest(){
  "$EMU" -avd CutCI -port 5584 -accel on -gpu swiftshader -feature -Vulkan \
    -no-window -no-audio -no-metrics -no-snapshot -wipe-data -no-boot-anim \
    > "$W/emulator.log" 2>&1 &
  EMUPID=$!
}
wait_guest(){
  local deadline=$((SECONDS+300)) code
  while ((SECONDS<deadline));do
    if ! kill -0 "$EMUPID" 2>/dev/null;then
      if wait "$EMUPID";then code=1;else code=$?;fi
      return "$code"
    fi
    if [[ "$(timeout 5 "$ADB" -s "$SERIAL" shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" == 1 ]] &&
       timeout 8 "$ADB" -s "$SERIAL" shell pm path android >/dev/null 2>&1;then return 0;fi
    sleep 2
  done
  return 124
}
launch_guest
if wait_guest;then :;else
  status=$?
  # One retry only for allowlisted host loader failure, no guest or KVM bypass.
  if repair_loader "$status" "$W/emulator.log";then launch_guest;wait_guest || fail 'Pinned guest did not boot after allowed host library repair.'
  else fail 'Pinned hardware-accelerated API34 guest failed to boot; no fallback allowed.';fi
fi
timeout 15 "$ADB" devices > "$W/adb-after" 2>&1 || fail 'Could not verify exact sole guest.'
python3 - "$W/adb-after" "$SERIAL" <<'PY'
import pathlib,sys
lines=[s.strip() for s in pathlib.Path(sys.argv[1]).read_text().splitlines() if s.strip()]
if len(lines)!=2 or lines[0]!='List of devices attached' or lines[1].split()!=[sys.argv[2],'device']:
    raise SystemExit('Expected exactly one explicitly created ready emulator.')
PY
adb_owned(){ timeout 15 "$ADB" -s "$SERIAL" "$@"; }
[[ "$(adb_owned shell getprop ro.kernel.qemu | tr -d '\r')" == 1 &&
   "$(adb_owned shell getprop ro.build.version.sdk | tr -d '\r')" == 34 &&
   "$(adb_owned shell getprop ro.product.cpu.abi | tr -d '\r')" == x86_64 &&
   "$(adb_owned shell getprop sys.boot_completed | tr -d '\r')" == 1 ]] || fail 'Actual booted owned guest did not match pinned API34 x86_64 emulator.'
adb_owned shell input keyevent KEYCODE_WAKEUP >/dev/null
adb_owned shell wm dismiss-keyguard >/dev/null
python3 - "$W/boot.json" <<'PY'
import json,pathlib,sys
pathlib.Path(sys.argv[1]).write_text(json.dumps({'emulator':'37.4.5.0 (build_id 17302827)','guestApi':34,'guestAbi':'x86_64','kernelQemu':True,'kvmUsable':True,'onlyOwnedGuest':True})+'\n')
PY
record boot passed

PHASE=instrumentation
export CUT_QA_ADB="$ADB" CUT_QA_SERIAL="$SERIAL" CUT_QA_REPORT="$W/qualification"
export CUT_QA_APP="$W/signed/app.apk" CUT_QA_TEST="$W/signed/test.apk"
CUT_QA_APP_SHA256="$(sha256sum "$CUT_QA_APP" | cut -d' ' -f1)";export CUT_QA_APP_SHA256
CUT_QA_TEST_SHA256="$(sha256sum "$CUT_QA_TEST" | cut -d' ' -f1)";export CUT_QA_TEST_SHA256
result=0
GATE="$CUT/qa/android/run-emulator-gate.sh"
if [[ "$MODE" == color-pilot-files ]];then GATE="$CUT/platform/android/pilot/tests/run-files-gate.sh";fi
if bash "$GATE" >"$W/qualification-run.log" 2>&1;then record instrumentation passed
else record instrumentation failed;result=1;fi

PHASE=source-after
python3 "$CI/source_manifest.py" --tree "$W/tree" --out "$W/source-after.json"
cmp -s "$W/source-before.json" "$W/source-after.json" || fail 'Reviewed source bytes, paths or modes changed during build/runtime.'
record source-after passed
if ((result!=0));then PHASE=instrumentation;exit "$result";fi
# EXIT trap writes strict aggregate verified marker result and refuses success
# unless actual native instrumentation plus signer/guest/source checks pass.
