#!/usr/bin/env python3
"""Generate the small dependency-free Xcode project from stable source paths.
This does not build or claim Xcode validity; the Mac simulator test gate does."""
from pathlib import Path
import hashlib,json
from xml.etree.ElementTree import Element,SubElement,tostring
root=Path(__file__).resolve().parent.parent
project=root/'CUT.xcodeproj';project.mkdir(exist_ok=True)
objects={}
class Ref(str):pass
def ident(label):return Ref(hashlib.sha1(label.encode()).hexdigest()[:24].upper())
def put(label,isa,**fields):
 r=ident(label);objects[r]={'isa':isa,**fields};return r
def q(s):
 if isinstance(s,Ref):return str(s)
 if isinstance(s,str):
  return json.dumps(s,ensure_ascii=False)
 if isinstance(s,int):return str(s)
 if isinstance(s,list):return '('+', '.join(q(v) for v in s)+(',' if s else '')+')'
 if isinstance(s,dict):return '{'+''.join('\n '+q(k)+' = '+q(v)+';' for k,v in s.items())+'\n}'
 raise TypeError(s)
def file(label,path,kind,source='<group>',**other):return put(label,'PBXFileReference',lastKnownFileType=kind,path=path,sourceTree=source,**other)
def build(label,ref):return put(label,'PBXBuildFile',fileRef=ref)
def phase(label,isa,files):return put(label,isa,buildActionMask=2147483647,files=files,runOnlyForDeploymentPostprocessing=0)
def config(label,settings):return put(label,'XCBuildConfiguration',buildSettings=settings,name='Debug')
def configlist(label,configs):return put(label,'XCConfigurationList',buildConfigurations=configs,defaultConfigurationIsVisible=0,defaultConfigurationName='Debug')
app_src=[]
for name in ['App.swift','DeskEngine.swift','Models.swift','NativeMedia.swift','PrivateFiles.swift']:
 app_src.append(file(name,name,'sourcecode.swift'))
app_src.append(file('CoreBridge.m','CoreBridge.m','sourcecode.c.objc'))
h=file('CoreBridge.h','CoreBridge.h','sourcecode.c.h')
plist=file('Info.plist','Info.plist','text.plist.xml')
privacy=file('PrivacyInfo.xcprivacy','PrivacyInfo.xcprivacy','text.xml')
assets=file('Assets.xcassets','Assets.xcassets','folder.assetcatalog')
app_group=put('app group','PBXGroup',children=app_src+[h,plist,privacy,assets],path='CUT',sourceTree='<group>')
swift_test=file('test source','NativeQualificationTests.swift','sourcecode.swift')
fixture=file('test fixtures','GeneratedFixtures','folder')
test_group=put('test group','PBXGroup',children=[swift_test,fixture],path='Tests',sourceTree='<group>')
framework=file('native framework','Native/Cutnative.xcframework','wrapper.xcframework',source='SOURCE_ROOT',name='Cutnative.xcframework')
app_product=put('app product','PBXFileReference',explicitFileType='wrapper.application',includeInIndex=0,path='CUT.app',sourceTree='BUILT_PRODUCTS_DIR')
test_product=put('test product','PBXFileReference',explicitFileType='wrapper.cfbundle',includeInIndex=0,path='CUTTests.xctest',sourceTree='BUILT_PRODUCTS_DIR')
products=put('products','PBXGroup',children=[app_product,test_product],name='Products',sourceTree='<group>')
group=put('main group','PBXGroup',children=[app_group,test_group,framework,products],sourceTree='<group>')
core=ident('project')
app_target=ident('app target');test_target=ident('test target')
base={'SDKROOT':'iphoneos','IPHONEOS_DEPLOYMENT_TARGET':'17.0','CLANG_ENABLE_MODULES':'YES','CLANG_ENABLE_OBJC_ARC':'YES','SWIFT_VERSION':'5.0','SWIFT_STRICT_CONCURRENCY':'minimal','ENABLE_TESTABILITY':'YES','ALWAYS_SEARCH_USER_PATHS':'NO','CODE_SIGNING_ALLOWED':'NO','SWIFT_OPTIMIZATION_LEVEL':'-Onone','DEBUG_INFORMATION_FORMAT':'dwarf','GCC_PREPROCESSOR_DEFINITIONS':['$(inherited)','DEBUG=1']}
proj_config=configlist('project list',[config('project debug',base)])
app_settings={'INFOPLIST_FILE':'CUT/Info.plist','GENERATE_INFOPLIST_FILE':'NO','PRODUCT_NAME':'CUT','PRODUCT_BUNDLE_IDENTIFIER':'org.geminert6.cut','SWIFT_OBJC_BRIDGING_HEADER':'CUT/CoreBridge.h','ASSETCATALOG_COMPILER_APPICON_NAME':'AppIcon','TARGETED_DEVICE_FAMILY':'1,2','LD_RUNPATH_SEARCH_PATHS':['$(inherited)','@executable_path/Frameworks'],'OTHER_LDFLAGS':['$(inherited)','-ObjC'],'ENABLE_USER_SCRIPT_SANDBOXING':'YES'}
app_config=configlist('app list',[config('app debug',app_settings)])
test_settings={'GENERATE_INFOPLIST_FILE':'YES','PRODUCT_NAME':'CUTTests','PRODUCT_BUNDLE_IDENTIFIER':'org.geminert6.cut.tests','SWIFT_OBJC_BRIDGING_HEADER':'CUT/CoreBridge.h','TEST_HOST':'$(BUILT_PRODUCTS_DIR)/CUT.app/CUT','BUNDLE_LOADER':'$(TEST_HOST)','TARGETED_DEVICE_FAMILY':'1,2','LD_RUNPATH_SEARCH_PATHS':['$(inherited)','@executable_path/Frameworks','@loader_path/Frameworks']}
test_config=configlist('test list',[config('test debug',test_settings)])
app_sources=phase('app sources','PBXSourcesBuildPhase',[build('compile '+str(i),ref) for i,ref in enumerate(app_src)])
app_frameworks=phase('app frameworks','PBXFrameworksBuildPhase',[build('link native framework',framework)])
app_resources=phase('app resources','PBXResourcesBuildPhase',[build('copy privacy',privacy),build('copy icon',assets)])
test_sources=phase('test sources','PBXSourcesBuildPhase',[build('compile test',swift_test)])
test_frameworks=phase('test frameworks','PBXFrameworksBuildPhase',[])
test_resources=phase('test resources','PBXResourcesBuildPhase',[build('copy synthetic fixture folder',fixture)])
proxy=put('dep proxy','PBXContainerItemProxy',containerPortal=core,proxyType=1,remoteGlobalIDString=app_target,remoteInfo='CUT')
dependency=put('dependency','PBXTargetDependency',target=app_target,targetProxy=proxy)
put('app target','PBXNativeTarget',buildConfigurationList=app_config,buildPhases=[app_sources,app_frameworks,app_resources],buildRules=[],dependencies=[],name='CUT',productName='CUT',productReference=app_product,productType='com.apple.product-type.application')
put('test target','PBXNativeTarget',buildConfigurationList=test_config,buildPhases=[test_sources,test_frameworks,test_resources],buildRules=[],dependencies=[dependency],name='CUTTests',productName='CUTTests',productReference=test_product,productType='com.apple.product-type.bundle.unit-test')
put('project','PBXProject',attributes={'BuildIndependentTargetsInParallel':'YES','LastSwiftUpdateCheck':'1500','LastUpgradeCheck':'1500','TargetAttributes':{app_target:{'CreatedOnToolsVersion':'15.0'},test_target:{'CreatedOnToolsVersion':'15.0','TestTargetID':app_target}}},buildConfigurationList=proj_config,compatibilityVersion='Xcode 14.0',developmentRegion='en',hasScannedForEncodings=0,knownRegions=['en','Base'],mainGroup=group,productRefGroup=products,projectDirPath='',projectRoot='',targets=[app_target,test_target])
(project/'project.pbxproj').write_text('// !$*UTF8*$!\n'+q({'archiveVersion':1,'classes':{},'objectVersion':56,'objects':objects,'rootObject':core})+'\n')
scheme=Element('Scheme',LastUpgradeVersion='1500',version='1.7')
actions=SubElement(scheme,'BuildAction',parallelizeBuildables='YES',buildImplicitDependencies='YES')
entries=SubElement(actions,'BuildActionEntries')
def buildref(parent,target,product,name):
 return SubElement(parent,'BuildableReference',BuildableIdentifier='primary',BlueprintIdentifier=target,BuildableName=product,BlueprintName=name,ReferencedContainer='container:CUT.xcodeproj')
for target,product,name in [(app_target,'CUT.app','CUT'),(test_target,'CUTTests.xctest','CUTTests')]:
 entry=SubElement(entries,'BuildActionEntry',buildForTesting='YES',buildForRunning='YES' if name=='CUT' else 'NO',buildForProfiling='NO',buildForArchiving='NO',buildForAnalyzing='YES')
 buildref(entry,target,product,name)
test=SubElement(scheme,'TestAction',buildConfiguration='Debug',selectedDebuggerIdentifier='Xcode.DebuggerFoundation.Debugger.LLDB',selectedLauncherIdentifier='Xcode.DebuggerFoundation.Launcher.LLDB',shouldUseLaunchSchemeArgsEnv='YES')
testables=SubElement(test,'Testables');entry=SubElement(testables,'TestableReference',skipped='NO',parallelizable='NO');buildref(entry,test_target,'CUTTests.xctest','CUTTests')
launch=SubElement(scheme,'LaunchAction',buildConfiguration='Debug',selectedDebuggerIdentifier='Xcode.DebuggerFoundation.Debugger.LLDB',selectedLauncherIdentifier='Xcode.DebuggerFoundation.Launcher.LLDB',launchStyle='0',useCustomWorkingDirectory='NO',ignoresPersistentStateOnLaunch='NO',debugDocumentVersioning='YES',debugServiceExtension='internal',allowLocationSimulation='NO')
runnable=SubElement(launch,'BuildableProductRunnable',runnableDebuggingMode='0');buildref(runnable,app_target,'CUT.app','CUT')
SubElement(scheme,'AnalyzeAction',buildConfiguration='Debug')
directory=project/'xcshareddata/xcschemes';directory.mkdir(parents=True,exist_ok=True)
(directory/'CUT.xcscheme').write_bytes(b'<?xml version="1.0" encoding="UTF-8"?>\n'+tostring(scheme)+b'\n')
print('Wrote deterministic source project and shared test scheme.')
