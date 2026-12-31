#!/usr/bin/env bash
set -euo pipefail
HERE="$(cd -- "$(dirname -- "$0")" && pwd)"
: "${JAVA_HOME:?Set JAVA_HOME}"
: "${ANDROID_HOME:?Set Android SDK path}"
work="$(mktemp -d)"; trap 'rm -rf -- "$work"' EXIT
jar="$ANDROID_HOME/platforms/android-36/android.jar"
"$JAVA_HOME/bin/javac" --release 8 -cp "$jar" -d "$work" "$HERE/../src/main/java/org/geminert6/cut/NativeMedia.java" "$HERE/host/MediaContractTest.java"
"$JAVA_HOME/bin/java" -cp "$work:$jar" org.geminert6.cut.MediaContractTest
(cd "$HERE/../bridge" && GOWORK=off GOTOOLCHAIN=local go test -count=10 ./... && GOWORK=off GOTOOLCHAIN=local go test -race ./... && GOWORK=off GOTOOLCHAIN=local go vet ./...)
