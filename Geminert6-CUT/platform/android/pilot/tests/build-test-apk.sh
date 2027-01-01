#!/usr/bin/env bash
# Standalone test APK only. Never alters the Color Pilot app manifest or source.
set -euo pipefail
umask 077
: "${JAVA_HOME:?explicit JDK}" "${ANDROID_HOME:?Android SDK}" "${ANDROID_BUILD_TOOLS:?pinned build tools}"
[[ $# == 1 && "$1" == /* && ! -e "$1" ]]
out=$1;here="$(cd -- "$(dirname -- "$0")" && pwd -P)"
mkdir -m 700 "$out";w="$(mktemp -d)";trap 'rm -rf -- "$w"' EXIT
jar="$ANDROID_HOME/platforms/android-36/android.jar"
mkdir "$w/classes" "$w/dex" "$w/host"
"$JAVA_HOME/bin/javac" --release 8 -d "$w/host" "$here/DocumentRowSelection.java" "$here/DocumentRowSelectionHostTest.java" "$here/PickerCancellation.java" "$here/PickerCancellationHostTest.java" "$here/RootNavigation.java" "$here/RootNavigationHostTest.java" "$here/../../tests/lookui/ReviewLeaseTicket.java" "$here/ReviewLeaseTicketHostTest.java"
"$JAVA_HOME/bin/java" -cp "$w/host" org.geminert6.cut.colorpilot.qualification.DocumentRowSelectionHostTest
"$JAVA_HOME/bin/java" -cp "$w/host" org.geminert6.cut.colorpilot.qualification.PickerCancellationHostTest
"$JAVA_HOME/bin/java" -cp "$w/host" org.geminert6.cut.colorpilot.qualification.RootNavigationHostTest
"$JAVA_HOME/bin/java" -cp "$w/host" org.geminert6.cut.ReviewLeaseTicketHostTest
"$JAVA_HOME/bin/javac" --release 8 -cp "$jar" -d "$w/classes" "$here/FilesQualification.java" "$here/DocumentRowSelection.java" "$here/PickerCancellation.java" "$here/RootNavigation.java"
"$JAVA_HOME/bin/jar" --create --file "$w/test.jar" -C "$w/classes" .
"$ANDROID_BUILD_TOOLS/d8" --min-api 28 --lib "$jar" --output "$w/dex" "$w/test.jar"
"$ANDROID_BUILD_TOOLS/aapt2" link -I "$jar" --manifest "$here/AndroidManifest.xml" --min-sdk-version 28 --target-sdk-version 36 -o "$w/resource.apk"
python3 -B - "$w" <<'PY'
import pathlib,sys,zipfile
w=pathlib.Path(sys.argv[1])
with zipfile.ZipFile(w/"resource.apk") as source,zipfile.ZipFile(w/"test.apk","x") as dst:
 for row in source.infolist():dst.writestr(row,source.read(row.filename))
 entries=sorted((w/"dex").glob("classes*.dex"))
 assert len(entries)==1 and entries[0].name=="classes.dex"
 dst.write(entries[0],entries[0].name,compress_type=zipfile.ZIP_DEFLATED)
PY
"$ANDROID_BUILD_TOOLS/zipalign" -P 16 -f 4 "$w/test.apk" "$out/CUT-Color-Pilot-Files-qualification-unsigned.apk"
python3 -B "$here/verify_files_pair.py" --build-tools "$ANDROID_BUILD_TOOLS" --test "$out/CUT-Color-Pilot-Files-qualification-unsigned.apk" --unsigned-test
