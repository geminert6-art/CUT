#!/usr/bin/env bash
# Builds actual native Java + Go APK, not a WebView wrapper. No signing,
# installation, credentials, paid API or external download performed here.
set -euo pipefail
# Reject a pilot/qualification combination before touching SDK/toolchain,
# creating an output directory, or building any synthetic fixtures.
case "${CUT_ANDROID_COLOR_PILOT:-0}" in
 0) ;;
 1) [[ "${CUT_ANDROID_WITH_TESTS:-0}" == 0 && "${CUT_ANDROID_HIGH_FIXTURES:-0}" == 0 && "${CUT_ANDROID_SOFTWARE_UI_QA:-0}" == 0 && "${CUT_ANDROID_PAIRED_AV_QA:-0}" == 0 &&
       "${CUT_ANDROID_PAIRED_UI_QA:-0}" == 0 && "${CUT_ANDROID_PAIRED_LOOK_QA:-0}" == 0 && "${CUT_ANDROID_PAIRED_LOOK_UI_QA:-0}" == 0 &&
       "${CUT_ANDROID_PAIRED_CUBE3D_QA:-0}" == 0 && "${CUT_ANDROID_PAIRED_CUBE3D_UI_QA:-0}" == 0 ]] || {
         echo 'Color Pilot cannot be combined with synthetic QA builds.' >&2;exit 1; } ;;
 *) echo 'Unknown Color Pilot build flag.' >&2;exit 1 ;;
esac
# A fixed-vocabulary build location marker, emitted only for the editable
# disposable QA lane and consumed from private logs. No command or path.
BUILD_STAGE=setup
work=
finish_build(){
    local rc=$?
    trap - EXIT
    if [[ -n "$work" ]];then
        if ! rm -rf -- "$work";then
            if ((rc==0));then rc=1;BUILD_STAGE=cleanup;fi
        fi
    fi
    if [[ "${CUT_ANDROID_PAIRED_LOOK_UI_QA:-0}" == 1 || "${CUT_ANDROID_PAIRED_CUBE3D_UI_QA:-0}" == 1 ]];then
        if ((rc==0));then printf 'CUT_LOOK_UI_BUILD_V1 stage=complete result=passed\n' >&2
        else printf 'CUT_LOOK_UI_BUILD_V1 stage=%s result=failed\n' "$BUILD_STAGE" >&2;fi
    fi
    exit "$rc"
}
trap finish_build EXIT
HERE="$(cd -- "$(dirname -- "$0")" && pwd)"
: "${JAVA_HOME:?Set JAVA_HOME to JDK 17+}"
: "${ANDROID_HOME:?Set ANDROID_HOME to installed Android SDK}"
: "${ANDROID_NDK_HOME:?Set ANDROID_NDK_HOME to a compatible NDK (r28 tested for compilation)}"
: "${CUT_ANDROID_OUT:?Choose a new output directory}"
BT="${ANDROID_BUILD_TOOLS:-$ANDROID_HOME/build-tools/36.0.0}"
ANDROID_JAR="$ANDROID_HOME/platforms/android-36/android.jar"
for check in "$JAVA_HOME/bin/javac" "$JAVA_HOME/bin/jar" "$BT/aapt2" "$BT/d8" "$BT/zipalign" "$ANDROID_JAR" "$ANDROID_NDK_HOME/source.properties"; do test -e "$check" || { echo "Missing build input: $check" >&2;exit 1;}; done
command -v gomobile >/dev/null; command -v go >/dev/null
test ! -e "$CUT_ANDROID_OUT" || { echo 'Choose a new output directory' >&2;exit 1;}
mkdir -p "$CUT_ANDROID_OUT"; OUT="$(cd -- "$CUT_ANDROID_OUT" && pwd)"
work="$(mktemp -d)"
BUILD_STAGE=native-bridge
export PATH="$JAVA_HOME/bin:$PATH" ANDROID_SDK_ROOT="$ANDROID_HOME" GOWORK=off GOTOOLCHAIN=local
# Target arm64 and x86_64 (emulator test ABI). No local SDK mutation.
export GOFLAGS="-mod=mod -buildvcs=false"
(cd "$HERE/bridge" && gomobile bind -target="${CUT_ANDROID_TARGETS:-android/arm64,android/amd64}" -androidapi 28 -o "$work/cutnative.aar" .)
unzip -p "$work/cutnative.aar" classes.jar > "$work/bridge.jar"
BUILD_STAGE=app-config
"$BT/aapt2" compile --dir "$HERE/src/main/res" -o "$work/res.zip"
mkdir -p "$work/gen/org/geminert6/cut" "$work/java" "$work/dex"
QA_EDITOR="${CUT_ANDROID_SOFTWARE_UI_QA:-0}"
case "$QA_EDITOR" in
  0) QA_BOOL=false; APP_MANIFEST="$HERE/src/main/AndroidManifest.xml" ;;
  1)
    [[ "${CUT_ANDROID_WITH_TESTS:-0}" == 1 && "${CUT_ANDROID_HIGH_FIXTURES:-0}" == 0 ]] || {
      echo 'Software-only UI is restricted to a separate base-fixture qualification APK build.' >&2;exit 1; }
    QA_BOOL=true;APP_MANIFEST="$work/software-ui-manifest.xml"
    python3 - "$HERE/src/main/AndroidManifest.xml" "$APP_MANIFEST" <<'PYMANIFEST'
from pathlib import Path
import sys
src=Path(sys.argv[1]).read_text()
assert src.count(" </application>")==1
provider='  <provider android:name=".SoftwareUiFixtureProvider" android:authorities="org.geminert6.cut.qa.fixture" android:exported="false" android:grantUriPermissions="false"/>\n'
Path(sys.argv[2]).write_text(src.replace(" </application>",provider+" </application>"))
PYMANIFEST
    ;;
  *) echo 'Unknown software-only UI qualification flag.' >&2;exit 1 ;;
esac
PAIR_QA="${CUT_ANDROID_PAIRED_AV_QA:-0}"
PAIR_BOOL=false
case "$PAIR_QA" in
    0) ;;
    1) [[ "${CUT_ANDROID_WITH_TESTS:-0}" == 1 && "$QA_EDITOR" == 0 && "${CUT_ANDROID_HIGH_FIXTURES:-0}" == 0 ]] || { echo 'Paired AV requires its own disposable base-fixture qualification APK.' >&2;exit 1; };PAIR_BOOL=true ;;
    *) echo 'Unknown paired AV QA flag' >&2;exit 1 ;;
esac
PAIR_EDITOR="${CUT_ANDROID_PAIRED_UI_QA:-0}"
PAIR_EDITOR_BOOL=false
case "$PAIR_EDITOR" in
  0) ;;
  1) [[ "${CUT_ANDROID_WITH_TESTS:-0}" == 1 && "$PAIR_QA" == 0 && "$QA_EDITOR" == 0 && "${CUT_ANDROID_HIGH_FIXTURES:-0}" == 0 ]] || {
        echo 'The paired editor requires its own isolated base-fixture test build.' >&2;exit 1; }
     PAIR_BOOL=true;PAIR_EDITOR_BOOL=true;APP_MANIFEST="$work/paired-editor-manifest.xml"
     python3 "$HERE/tests/qaapp/paired_editor_manifest.py" app "$HERE/src/main/AndroidManifest.xml" "$APP_MANIFEST" ;;
  *) echo 'Unknown paired UI flag.' >&2;exit 1 ;;
esac
PAIR_LOOK="${CUT_ANDROID_PAIRED_LOOK_QA:-0}"
PAIR_LOOK_BOOL=false
case "$PAIR_LOOK" in
  0) ;;
  1) [[ "${CUT_ANDROID_WITH_TESTS:-0}" == 1 && "$PAIR_QA" == 0 && "$PAIR_EDITOR" == 0 && "$QA_EDITOR" == 0 && "${CUT_ANDROID_HIGH_FIXTURES:-0}" == 0 ]] || {
       echo 'Curve QA requires a separate bounded test APK, without other qualification modes.' >&2; exit 1; }
     PAIR_BOOL=true;PAIR_LOOK_BOOL=true ;;
  *) echo 'Unknown paired curve QA flag.' >&2;exit 1 ;;
esac
LOOK_UI="${CUT_ANDROID_PAIRED_LOOK_UI_QA:-0}"
LOOK_UI_BOOL=false
case "$LOOK_UI" in
  0) ;;
  1) [[ "${CUT_ANDROID_WITH_TESTS:-0}" == 1 && "$PAIR_QA" == 0 && "$PAIR_EDITOR" == 0 && "$PAIR_LOOK" == 0 && "$QA_EDITOR" == 0 && "${CUT_ANDROID_HIGH_FIXTURES:-0}" == 0 ]] || {
       echo 'Editable curve QA requires its own isolated base-fixture test build.' >&2;exit 1; }
     PAIR_BOOL=true;PAIR_LOOK_BOOL=true;LOOK_UI_BOOL=true;APP_MANIFEST="$work/look-editor-manifest.xml"
     python3 "$HERE/tests/lookui/look_manifest.py" app "$HERE/src/main/AndroidManifest.xml" "$APP_MANIFEST" ;;
  *) echo 'Unknown editable curve QA flag.' >&2;exit 1 ;;
esac
CUBE3D="${CUT_ANDROID_PAIRED_CUBE3D_QA:-0}"
CUBE3D_BOOL=false
case "$CUBE3D" in
  0) ;;
  1) [[ "${CUT_ANDROID_WITH_TESTS:-0}" == 1 && "$PAIR_QA" == 0 && "$PAIR_EDITOR" == 0 && "$PAIR_LOOK" == 0 && "$LOOK_UI" == 0 && "$QA_EDITOR" == 0 && "${CUT_ANDROID_HIGH_FIXTURES:-0}" == 0 ]] || {
       echo '3D RGB lattice requires its own isolated synthetic QA build.' >&2;exit 1; }
     PAIR_BOOL=true;PAIR_LOOK_BOOL=true;CUBE3D_BOOL=true ;;
  *) echo 'Unknown isolated 3D look QA flag.' >&2;exit 1 ;;
esac
CUBE_UI="${CUT_ANDROID_PAIRED_CUBE3D_UI_QA:-0}"
CUBE_UI_BOOL=false
case "$CUBE_UI" in
 0) ;;
 1) [[ "${CUT_ANDROID_WITH_TESTS:-0}" == 1 && "$PAIR_QA" == 0 && "$PAIR_EDITOR" == 0 && "$PAIR_LOOK" == 0 && "$LOOK_UI" == 0 && "$CUBE3D" == 0 && "$QA_EDITOR" == 0 && "${CUT_ANDROID_HIGH_FIXTURES:-0}" == 0 ]] || {
      echo 'Editable 3D curve requires its own isolated QA build.' >&2;exit 1; }
    PAIR_BOOL=true;PAIR_LOOK_BOOL=true;LOOK_UI_BOOL=true;CUBE3D_BOOL=true;CUBE_UI_BOOL=true;APP_MANIFEST="$work/cube3d-editor-manifest.xml"
    python3 "$HERE/tests/lookui/look_manifest.py" app "$HERE/src/main/AndroidManifest.xml" "$APP_MANIFEST" ;;
 *) echo 'Unknown editable 3D look QA flag.' >&2;exit 1 ;;
esac
PILOT="${CUT_ANDROID_COLOR_PILOT:-0}"
PILOT_BOOL=false
APP_APK_NAME=CUT-android-unsigned.apk
case "$PILOT" in
 0) ;;
 1) [[ "${CUT_ANDROID_WITH_TESTS:-0}" == 0 && "$QA_EDITOR" == 0 && "$PAIR_QA" == 0 && "$PAIR_EDITOR" == 0 && "$PAIR_LOOK" == 0 && "$LOOK_UI" == 0 && "$CUBE3D" == 0 && "$CUBE_UI" == 0 && "${CUT_ANDROID_HIGH_FIXTURES:-0}" == 0 ]] || {
      echo 'Color Pilot is a distinct non-QA, no-fixture, nonproduction candidate build.' >&2;exit 1; }
    PILOT_BOOL=true;APP_APK_NAME=CUT-Color-Pilot-android-unsigned.apk;APP_MANIFEST="$work/color-pilot-manifest.xml"
    python3 "$HERE/pilot/color_pilot_manifest.py" "$HERE/src/main/AndroidManifest.xml" "$APP_MANIFEST" ;;
 *) echo 'Unknown Color Pilot build flag.' >&2;exit 1 ;;
esac
printf 'package org.geminert6.cut;\nfinal class HighProfileQaBuild { static final boolean SOFTWARE_EDITOR_QA = %s; static final boolean PAIRED_AV_QA = %s; static final boolean PAIRED_EDITOR_QA = %s; static final boolean PAIRED_LOOK_QA = %s; static final boolean PAIRED_LOOK_EDITOR_QA = %s; static final boolean PAIRED_CUBE3D_QA = %s; static final boolean PAIRED_CUBE3D_EDITOR_QA = %s; static final boolean COLOR_PILOT = %s; }\n' "$QA_BOOL" "$PAIR_BOOL" "$PAIR_EDITOR_BOOL" "$PAIR_LOOK_BOOL" "$LOOK_UI_BOOL" "$CUBE3D_BOOL" "$CUBE_UI_BOOL" "$PILOT_BOOL" > "$work/gen/org/geminert6/cut/HighProfileQaBuild.java"
"$BT/aapt2" link -I "$ANDROID_JAR" --manifest "$APP_MANIFEST" --java "$work/gen" --min-sdk-version 28 --target-sdk-version 36 -o "$work/resources.apk" "$work/res.zip"
mapfile -d '' java_src < <(find "$HERE/src/main/java" "$work/gen" -name '*.java' -print0)
if [[ "$CUBE3D" == 1 || "$CUBE_UI" == 1 || "$PILOT" == 1 ]];then java_src+=("$HERE/tests/cube3d/SoftwareCube3D.java" "$HERE/tests/cube3d/Cube3DRender.java");fi
if [[ "$PAIR_LOOK" == 1 || "$LOOK_UI" == 1 || "$PILOT" == 1 ]];then java_src+=("$HERE/tests/look/SoftwareCurve1D.java" "$HERE/tests/qaapp/PairedCurveRender.java");fi
if [[ "$QA_EDITOR" == 1 ]];then java_src+=("$HERE/tests/qaapp/SoftwareUiFixtureProvider.java");fi
if [[ "$PAIR_EDITOR" == 1 ]];then java_src+=("$HERE/tests/qaapp/PairEditorActivity.java" "$HERE/tests/qaapp/PairEditorFiles.java" "$HERE/tests/qaapp/PairEditorFixtureProvider.java");fi
if [[ "$LOOK_UI" == 1 || "$CUBE_UI" == 1 || "$PILOT" == 1 ]];then java_src+=("$HERE/tests/qaapp/PairEditorFiles.java" "$HERE/tests/lookui/LookEditorActivity.java" "$HERE/tests/lookui/LookEditorStore.java" "$HERE/tests/lookui/PairedReviewPlayer.java" "$HERE/tests/lookui/ReviewLeaseTicket.java");fi
if [[ "$LOOK_UI" == 1 || "$CUBE_UI" == 1 ]];then java_src+=("$HERE/tests/lookui/LookEditorFixtureProvider.java");fi
if [[ "$PILOT" == 1 ]];then java_src+=("$HERE/pilot/LookEditorRecipe.java" "$HERE/pilot/PilotCubeKind.java");fi
if [[ "$LOOK_UI" == 1 ]];then java_src+=("$HERE/tests/lookui/LookEditorRecipe.java");fi
if [[ "$CUBE_UI" == 1 ]];then java_src+=("$HERE/tests/cube3dui/LookEditorRecipe.java");fi
BUILD_STAGE=app-java
"$JAVA_HOME/bin/javac" --release 8 -cp "$ANDROID_JAR:$work/bridge.jar" -d "$work/java" "${java_src[@]}"
BUILD_STAGE=app-package
"$JAVA_HOME/bin/jar" --create --file "$work/app.jar" -C "$work/java" .
"$BT/d8" --min-api 28 --lib "$ANDROID_JAR" --output "$work/dex" "$work/app.jar" "$work/bridge.jar"
python3 - "$work" <<'PY'
import pathlib, sys, zipfile
work=pathlib.Path(sys.argv[1])
with zipfile.ZipFile(work/'resources.apk') as src, zipfile.ZipFile(work/'package.apk','x') as out:
    for info in src.infolist():out.writestr(info,src.read(info.filename))
    for dex in sorted((work/'dex').glob('classes*.dex')):out.write(dex,dex.name,compress_type=zipfile.ZIP_DEFLATED)
    with zipfile.ZipFile(work/'cutnative.aar') as bridge:
        count=0
        for name in bridge.namelist():
            if name.startswith('jni/') and name.endswith('/libgojni.so'):
                out.writestr(name.replace('jni/','lib/',1),bridge.read(name),compress_type=zipfile.ZIP_STORED);count+=1
        if count==0:raise RuntimeError('Missing native Go libraries')
PY
"$BT/zipalign" -P 16 -f 4 "$work/package.apk" "$OUT/$APP_APK_NAME"
"$BT/zipalign" -c -P 16 4 "$OUT/$APP_APK_NAME"
"$BT/aapt2" dump badging "$OUT/$APP_APK_NAME" > "$OUT/APK-BADGING.txt"
"$BT/aapt2" dump permissions "$OUT/$APP_APK_NAME" > "$OUT/APK-PERMISSIONS.txt"
unzip -l "$OUT/$APP_APK_NAME" > "$OUT/APK-CONTENTS.txt"
(cd "$OUT" && sha256sum "$APP_APK_NAME" > SHA256SUMS.txt)
if test "${CUT_ANDROID_WITH_TESTS:-0}" = 1; then
    BUILD_STAGE=base-fixtures
    CUT_ANDROID_PAIRED_AV_QA="$((PAIR_QA | PAIR_EDITOR))" "$HERE/tests/device/make-fixtures.sh" "$work/fixtures"
    mkdir "$work/test-classes" "$work/test-dex"
    q_extra=();q_manifest="$HERE/tests/device/AndroidManifest.xml"
    if [[ "$PAIR_QA" == 1 ]];then
        q_extra+=("$HERE/tests/device/PairedAvQualification.java");q_manifest="$work/paired-instrumentation.xml"
        python3 - "$HERE/tests/device/AndroidManifest.xml" "$q_manifest" <<'PYPAIR'
import sys
from pathlib import Path
s=Path(sys.argv[1]).read_text();assert s.count('</manifest>')==1
Path(sys.argv[2]).write_text(s.replace('</manifest>',' <instrumentation android:name="org.geminert6.cut.PairedAvQualification" android:targetPackage="org.geminert6.cut" android:label="CUT isolated paired V2 qualification"/>\n</manifest>'))
PYPAIR
    fi
    if [[ "$PAIR_EDITOR" == 1 ]];then
        q_extra+=("$HERE/tests/device/PairedEditorQualification.java");q_manifest="$work/paired-editor-instrumentation.xml"
        python3 "$HERE/tests/qaapp/paired_editor_manifest.py" instrumentation "$HERE/tests/device/AndroidManifest.xml" "$q_manifest"
    fi
    if [[ "$PAIR_LOOK" == 1 ]]; then
        python3 "$HERE/tests/look/look_fixtures.py" generate "$work/fixtures"
        q_extra+=("$HERE/tests/look/CurveSwatches.java" "$HERE/tests/look/PairedLookQualification.java")
        q_manifest="$work/paired-curve-instrumentation.xml"
        python3 - "$HERE/tests/device/AndroidManifest.xml" "$q_manifest" <<'PYLOOK'
import sys
from pathlib import Path
s=Path(sys.argv[1]).read_text()
assert s.count('</manifest>')==1
Path(sys.argv[2]).write_text(s.replace('</manifest>',' <instrumentation android:name="org.geminert6.cut.PairedLookQualification" android:targetPackage="org.geminert6.cut" android:label="CUT isolated 1D look qualification"/>\n</manifest>'))
PYLOOK
    fi
    if [[ "$LOOK_UI" == 1 ]];then
        BUILD_STAGE=editable-chart
        python3 "$HERE/tests/look/look_fixtures.py" generate "$work/fixtures" --editable-calibration
        BUILD_STAGE=editable-half-reference
        python3 "$HERE/tests/lookui/look_edit_fixtures.py" generate "$work/fixtures"
        BUILD_STAGE=editable-manifest
        q_extra+=("$HERE/tests/look/CurveSwatches.java" "$HERE/tests/lookui/LookEditorQualification.java");q_manifest="$work/look-editor-instrumentation.xml"
        python3 "$HERE/tests/lookui/look_manifest.py" instrumentation "$HERE/tests/device/AndroidManifest.xml" "$q_manifest"
    fi
    if [[ "$CUBE3D" == 1 ]];then
        python3 "$HERE/tests/cube3d/cube_fixtures.py" generate "$work/fixtures"
        q_extra+=("$HERE/tests/look/CurveSwatches.java" "$HERE/tests/cube3d/PairedCube3DQualification.java")
        q_manifest="$work/cube3d-instrumentation.xml"
        python3 - "$HERE/tests/device/AndroidManifest.xml" "$q_manifest" <<'PYCUBE'
from pathlib import Path
import sys
s=Path(sys.argv[1]).read_text();assert s.count('</manifest>')==1
Path(sys.argv[2]).write_text(s.replace('</manifest>',' <instrumentation android:name="org.geminert6.cut.PairedCube3DQualification" android:targetPackage="org.geminert6.cut" android:label="CUT isolated 3D RGB lattice QA"/>\n</manifest>'))
PYCUBE
    fi
    if [[ "$CUBE_UI" == 1 ]];then
        BUILD_STAGE=editable-chart
        python3 "$HERE/tests/cube3d/cube_fixtures.py" generate "$work/fixtures"
        BUILD_STAGE=editable-half-reference
        python3 "$HERE/tests/cube3dui/cube_editor_fixtures.py" generate "$work/fixtures"
        BUILD_STAGE=editable-manifest
        q_extra+=("$HERE/tests/look/CurveSwatches.java" "$HERE/tests/cube3dui/Cube3DEditorQualification.java")
        q_manifest="$work/cube3d-editor-instrumentation.xml"
        python3 - "$HERE/tests/device/AndroidManifest.xml" "$q_manifest" <<'PYCUBEUI'
from pathlib import Path
import sys
s=Path(sys.argv[1]).read_text();assert s.count('</manifest>')==1
Path(sys.argv[2]).write_text(s.replace('</manifest>',' <instrumentation android:name="org.geminert6.cut.Cube3DEditorQualification" android:targetPackage="org.geminert6.cut" android:label="CUT isolated editable 3D RGB grade QA"/>\n</manifest>'))
PYCUBEUI
    fi
    BUILD_STAGE=test-java
    "$JAVA_HOME/bin/javac" --release 8 -cp "$ANDROID_JAR:$work/bridge.jar:$work/app.jar" -d "$work/test-classes" "$HERE/tests/device/NativeQualification.java" "$HERE/tests/device/HighProfileNativeQualification.java" "$HERE/tests/device/SoftwareOnlyNativeQualification.java" "$HERE/tests/device/SoftwareUiEditorQualification.java" "${q_extra[@]}"
    BUILD_STAGE=test-package
    "$JAVA_HOME/bin/jar" --create --file "$work/test.jar" -C "$work/test-classes" .
    "$BT/d8" --min-api 28 --lib "$ANDROID_JAR" --classpath "$work/app.jar" --classpath "$work/bridge.jar" --output "$work/test-dex" "$work/test.jar"
    "$BT/aapt2" link -I "$ANDROID_JAR" --manifest "$q_manifest" --min-sdk-version 28 --target-sdk-version 36 -A "$work/fixtures" -o "$work/test-resources.apk"
    python3 - "$work" <<'PYTEST'
import pathlib,sys,zipfile
w=pathlib.Path(sys.argv[1])
with zipfile.ZipFile(w/'test-resources.apk') as src, zipfile.ZipFile(w/'test-package.apk','x') as out:
    for info in src.infolist():out.writestr(info,src.read(info.filename))
    for dex in sorted((w/'test-dex').glob('classes*.dex')):out.write(dex,dex.name,compress_type=zipfile.ZIP_DEFLATED)
PYTEST
    "$BT/zipalign" -P 16 -f 4 "$work/test-package.apk" "$OUT/CUT-android-qualification-unsigned.apk"
    "$BT/zipalign" -c -P 16 4 "$OUT/CUT-android-qualification-unsigned.apk"
    (cd "$OUT" && sha256sum CUT-android-qualification-unsigned.apk >> SHA256SUMS.txt)
fi
BUILD_STAGE=complete
echo "Unsigned Android source build verified structurally: $OUT"
