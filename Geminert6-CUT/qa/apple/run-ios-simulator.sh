#!/usr/bin/env bash
# Owner-dispatched standard public GitHub runner only. No Apple account,
# signing, physical device, paid runner, private media or release upload.
set -euo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" = true && "${RUNNER_ENVIRONMENT:-}" = github-hosted && "${GITHUB_REPOSITORY:-}" = geminert6-art/CUT && "${GITHUB_ACTOR:-}" = "${GITHUB_REPOSITORY_OWNER:-}" && "${GITHUB_EVENT_NAME:-}" = workflow_dispatch && "${RUNNER_OS:-}" = macOS ]] || { echo 'Refusing outside the reviewed owner CI runner';exit 2; }
: "${RUNNER_TEMP:?}" "${GITHUB_WORKSPACE:?}" "${GITHUB_SHA:?}"
R="$RUNNER_TEMP/cut-ios-summary";mkdir -m 700 "$R"
W="$(mktemp -d "$RUNNER_TEMP/cut-ios-ci.XXXXXXXX")";rows="$W/phases.tsv";touch "$rows";device=;phase=source
record(){ printf '%s\t%s\n' "$1" "$2" >> "$rows"; echo "$1: $2"; }
cleanup(){
 rc=$?;trap - EXIT;set +e
 if ((rc!=0));then record "$phase" failed;fi
 if [[ -n "$device" ]];then xcrun simctl shutdown "$device" >/dev/null 2>&1 || :;xcrun simctl delete "$device" >/dev/null 2>&1 || :;fi
 python3 - "$rows" "$R/summary.json" "$GITHUB_SHA" "$rc" "$W/xcodebuild.log" <<'PY'
import json,pathlib,re,sys
rows,out,commit,rc,log=sys.argv[1:];status=dict(x.split('\t',1) for x in pathlib.Path(rows).read_text().splitlines());names=['testExactRationalClockAndAudiblePadding','testNativePrivateJournalStartsReopensAndPacksEmptyPortable','testRealDecoderEncoderAndPortableRoundTrip','testSelectedPrivateCopyRejectsLinkAndNonFreshStage'];p=pathlib.Path(log);raw=p.read_text(errors='replace') if p.is_file() else '';checks={n:bool(re.search(r'Test Case[^\n]*\b'+n+r'\b[^\n]*passed',raw)) for n in names};success=int(rc)==0 and all(status.get(k)=='passed' for k in ['source','tools','simulator','native-tests','source-after']) and all(checks.values()) and '** TEST SUCCEEDED **' in raw;data={'scope':'Actual disposable Apple iOS simulator test only; no physical device certification or signing','sourceCommit':commit,'phases':status,'observedTestPasses':checks,'passed':success};pathlib.Path(out).write_text(json.dumps(data,sort_keys=True,indent=2)+'\n');print(json.dumps(data,sort_keys=True));sys.exit(0 if success else 1)
PY
 report_rc=$?;rm -rf -- "$W";if ((rc!=0));then exit "$rc";fi;exit "$report_rc"
}
trap cleanup EXIT
cd "$GITHUB_WORKSPACE";[[ "$(git rev-parse HEAD)" = "$GITHUB_SHA" && -z "$(git status --porcelain --untracked-files=all)" ]]
# Tracked ordinary source only; build in fresh runner checkout, never original user data.
git archive --format=tar "$GITHUB_SHA" -- Geminert6-CUT Geminert6-Suite-Format > "$W/source.tar"
mkdir "$W/tree"; (umask 022;tar -xf "$W/source.tar" -C "$W/tree")
python3 - "$W/tree" "$W/before.json" <<'PY'
import hashlib,json,pathlib,stat,sys
r=pathlib.Path(sys.argv[1]);files={}
for p in sorted(r.rglob('*')):
 if p.is_symlink():raise SystemExit('Unexpected source link')
 if p.is_file():files[p.relative_to(r).as_posix()]=hashlib.sha256(p.read_bytes()).hexdigest()
pathlib.Path(sys.argv[2]).write_text(json.dumps(files,sort_keys=True))
PY
record source passed
phase=tools
# Fixed-name prerequisite diagnostics only; no raw package, SDK, or compiler
# output escapes the private scratch directory into public runner logs.
tool_check(){
 local name="$1";shift
 echo "tools/$name: checking"
 if "$@" > "$W/tool-$name.log" 2>&1;then echo "tools/$name: passed"
 else echo "tools/$name: failed";return 1;fi
}
pinned_go(){ [[ "$(go env GOVERSION)" = go1.27.5 ]]; }
media_tools_usable(){
 command -v ffmpeg >/dev/null && command -v ffprobe >/dev/null || return 1
 ffmpeg -hide_banner -encoders > "$W/ffmpeg-encoders.log" 2>&1 || return 1
 grep -Eq '[[:space:]]libx264[[:space:]]' "$W/ffmpeg-encoders.log" &&
 grep -Eq '[[:space:]]aac[[:space:]]' "$W/ffmpeg-encoders.log" &&
 ffprobe -version > "$W/ffprobe-version.log" 2>&1
}
prepare_media_tools(){
 # macos-26 runner images do not list FFmpeg. Install only the development
 # fixture generator if the existing tools cannot satisfy the codec check.
 if media_tools_usable;then return 0;fi
 command -v brew >/dev/null || return 1
 HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ANALYTICS=1 HOMEBREW_NO_INSTALL_CLEANUP=1 \
  brew install --formula ffmpeg@8 > "$W/ffmpeg-install.log" 2>&1 || return 1
 local prefix
 prefix="$(brew --prefix ffmpeg@8)" || return 1
 [[ -x "$prefix/bin/ffmpeg" && -x "$prefix/bin/ffprobe" ]] || return 1
 export PATH="$prefix/bin:$PATH"
 media_tools_usable
}
tool_check go-version pinned_go
tool_check fixture-tools prepare_media_tools
tool_check xcode xcodebuild -version
tool_check simulator-sdk xcrun --sdk iphonesimulator --show-sdk-version
tool_check device-sdk xcrun --sdk iphoneos --show-sdk-version
export GOPATH="$W/gopath" GOCACHE="$W/gocache" PATH="$W/gopath/bin:$PATH" GOENV=off
pin=v0.0.0-20261210021432-8278c22f72ca
tool_check gomobile-install go install golang.org/x/mobile/cmd/gomobile@"$pin" golang.org/x/mobile/cmd/gobind@"$pin"
tool_check gomobile command -v gomobile
tool_check gobind command -v gobind
record tools passed
phase=simulator
# Select supported already-installed runtime/type then create fresh own guest.
xcrun simctl list -j > "$W/sim-list.json"
selection="$(python3 - "$W/sim-list.json" <<'PY'
import json,pathlib,sys
x=json.loads(pathlib.Path(sys.argv[1]).read_text());r=[i for i in x['runtimes'] if i.get('isAvailable') and '.iOS-' in i['identifier']];d=[i for i in x['devicetypes'] if i.get('productFamily')=='iPhone' and ('iPhone 17' in i['name'] or 'iPhone 16' in i['name'])];assert r and d;runtime=max(r,key=lambda v:tuple(int(x) for x in v['version'].split('.')));device=next((i for i in d if i['name']=='iPhone 17'), d[0]);print(device['identifier'],runtime['identifier'])
PY
)"
read -r dtype runtime <<< "$selection";device="$(xcrun simctl create 'CUT Disposable QA' "$dtype" "$runtime")";[[ "$device" =~ ^[0-9A-Fa-f-]{36}$ ]]
xcrun simctl boot "$device";python3 - "$device" <<'PY'
import subprocess,sys
subprocess.run(['xcrun','simctl','bootstatus',sys.argv[1],'-b'],check=True,timeout=300)
PY
record simulator passed
phase=native-tests
export CUT_IOS_RUN_TESTS=1 CUT_IOS_SIMULATOR_UDID="$device" CUT_IOS_DERIVED="$W/derived"
cd "$W/tree/Geminert6-CUT"
bash platform/ios/tools/build-simulator.sh > "$W/xcodebuild.log" 2>&1
record native-tests passed
phase=source-after
python3 - "$W/tree" "$W/before.json" <<'PY'
import hashlib,json,pathlib,sys
r=pathlib.Path(sys.argv[1]);before=json.loads(pathlib.Path(sys.argv[2]).read_text());assert all((r/k).is_file() and hashlib.sha256((r/k).read_bytes()).hexdigest()==v for k,v in before.items())
PY
record source-after passed
