#!/usr/bin/env bash
set -euo pipefail
HERE="$(cd -- "$(dirname -- "$0")" && pwd)"
: "${JAVA_HOME:?Set JAVA_HOME}"
: "${ANDROID_HOME:?Set Android SDK path}"
work="$(mktemp -d)"; trap 'rm -rf -- "$work"' EXIT
jar="$ANDROID_HOME/platforms/android-36/android.jar"
"$JAVA_HOME/bin/javac" --release 8 -cp "$jar" -d "$work" "$HERE/../src/main/java/org/geminert6/cut/NativeMedia.java" "$HERE/../src/main/java/org/geminert6/cut/AacEditProof.java" "$HERE/../src/main/java/org/geminert6/cut/AacCalibration.java" "$HERE/../src/main/java/org/geminert6/cut/AacOutputEdit.java" "$HERE/../src/main/java/org/geminert6/cut/AacPresentationClock.java" "$HERE/host/MediaContractTest.java" "$HERE/host/AacEditProofTest.java" "$HERE/host/AacOutputEditTest.java" "$HERE/host/AacPresentationClockTest.java"
"$JAVA_HOME/bin/java" -cp "$work:$jar" org.geminert6.cut.MediaContractTest
"$JAVA_HOME/bin/java" -cp "$work:$jar" org.geminert6.cut.AacEditProofTest
"$JAVA_HOME/bin/java" -cp "$work:$jar" org.geminert6.cut.AacOutputEditTest
"$JAVA_HOME/bin/java" -cp "$work:$jar" org.geminert6.cut.AacPresentationClockTest
(cd "$HERE/../bridge" && GOWORK=off GOTOOLCHAIN=local go test -count=10 ./... && GOWORK=off GOTOOLCHAIN=local go test -race ./... && GOWORK=off GOTOOLCHAIN=local go vet ./...)
