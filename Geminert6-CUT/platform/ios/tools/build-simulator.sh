#!/usr/bin/env bash
set -euo pipefail
HERE="$(cd "$(dirname "$0")/.." && pwd -P)"
if test "$(uname -s)" != Darwin; then
 echo "CUT iOS native tests require a Mac with supported Xcode and installed simulator runtime. Not run." >&2;exit 2
fi
: "${CUT_IOS_DERIVED:?Choose a fresh derived build directory}"
test ! -e "$CUT_IOS_DERIVED" || { echo 'Choose a fresh derived build directory.' >&2;exit 1; }
if test ! -d "$HERE/Native/Cutnative.xcframework";then "$HERE/tools/build-binding.sh";fi
if test ! -d "$HERE/Tests/GeneratedFixtures";then "$HERE/tools/make-fixtures.sh" "$HERE/Tests/GeneratedFixtures";fi
case "${CUT_IOS_RUN_TESTS:-0}" in
 0) action=build-for-testing;destination='generic/platform=iOS Simulator';;
 1) action=test;: "${CUT_IOS_SIMULATOR_UDID:?Choose a disposable installed simulator UDID}";destination="platform=iOS Simulator,id=$CUT_IOS_SIMULATOR_UDID";;
 *) echo "CUT_IOS_RUN_TESTS must be 0 or 1." >&2;exit 2;;
esac
xcodebuild -project "$HERE/CUT.xcodeproj" -scheme CUT -configuration Debug -sdk iphonesimulator -destination "$destination" -derivedDataPath "$CUT_IOS_DERIVED" -parallel-testing-enabled NO CODE_SIGNING_ALLOWED=NO "$action"
