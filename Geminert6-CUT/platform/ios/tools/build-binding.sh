#!/usr/bin/env bash
# Requires already-installed Xcode, Go and pinned gomobile/gobind. No account,
# provisioning profile, sign-in, download, or signing in this script.
set -euo pipefail
HERE="$(cd "$(dirname "$0")/.." && pwd -P)"
if test "$(uname -s)" != Darwin; then
 echo "Apple native framework requires macOS with Xcode and iPhoneOS/iPhoneSimulator SDKs. Not built." >&2;exit 2
fi
command -v xcodebuild >/dev/null;command -v xcrun >/dev/null;command -v go >/dev/null;command -v gomobile >/dev/null;command -v gobind >/dev/null
xcrun --sdk iphoneos --show-sdk-version >/dev/null;xcrun --sdk iphonesimulator --show-sdk-version >/dev/null
OUT="$HERE/Native/Cutnative.xcframework"
test ! -e "$OUT" || { echo "Framework destination exists; use a fresh checkout/build location." >&2;exit 1; }
mkdir -p "$(dirname "$OUT")"
WRK="$(mktemp -d /tmp/cut-ios.XXXXXXXX)";trap 'rm -rf -- "$WRK"' EXIT
WRK="$(cd "$WRK" && pwd -P)"
mkdir "$WRK/arm" "$WRK/intel" "$WRK/union"
cd "$HERE/../android/bridge"
export GOWORK=off GOTOOLCHAIN=local GOFLAGS="-mod=mod -buildvcs=false"
EXPECTED=v0.0.0-20261210021432-8278c22f72ca
test "$(go list -m -f '{{.Version}}' golang.org/x/mobile)" = "$EXPECTED"
# Explicitly reject a different preinstalled gobind/gomobile tool. No implicit
# gomobile init (would install a latest, unpinned tool).
for program in gomobile gobind; do
 go version -m "$(command -v "$program")" | grep -F "$EXPECTED" >/dev/null || { echo "$program is not the pinned tool; install the module's specified version." >&2;exit 2; }
done
go mod verify
# gomobile's pinned framework packaging can attempt to pass the same two
# simulator architecture folders twice. Build independently, lipo actual
# simulator libraries, then form a universal simulator XCFramework.
common=(-iosversion=17.0 -trimpath '-ldflags=-s -w -buildid=')
gomobile bind -target=ios/arm64,iossimulator/arm64 "${common[@]}" -o "$WRK/arm/Cutnative.xcframework" .
gomobile bind -target=iossimulator/amd64 "${common[@]}" -o "$WRK/intel/Cutnative.xcframework" .
a="$WRK/arm/Cutnative.xcframework/ios-arm64-simulator/Cutnative.framework"
b="$WRK/intel/Cutnative.xcframework/ios-x86_64-simulator/Cutnative.framework"
diff -qr "$a/Headers" "$b/Headers";diff -qr "$a/Modules" "$b/Modules"
ditto "$a" "$WRK/union/Cutnative.framework"
xcrun lipo -create "$a/Cutnative" "$b/Cutnative" -output "$WRK/combined"
mv "$WRK/combined" "$WRK/union/Cutnative.framework/Cutnative"
xcodebuild -create-xcframework -framework "$WRK/arm/Cutnative.xcframework/ios-arm64/Cutnative.framework" -framework "$WRK/union/Cutnative.framework" -output "$WRK/Cutnative.xcframework"
ditto "$WRK/Cutnative.xcframework" "$OUT"
echo "Built static local Cutnative.xcframework; no app or device qualification implied."
