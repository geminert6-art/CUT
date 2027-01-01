"""Source/manifest and build scope tests only. No Android Files or physical certification."""
from pathlib import Path
import os,subprocess,sys,tempfile,unittest,xml.etree.ElementTree as ET
ROOT=Path(__file__).resolve().parents[2]
ANDROID=ROOT/"platform/android";PILOT=ANDROID/"pilot"
sys.path.insert(0,str(PILOT))
from verify_color_pilot import manifest
A="{http://schemas.android.com/apk/res/android}"

class ColorPilotContract(unittest.TestCase):
    def test_distinct_manifest_from_unchanged_default(self):
        original=ANDROID/"src/main/AndroidManifest.xml";before=original.read_bytes()
        with tempfile.TemporaryDirectory() as tmp:
            output=Path(tmp)/"pilot.xml"
            subprocess.run([sys.executable,"-B",str(PILOT/"color_pilot_manifest.py"),str(original),str(output)],check=True,timeout=10)
            self.assertEqual(original.read_bytes(),before)
            ordinary=ET.fromstring(before);pilot=ET.parse(output).getroot()
            self.assertEqual(ordinary.attrib["package"],"org.geminert6.cut")
            self.assertEqual(pilot.attrib["package"],"org.geminert6.cut.colorpilot")
            for forbidden in ("uses-permission","uses-permission-sdk-23","instrumentation","queries","provider","receiver","service","activity-alias"):
                self.assertFalse(list(pilot.iter(forbidden)))
            app=pilot.find("application");self.assertEqual(app.attrib[A+"allowBackup"],"false");self.assertEqual(app.attrib[A+"usesCleartextTraffic"],"false")
            activities={a.attrib[A+"name"]:a.attrib[A+"exported"] for a in app.findall("activity")}
            self.assertEqual(activities,{"org.geminert6.cut.MainActivity":"true","org.geminert6.cut.HighProfileLabActivity":"false","org.geminert6.cut.LookEditorActivity":"false"})
            chooser=next(a for a in app.findall("activity") if a.attrib[A+"name"].endswith("LookEditorActivity"));self.assertFalse(chooser.findall("intent-filter"))
            self.assertEqual(len(ordinary.find("application").findall("activity")),2)
    def test_pilot_builder_rejects_qa_before_work(self):
        keys=("CUT_ANDROID_WITH_TESTS","CUT_ANDROID_HIGH_FIXTURES","CUT_ANDROID_SOFTWARE_UI_QA","CUT_ANDROID_PAIRED_AV_QA","CUT_ANDROID_PAIRED_UI_QA",
              "CUT_ANDROID_PAIRED_LOOK_QA","CUT_ANDROID_PAIRED_LOOK_UI_QA","CUT_ANDROID_PAIRED_CUBE3D_QA","CUT_ANDROID_PAIRED_CUBE3D_UI_QA")
        with tempfile.TemporaryDirectory() as tmp:
            out=Path(tmp)/"no-build";e={**os.environ,**dict.fromkeys(keys,"0"),"CUT_ANDROID_COLOR_PILOT":"1","CUT_ANDROID_OUT":str(out)}
            for k in keys:
                run=subprocess.run(["bash",str(ANDROID/"build.sh")],cwd=tmp,env=dict(e,**{k:"1"}),capture_output=True,text=True,timeout=5)
                self.assertNotEqual(run.returncode,0);self.assertIn("cannot be combined with synthetic QA",run.stderr);self.assertFalse(out.exists())
    def test_scope_paths_and_real_files_guard(self):
        b=(ANDROID/"build.sh").read_text();main=(ANDROID/"src/main/java/org/geminert6/cut/MainActivity.java").read_text()
        code=(ANDROID/"tests/lookui/LookEditorStore.java").read_text();activity=(ANDROID/"tests/lookui/LookEditorActivity.java").read_text()
        self.assertIn("APP_APK_NAME=CUT-Color-Pilot-android-unsigned.apk",b)
        self.assertIn('if [[ "$PILOT" == 1 ]];then java_src+=("$HERE/pilot/LookEditorRecipe.java" "$HERE/pilot/PilotCubeKind.java");fi',b)
        self.assertIn('if [[ "$LOOK_UI" == 1 || "$CUBE_UI" == 1 ]];then java_src+=("$HERE/tests/lookui/LookEditorFixtureProvider.java");fi',b)
        self.assertIn("if(HighProfileQaBuild.COLOR_PILOT)",main)
        self.assertIn("DocumentsContract.isDocumentUri(context,uri)",code)
        self.assertIn("DocumentsContract.isTreeUri(uri)",code)
        self.assertIn("com.android.externalstorage.documents",code);self.assertIn("com.android.providers.downloads.documents",code)
        self.assertIn("ApplicationInfo.FLAG_SYSTEM|ApplicationInfo.FLAG_UPDATED_SYSTEM_APP",code)
        self.assertIn("checkUriPermission",code);self.assertIn("Intent.FLAG_GRANT_READ_URI_PERMISSION",code)
        self.assertEqual(code.count("requirePilotDocument(uri,false)"),2);self.assertIn("requirePilotDocument(dst,true)",code)
        self.assertNotIn("takePersistableUriPermission",code+activity+main)
        self.assertNotIn("MANAGE_EXTERNAL_STORAGE",code+activity+main)
        self.assertIn("Intent.ACTION_CREATE_DOCUMENT",activity);self.assertIn("Intent.ACTION_OPEN_DOCUMENT",activity);self.assertIn("Intent.EXTRA_LOCAL_ONLY,true",activity)
        self.assertIn('req==LUT3?"3D":"1D"',activity)
        guards=(ANDROID/"src/main/java/org/geminert6/cut/HighProfileCodecs.java").read_text()
        self.assertIn("Build.VERSION.SDK_INT != 34",guards);self.assertIn('"x86_64".equals(Build.SUPPORTED_ABIS[0])',guards)
        self.assertIn('"ranchu".equals(Build.HARDWARE)',guards);self.assertIn('"goldfish".equals(Build.HARDWARE)',guards)
    def test_decoded_manifest_verifier_refuses_extra_components(self):
        def shape(pilot):
            text='''E: manifest
  E: application
    A: android:allowBackup(0x01)=false
    A: android:usesCleartextTraffic(0x01)=false
    E: activity
      A: android:name(0x01)="org.geminert6.cut.MainActivity"
      A: android:exported(0x01)=true
      E: intent-filter
        E: action
          A: android:name(0x01)="android.intent.action.MAIN"
        E: category
          A: android:name(0x01)="android.intent.category.LAUNCHER"
    E: activity
      A: android:name(0x01)="org.geminert6.cut.HighProfileLabActivity"
      A: android:exported(0x01)=false
'''
            if pilot:text+='''    E: activity
      A: android:name(0x01)="org.geminert6.cut.LookEditorActivity"
      A: android:exported(0x01)=false
'''
            return text
        good=shape(True);manifest(good,True);manifest(shape(False),False)
        for bad in (good+"\n    E: provider",good+"\n  E: uses-permission",good+"\n  E: instrumentation",
                    good.replace("android:allowBackup(0x01)=false","android:allowBackup(0x01)=true"),
                    good.replace('"org.geminert6.cut.LookEditorActivity"\n      A: android:exported(0x01)=false','"org.geminert6.cut.LookEditorActivity"\n      A: android:exported(0x01)=true'),
                    good+"      E: intent-filter\n",shape(False)):
            with self.assertRaises(RuntimeError):manifest(bad,True)
        with self.assertRaises(RuntimeError):manifest(good,False)
if __name__=="__main__":unittest.main()
