"""Distinct disposable recipe editor app and runner; no production manifest mutation."""
from pathlib import Path
import sys
kind,source,dest=sys.argv[1:]
s=Path(source).read_text()
spec={
'app':(' </application>', '''  <activity android:name=".LookEditorActivity" android:label="CUT Look Lab (QA)" android:launchMode="singleTask" android:exported="false" android:configChanges="orientation|screenSize|screenLayout|keyboardHidden"/>
  <activity-alias android:name=".LookEditorLabLauncher" android:targetActivity=".LookEditorActivity" android:label="CUT Look Lab (QA)" android:exported="true">
   <intent-filter><action android:name="android.intent.action.MAIN"/><category android:name="android.intent.category.LAUNCHER"/></intent-filter>
  </activity-alias>
  <provider android:name=".LookEditorFixtureProvider" android:authorities="org.geminert6.cut.qa.lookedit" android:exported="false" android:grantUriPermissions="false"/>
'''),
'instrumentation':('</manifest>',' <instrumentation android:name="org.geminert6.cut.LookEditorQualification" android:targetPackage="org.geminert6.cut" android:label="CUT editable 1D look software QA"/>\n')
}
tag,addition=spec[kind]
if s.count(tag)!=1 or "LookEditor" in s:raise ValueError("distinct manifest input required")
with Path(dest).open("x") as f:f.write(s.replace(tag,addition+tag))
