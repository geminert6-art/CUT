"""Emit the private paired QA package manifest from the exact release inputs, never modify the release manifest."""
import pathlib, sys
kind, source, dest = sys.argv[1:]
text = pathlib.Path(source).read_text()
tag, snippet = {
    'app': (' </application>', '''  <activity android:name=".PairEditorActivity" android:label="CUT Paired Lab (QA)" android:launchMode="singleTask" android:exported="false" android:configChanges="orientation|screenSize|screenLayout|keyboardHidden" android:windowSoftInputMode="adjustResize"/>
  <activity-alias android:name=".PairEditorLabLauncher" android:targetActivity=".PairEditorActivity" android:label="CUT Paired Lab (QA)" android:exported="true">
   <intent-filter><action android:name="android.intent.action.MAIN"/><category android:name="android.intent.category.LAUNCHER"/></intent-filter>
  </activity-alias>
  <provider android:name=".PairEditorFixtureProvider" android:authorities="org.geminert6.cut.qa.paired" android:exported="false" android:grantUriPermissions="false"/>
'''),
    'instrumentation': ('</manifest>', ' <instrumentation android:name="org.geminert6.cut.PairedEditorQualification" android:targetPackage="org.geminert6.cut" android:label="CUT separate paired software editor UI qualification"/>\n'),
}[kind]
if text.count(tag) != 1 or 'PairEditor' in text or 'PairedEditorQualification' in text: raise ValueError('Unexpected manifest shape')
with pathlib.Path(dest).open('x') as out: out.write(text.replace(tag, snippet + tag))
