#!/usr/bin/env python3
"""Host-only source contract check. Does not parse Swift or run Xcode."""
from pathlib import Path
import plistlib,json,xml.etree.ElementTree as ET,re,sys
root=Path(__file__).resolve().parent.parent
assert len(sys.argv)==2,'Pass the actual gobind-generated Cutnative.objc.h'
header=Path(sys.argv[1]).read_text()
expected={
'CutnativeStore':['create:error:','importPackage:error:','list:','makeStage:error:','open:error:','removeStage:error:','stageDigest:error:','sweepStages:error:'],
'CutnativeProject':['addVideo:label:proofJSON:error:','admit:error:','audio:muted:mdb:error:','document:','original:error:','pack:error:','plan:','redo:','remove:error:','reorder:index:error:','split:n:error:','state:','trim:a:b:error:','undo:','verifyOutput:frames:samples:error:']
}
for cls,selectors in expected.items():
 match=re.search(r'@interface '+cls+r'\b(.*?)@end',header,re.S)
 assert match,cls
 found=[]
 for line in match.group(1).splitlines():
  if line.startswith('- ('):
   keys=re.findall(r'\b([A-Za-z][A-Za-z0-9_]*):\s*\(',line)
   if keys:found.append(':'.join(keys)+':')
 for sel in selectors:assert sel in found,(cls,sel,found)
assert 'CutnativeOpenStore(' in header
shim=(root/'CUT/CoreBridge.m').read_text()
for cls,selectors in expected.items():
 for sel in selectors:
  # All generated selectors actually used by the shim are checked by labels
  # in lexical order on one Objective-C expression. This is static, not Clang.
  pattern=re.escape(sel.split(':')[0])+':'
  keys=sel.rstrip(':').split(':')[1:]
  for key in keys:pattern+=r'[^\];]+?\b'+re.escape(key)+':'
  assert re.search(pattern,shim),sel
assert 'CutnativeOpenStore(privateRoot,&e)' in shim
ui=(root/'CUT/App.swift').read_text();media=(root/'CUT/NativeMedia.swift').read_text()
assert 'AVPlayer(playerItem:AVPlayerItem(asset:asset))' in ui
assert 'AVAssetReferenceRestrictions.forbidAll.rawValue' in media
assert 'AVURLAssetShouldSupportAliasDataReferencesKey:false' in media
assert 'UIDocumentPickerViewController(forExporting:' in ui and '.fileImporter(' in ui
assert 'WKWebView' not in ui and 'URLSession' not in media
info=plistlib.loads((root/'CUT/Info.plist').read_bytes());privacy=plistlib.loads((root/'CUT/PrivacyInfo.xcprivacy').read_bytes())
assert not any('UsageDescription' in k for k in info)
assert not privacy['NSPrivacyTracking'] and not privacy['NSPrivacyCollectedDataTypes'] and not privacy['NSPrivacyTrackingDomains']
assert 'org.geminert6.g6project' in str(info)
project=(root/'CUT.xcodeproj/project.pbxproj').read_text()
assert 'Native/Cutnative.xcframework' in project and 'CODE_SIGNING_ALLOWED' in project
for name in ['App.swift','DeskEngine.swift','NativeMedia.swift','Models.swift','PrivateFiles.swift','CoreBridge.m','NativeQualificationTests.swift','PrivacyInfo.xcprivacy','Assets.xcassets']:
 assert name in project,name
scheme=ET.parse(root/'CUT.xcodeproj/xcshareddata/xcschemes/CUT.xcscheme')
assert scheme.find("./TestAction/Testables/TestableReference/BuildableReference").attrib['BlueprintName']=='CUTTests'
assert (root/'CUT/Assets.xcassets/AppIcon.appiconset/CUT.png').is_file()
print("PASS actual generated Objective-C selectors (24 operations), native app routing, restricted asset options, plist/privacy, deterministic project references and test scheme.")
print("This is a host source contract check. Swift/ObjC compilation and Apple runtime were NOT performed.")
