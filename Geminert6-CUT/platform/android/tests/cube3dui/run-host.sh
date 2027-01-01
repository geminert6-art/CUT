#!/usr/bin/env bash
# Embedded source fixtures and strict selected-file rejection identities; not guest execution.
set -euo pipefail
umask 077
: "${JAVA_HOME:?explicit JDK}" "${ANDROID_HOME:?explicit SDK}" "${1:?exact signed test APK}" "${2:?fresh report}"
here="$(cd -- "$(dirname -- "$0")" && pwd -P)";w="$(mktemp -d)";trap 'rm -rf -- "$w"' EXIT
apk="$(realpath -e "$1")";out="$2";[[ "$out" == /* && ! -e "$out" && ! -L "$out" ]]
export PYTHONDONTWRITEBYTECODE=1
sha="$(sha256sum -- "$apk" | cut -d ' ' -f1)"
bash "$here/../cube3d/run-host.sh" "$apk" "$w/core.json"
python3 "$here/cube_editor_fixtures.py" apk "$apk"
python3 - "$sha" "$w/core.json" "$out" "$apk" <<'PY'
import hashlib,json,pathlib,sys
sha,ref,out,apk=sys.argv[1:]
v=json.loads(pathlib.Path(ref).read_text())
assert v=={"testSha256":sha,"independentTrilinearAndStereoReferences":True,"frames":40,"colorComponents":3840,"stereoPairs":64000,
   "hostStrengths":[0,50,100],"wrongStrengthControlsRejected":240,"wrongOrdinalControlsRejected":3120,"analyticRgbPoints":4104}
h=hashlib.sha256()
with open(apk,"rb") as f:
    for b in iter(lambda:f.read(1<<20),b""):h.update(b)
assert h.hexdigest()==sha
with open(out,"x") as dst:json.dump(dict(v,invalidLutFixtureIdentitiesVerified=True),dst,sort_keys=True)
PY
