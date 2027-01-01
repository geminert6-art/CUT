#!/usr/bin/env bash
# Host only: no emulator, hardware codec, network or device storage access.
set -eu
: "${JAVA_HOME:?Set JAVA_HOME to a JDK}"
: "${ANDROID_HOME:?Set ANDROID_HOME to the local Android SDK}"
here="$(cd -- "$(dirname -- "$0")" && pwd)"
src="$here/../src/main/java/org/geminert6/cut"
android="$ANDROID_HOME/platforms/android-36/android.jar"
classes="$(mktemp -d)"
trap 'rm -rf -- "$classes"' EXIT
# Mirror the ordinary app's compile-time false look switch for host clock and plane tests.
printf 'package org.geminert6.cut; final class HighProfileQaBuild { static final boolean PAIRED_LOOK_QA=false; static final boolean COLOR_PILOT=false; }\n' > "$classes/HighProfileQaBuild.java"
"$JAVA_HOME/bin/javac" --release 8 -cp "$android" -d "$classes" "$classes/HighProfileQaBuild.java" \
  "$src/HighProfileClock.java" "$src/HighProfileCodecs.java" "$src/HighPairFormat.java" \
  "$src/HighProfilePlanes.java" "$src/HighProfileVideoRenderer.java" \
  "$here/host/HighProfileClockTest.java" "$here/host/HighProfilePlanesTest.java"
"$JAVA_HOME/bin/java" -cp "$classes:$android" org.geminert6.cut.HighProfileClockTest
"$JAVA_HOME/bin/java" -cp "$classes:$android" org.geminert6.cut.HighProfilePlanesTest
