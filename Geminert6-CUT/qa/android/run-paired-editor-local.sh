#!/usr/bin/env bash
# Never boots or contacts a phone or service. Only a fresh, user-provided disposable API34 x86_64 guest.
# Executes the signed app, never optional low-end hardware fallbacks. Exits before install without a KVM host.
set -euo pipefail
umask 077
here="$(cd -- "$(dirname -- "$0")" && pwd -P)"
: "${CUT_QA_ADB:?provide an absolute adb path}"
: "${CUT_QA_SERIAL:?explicit emulator serial required}"
: "${CUT_QA_APP:?locally test-signed app APK}"; : "${CUT_QA_TEST:?matching qualification APK}"
: "${ANDROID_BUILD_TOOLS:?pinned installed build tools}"
: "${CUT_QA_REPORT:?provide NEW absolute directory for bounded results}"
[[ -c /dev/kvm && -r /dev/kvm && -w /dev/kvm ]] || { echo 'No accessible local KVM device; guest UI NOT RUN.' >&2;exit 2; }
[[ "$CUT_QA_SERIAL" =~ ^emulator-[0-9]{4,5}$ && "$CUT_QA_REPORT" == /* && ! -e "$CUT_QA_REPORT" && ! -L "$CUT_QA_REPORT" ]]
mkdir -m 700 "$CUT_QA_REPORT";summary="$CUT_QA_REPORT"
python3 "$here/ci/verify_apks.py" --paired-ui --build-tools "$ANDROID_BUILD_TOOLS" --app "$CUT_QA_APP" --test "$CUT_QA_TEST" --out "$summary/signed.json"
python3 "$here/ci/verify_fixture_media.py" --qualification-apk "$CUT_QA_TEST" --out "$summary/base-fixtures.json"
bash "$here/../../platform/android/tests/run-paired-fixture-host.sh" "$CUT_QA_TEST"
export CUT_QA_APP_SHA256="$(sha256sum "$CUT_QA_APP" | cut -d ' ' -f1)" CUT_QA_TEST_SHA256="$(sha256sum "$CUT_QA_TEST" | cut -d ' ' -f1)"
export CUT_QA_MODE=software-pair-ui CUT_QA_REPORT="$summary/instrumentation"
bash "$here/run-emulator-gate.sh"
PYTHONDONTWRITEBYTECODE=1 PYTHONPATH="$here" python3 - "$summary" <<'PY'
from pathlib import Path
import sys,json,os
from paired_editor_summary import STAGES,trace_complete
a=Path(sys.argv[1]);d=a/'instrumentation'
def read(p):return json.loads(p.read_text())
s=read(a/'signed.json'); i=read(d/'identity.json');g=read(d/'qualification.json')
guard=all([s.get("pairedUiQaBuild") is True,s.get("pairedUiFixtureProviderPrivate") is True,s.get("pairedUiLauncherVerified") is True,s.get("noDeclaredAppOrTestPermissions") is True,
     s.get("pairedUiInstrumentationRunner")=="org.geminert6.cut.qualification/org.geminert6.cut.PairedEditorQualification",s.get("sameDisposableSigner") is True,
     s.get("appSha256")==i.get("appSha256")==os.environ["CUT_QA_APP_SHA256"],s.get("testSha256")==i.get("testSha256")==os.environ["CUT_QA_TEST_SHA256"],
     read(a/'base-fixtures.json').get("passed") is True,i.get("androidApi")==34,i.get("mode")=="software-pair-ui",i.get("postApkShaVerified") is True,
     trace_complete((d/'steps.tsv').read_text()),g.get("passed") is True,g.get("stages")==dict.fromkeys(STAGES,"passed"),
     g.get("picker")=="synthetic-result",g.get("guestLane")=="SOFTWARE_ONLY",g.get("decodedFrames")==40,g.get("decodedStereoPairs")==64000,
     all(g.get(k) is False for k in ("realSystemPickerQualified","ordinaryEditorQualified","hardwareQualified","physicalDeviceQualified","uhd240Qualified"))])
if not guard:raise SystemExit("Incomplete host/guest provenance; private paired editor NOT qualified.")
with (a/'private-editor-result.json').open("x") as f:json.dump({"passed":True,"scope":"private paired-editor widgets, synthetic picker result, API34 x86_64 software only","hostOrderedSteps":10,"guest":g,"appSha256":s["appSha256"],"testSha256":s["testSha256"]},f,indent=2);f.write("\n")
PY
