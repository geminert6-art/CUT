#!/usr/bin/env bash
# Pure classifier + existing exact parser contracts; no Android runtime.
set -euo pipefail
: "${JAVA_HOME:?explicit JDK}"
here="$(cd -- "$(dirname -- "$0")" && pwd -P)";w="$(mktemp -d)";trap 'rm -rf -- "$w"' EXIT
"$JAVA_HOME/bin/javac" --release 8 -d "$w" "$here/PilotCubeKind.java" "$here/PilotCubeKindHostTest.java" "$here/../tests/look/SoftwareCurve1D.java" "$here/../tests/cube3d/SoftwareCube3D.java"
"$JAVA_HOME/bin/java" -cp "$w" org.geminert6.cut.PilotCubeKindHostTest
