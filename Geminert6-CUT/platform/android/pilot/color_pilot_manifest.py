"""Emit a distinct locally buildable Color Pilot application, never alter release manifest."""
from pathlib import Path
import sys
src,out=map(Path,sys.argv[1:])
s=src.read_text()
expected=('package="org.geminert6.cut"','android:versionName="0.1-native-preview"','android:label="CUT"','android:name=".MainActivity"','android:name=".HighProfileLabActivity"',' </application>')
if any(s.count(x)!=1 for x in expected):raise ValueError("Unexpected exact CUT manifest")
if "instrumentation" in s or "<provider" in s or "uses-permission" in s or "activity-alias" in s:raise ValueError("No permission, QA component or alias allowed in Color Pilot")
for a,b in [
  ('package="org.geminert6.cut"','package="org.geminert6.cut.colorpilot"'),
  ('android:versionName="0.1-native-preview"','android:versionName="0.1-color-pilot"'),
  ('android:label="CUT"','android:label="CUT Color Pilot"'),
  ('android:name=".MainActivity"','android:name="org.geminert6.cut.MainActivity"'),
  ('android:name=".HighProfileLabActivity"','android:name="org.geminert6.cut.HighProfileLabActivity"'),
  (' </application>','  <activity android:name="org.geminert6.cut.LookEditorActivity" android:label="Paired Color Pilot" android:exported="false" android:configChanges="orientation|screenSize|screenLayout|keyboardHidden"/>\n </application>')
]:s=s.replace(a,b)
with out.open("x") as f:f.write(s)
