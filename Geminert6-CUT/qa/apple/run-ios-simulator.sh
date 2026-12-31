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
 sim_cleanup=not-needed
 if [[ -n "$device" ]];then
  sim_cleanup=failed
  if [[ "$device" =~ ^[0-9A-Fa-f-]{36}$ ]];then
   xcrun simctl shutdown "$device" > "$W/simulator-shutdown.log" 2>&1 || :
   if xcrun simctl delete "$device" > "$W/simulator-delete.log" 2>&1;then sim_cleanup=passed;fi
  fi
 fi
 # Extract only bounded, allow-listed status categories and source positions.
 # Raw compiler/test logs are never printed or uploaded.
 python3 - "$rows" "$R/summary.json" "$GITHUB_SHA" "$rc" "$W" > "$W/report-diagnostics.log" 2>&1 <<'PYQA'
import json,pathlib,re,sys
rows,out,commit,rc,work=sys.argv[1:]
work=pathlib.Path(work)
status=dict(x.split('\t',1) for x in pathlib.Path(rows).read_text().splitlines())
names=['testExactRationalClockAndAudiblePadding','testNativePrivateJournalStartsReopensAndPacksEmptyPortable','testRealDecoderEncoderAndPortableRoundTrip','testSelectedPrivateCopyRejectsLinkAndNonFreshStage']
def log(name):
    p=work/name
    if not p.is_file():return ''
    with p.open('rb') as f:
        f.seek(max(0,p.stat().st_size-8*1024*1024))
        return f.read(8*1024*1024).decode(errors='replace')
raw=log('xcodebuild.log')
checks={n:bool(re.search(r'Test Case[^\n]*\b'+n+r'\b[^\n]*passed',raw)) for n in names}
started={n:bool(re.search(r'Test Case[^\n]*\b'+n+r'\b[^\n]*started',raw)) for n in names}
failed={n:bool(re.search(r'Test Case[^\n]*\b'+n+r'\b[^\n]*failed',raw)) for n in names}
failed_stage=next((k for k in ['source','tools','simulator','native-binding','native-fixtures','native-build','native-tests','source-after'] if status.get(k)=='failed'),'none')
logs={'native-binding':'binding.log','native-fixtures':'fixture.log','native-build':'xcodebuild-build.log','native-tests':'xcodebuild.log'}
diagnostic=log(logs[failed_stage]) if failed_stage in logs else ''
patterns=[
 ('swift-wrapper-declaration',r'property wrapper can only apply to a single variable|property wrapper can only be applied to a single variable'),
 ('swift-missing-symbol',r'cannot find [^\n]* in scope|cannot find type [^\n]*|use of unresolved identifier|cannot find operator'),
 ('swift-type-mismatch',r'cannot convert value of type|cannot convert return expression|cannot assign value of type|binary operator [^\n]* cannot be applied|conflicting arguments to generic parameter|type [^\n]* does not conform'),
 ('swift-argument-label',r'incorrect argument label|missing argument label|extra argument|missing argument for parameter|argument passed to call that takes no arguments|no exact matches'),
 ('swift-typecheck',r'unable to type-check this expression|could not infer|generic parameter [^\n]* could not be inferred|ambiguous use of'),
 ('swift-member',r'(?:value of type|type) [^\n]* has no member|has no accessible initializers|is inaccessible due to'),
 ('swift-availability',r'only available in iOS|unavailable in iOS|has been explicitly marked unavailable|is unavailable'),
 ('swift-throws',r'call can throw, but it is not marked with|operator can throw|throwing call'),
 ('swift-syntax',r'expected (?:expression|declaration|separator|argument|identifier|\x27}|\x27\))|consecutive statements|extraneous [^\n]* at top level'),
 ('swift-actor',r'actor-isolated|main actor-isolated|sendable|nonisolated'),
 ('bridge-header',r'failed to emit precompiled header|failed to import bridging header|could not build Objective-C module|bridging header [^\n]* error'),
 ('objc-selector',r'no known instance method for selector|unrecognized selector|no visible @interface|method [^\n]* not found'),
 ('framework-module',r'no such module|module [^\n]* not found|framework not found|no library for this platform|unable to find matching slice|ProcessXCFramework'),
 ('linker',r'undefined symbols for architecture|linker command failed|duplicate symbol|symbol\(s\) not found|building for [^\n]* but linking in object file'),
 ('signing',r'requires a development team|provisioning profile|code signing is required|CodeSign [^\n]* failed'),
 ('project',r'unable to open project|cannot be opened because|invalid project|project file cannot be parsed|unable to load contents of file list'),
 ('resources',r'compileassetcatalog|actool[^\n]*error|app icon set [^\n]* not found|multiple commands produce|unable to read input file'),
 ('destination',r'unable to find a destination|no destinations|failed to boot simulator|not compatible with this version'),
 ('module-download',r'module lookup disabled|checksum mismatch|missing go.sum entry|module [^\n]* not found|go: downloading [^\n]* failed|gomobile: [^\n]* failed'),
 ('fixture-generation',r'unknown encoder|error initializing output stream|invalid argument|ffmpeg[^\n]*error'),
 ('test-assertion',r'XCTAssert[^\n]* failed|failed - threw error|unexpected error'),
 ('test-launch',r'failed to launch|failed to install|test runner exited|early unexpected exit|test application crashed'),
 ('native-profile',r'only explicitly tagged Rec\.709|off the 48 kHz sample grid|native video decoder|AVC parameter set|AAC presentation|encoder rejected'),
 ('private-storage',r'new generation was not published|private stage is not|app-private directory|private store|operation not permitted')
]
allowed_files={'App.swift','DeskEngine.swift','Models.swift','NativeMedia.swift','PrivateFiles.swift','NativeQualificationTests.swift','CoreBridge.m','CoreBridge.h'}
locations=[]
kinds=set()
for line in diagnostic.splitlines():
    if len(line)>4096:continue
    # The public result contains only category identifiers, never message text.
    if not re.search(r'(^|[ :])(?:error|failed|fatal error):|XCTAssert[^\n]*failed|failed - threw error|cannot be opened|gomobile:|undefined symbols|linker command failed|failed to launch|failed to install|test runner exited|no such module|failed to boot',line,re.I):
        continue
    matches=[label for label,pattern in patterns if re.search(pattern,line,re.I)]
    kinds.update(matches or ['unclassified'])
    loc=re.search(r'(?:^|/)([A-Za-z]+\.(?:swift|m|h)):(\d{1,4})(?::(\d{1,3}))?:\s*(?:fatal )?error:',line)
    if loc and loc.group(1) in allowed_files:
        n=int(loc.group(2));c=int(loc.group(3) or 0)
        if 1<=n<=2000 and 0<=c<=512:
            item={'file':loc.group(1),'line':n,'column':c,'category':matches[0] if matches else 'unclassified'}
            if item not in locations and len(locations)<12:locations.append(item)
if failed_stage in logs and not kinds:kinds.add('unclassified')
success=int(rc)==0 and all(status.get(k)=='passed' for k in ['source','tools','simulator','native-binding','native-fixtures','native-build','native-tests','source-after']) and all(checks.values()) and not any(failed.values()) and '** TEST SUCCEEDED **' in raw
data={'scope':'Actual disposable Apple iOS simulator test only; no physical device certification or signing','sourceCommit':commit,'phases':status,'observedTestPasses':checks,'observedTestStarts':started,'observedTestFailures':failed,'diagnostics':{'failedStage':failed_stage,'categories':sorted(kinds)[:24],'locations':locations},'passed':success}
pathlib.Path(out).write_text(json.dumps(data,sort_keys=True,indent=2)+'\n')
sys.exit(0 if success else 1)
PYQA
 report_rc=$?
 # Go defaults to a read-only module cache. Its own clean command removes it
 # without chmodding shared user files. Pin both location variables to this
 # job's mktemp tree, never a global module cache.
 cache_cleanup=not-needed
 if [[ -d "$W/gopath/pkg/mod" ]];then
  cache_cleanup=failed
  if [[ ! -L "$W/gopath" && ! -L "$W/gopath/pkg" && ! -L "$W/gopath/pkg/mod" ]] &&
   (cd "$RUNNER_TEMP" && GOMODCACHE="$W/gopath/pkg/mod" GOPATH="$W/gopath" GOENV=off GOWORK=off GOTOOLCHAIN=local go clean -modcache) > "$W/modcache-clean.log" 2>&1;then
   cache_cleanup=passed
  fi
 fi
 scratch_cleanup=failed
 if [[ -d "$W" && ! -L "$W" && "$W" == "$RUNNER_TEMP"/cut-ios-ci.* && "$(dirname "$W")" = "$RUNNER_TEMP" ]] &&
  cd "$RUNNER_TEMP" && rm -rf -- "$W" >/dev/null 2>&1;then scratch_cleanup=passed;fi
 # Cleanup status is part of the final aggregate. Never leak failed rm paths
 # or mark the entire job passed if data cleanup or result reporting failed.
 python3 - "$R/summary.json" "$sim_cleanup" "$cache_cleanup" "$scratch_cleanup" "$report_rc" "$GITHUB_SHA" 2>/dev/null <<'PYCLEAN'
import json,pathlib,sys
path=pathlib.Path(sys.argv[1]);sim,cache,scratch,report,commit=sys.argv[2:]
try:data=json.loads(path.read_text())
except (OSError,ValueError):
    names=['testExactRationalClockAndAudiblePadding','testNativePrivateJournalStartsReopensAndPacksEmptyPortable','testRealDecoderEncoderAndPortableRoundTrip','testSelectedPrivateCopyRejectsLinkAndNonFreshStage']
    data={'scope':'Actual disposable Apple iOS simulator test only; no physical device certification or signing','sourceCommit':commit,'phases':{},'observedTestPasses':dict.fromkeys(names,False),'observedTestStarts':dict.fromkeys(names,False),'observedTestFailures':dict.fromkeys(names,False),'diagnostics':{'failedStage':'report-generation','categories':['report-generation-failed'],'locations':[]},'passed':False}
data['cleanup']={'simulator':sim,'goModuleCache':cache,'scratch':scratch}
data['passed']=bool(data['passed'] and int(report)==0 and sim!='failed' and cache!='failed' and scratch=='passed')
path.write_text(json.dumps(data,sort_keys=True,indent=2)+'\n');print(json.dumps(data,sort_keys=True))
sys.exit(0 if data['passed'] else 1)
PYCLEAN
 final_rc=$?
 if ((rc!=0));then exit "$rc";fi;exit "$final_rc"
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
export GOPATH="$W/gopath" GOMODCACHE="$W/gopath/pkg/mod" GOCACHE="$W/gocache" PATH="$W/gopath/bin:$PATH" GOENV=off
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
xcrun simctl boot "$device" > "$W/simulator-boot.log" 2>&1;python3 - "$device" > "$W/simulator-bootstatus.log" 2>&1 <<'PY'
import subprocess,sys
subprocess.run(['xcrun','simctl','bootstatus',sys.argv[1],'-b'],check=True,timeout=300)
PY
record simulator passed
cd "$W/tree/Geminert6-CUT"
# Split the original opaque build-and-test operation into real stages, using
# the same native binding, fixtures, Xcode project, disposable destination,
# signing prohibition and unmodified test cases.
phase=native-binding
echo "native-binding: checking"
bash platform/ios/tools/build-binding.sh > "$W/binding.log" 2>&1
record native-binding passed
phase=native-fixtures
echo "native-fixtures: checking"
bash platform/ios/tools/make-fixtures.sh platform/ios/Tests/GeneratedFixtures > "$W/fixture.log" 2>&1
record native-fixtures passed
xcode_args=(-project platform/ios/CUT.xcodeproj -scheme CUT -configuration Debug -sdk iphonesimulator -destination "platform=iOS Simulator,id=$device" -derivedDataPath "$W/derived" -parallel-testing-enabled NO CODE_SIGNING_ALLOWED=NO)
phase=native-build
echo "native-build: checking"
xcodebuild "${xcode_args[@]}" build-for-testing > "$W/xcodebuild-build.log" 2>&1
record native-build passed
phase=native-tests
echo "native-tests: checking"
xcodebuild "${xcode_args[@]}" test-without-building > "$W/xcodebuild.log" 2>&1
record native-tests passed
phase=source-after
python3 - "$W/tree" "$W/before.json" <<'PY'
import hashlib,json,pathlib,sys
r=pathlib.Path(sys.argv[1]);before=json.loads(pathlib.Path(sys.argv[2]).read_text());assert all((r/k).is_file() and hashlib.sha256((r/k).read_bytes()).hexdigest()==v for k,v in before.items())
PY
record source-after passed
