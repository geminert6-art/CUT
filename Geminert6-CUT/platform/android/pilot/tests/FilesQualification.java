package org.geminert6.cut.colorpilot.qualification;

import android.app.Activity;
import android.app.Application;
import android.accessibilityservice.AccessibilityService;
import android.accessibilityservice.AccessibilityServiceInfo;
import android.app.Instrumentation;
import android.app.UiAutomation;
import android.content.Intent;
import android.graphics.Rect;
import android.os.Build;
import android.os.Bundle;
import android.os.SystemClock;
import android.view.View;
import android.view.ViewGroup;
import android.view.accessibility.AccessibilityNodeInfo;
import android.widget.Button;
import android.widget.TextView;
import java.io.IOException;
import java.util.ArrayList;
import java.util.List;

/** Instrumentation is a separate test APK. No target fixture provider, synthetic
 * ActivityResult, granted permission, direct document URI or target store mutation.
 * Only real document chooser widgets in the pinned disposable API34 image. */
public final class FilesQualification extends Instrumentation {
    private static final String TARGET="org.geminert6.cut.colorpilot", DOCS="com.android.documentsui";
    private static final String FOLDER="CUT-Pilot-QA", SOURCE="look-source.mp4", ONE="amber-print.cube", THREE="crossmix.cube";
    // AOSP DocumentsUI keeps actual document rows in DirectoryFragment's
    // dir_list, separate from the same-named navigation breadcrumb/drawer.
    private static final String DIRECTORY_LIST=DOCS+":id/dir_list";
    // Only the actual sidebar list owns a storage-root row. The current
    // directory breadcrumb/title may also say "Downloads".
    private static final String ROOTS_LIST=DOCS+":id/roots_list";
    private static final String[] PHASES={"opt-in","actual-chooser-cancel","local-source","original-review","wrong-kind-refused","nonunit-refused",
        "1d-half-review","1d-half-save","1d-full-save","3d-half-save","3d-full-save","desk-reopen","cleanup"};
    private Activity desk,lab;private volatile Activity openedLab;
    private String step="stage-entry",documentWaitReason="document-row-not-observed";
    private UiAutomation ui;private int phase;
    private final Application.ActivityLifecycleCallbacks observer=new Application.ActivityLifecycleCallbacks(){
        public void onActivityCreated(Activity a,Bundle b){}
        public void onActivityStarted(Activity a){}
        public void onActivityResumed(Activity a){if(a.getClass().getName().equals("org.geminert6.cut.LookEditorActivity"))openedLab=a;}
        public void onActivityPaused(Activity a){}
        public void onActivityStopped(Activity a){}
        public void onActivitySaveInstanceState(Activity a,Bundle b){}
        public void onActivityDestroyed(Activity a){if(openedLab==a)openedLab=null;}
    };
    private interface Check{boolean test()throws Exception;}
    // Diagnostics only, using fixed names and never arbitrary UI text.
    private static final class ProbeFailure extends IOException {
        final String reason;ProbeFailure(String category){super("Files qualification contract");reason=category;}
    }
    private static void need(boolean b)throws IOException{if(!b)throw new ProbeFailure("contract");}
    private static String statusCategory(String s){
        if(s==null||s.isEmpty())return "unavailable";
        if(s.equals("Stopped: The selected .cube does not match the explicitly chosen LUT type."))return "wrong-kind";
        if(s.startsWith("Stopped: Unsupported bounded unit-domain RGB 1D .cube curve"))return "invalid-one-d";
        if(s.startsWith("Stopped: Unsupported unit-domain bounded RGB 3D .cube"))return "invalid-three-d";
        if(s.startsWith("Stopped: Color Pilot needs an authorized local Files or Downloads document"))return "document-refused";
        if(s.startsWith("Stopped: Only local Android Files and Downloads document providers"))return "authority-refused";
        if(s.startsWith("Stopped: Local platform document provider could not be verified"))return "provider-unverified";
        if(s.startsWith("Stopped: Choose the file again in Android Files to authorize"))return "grant-refused";
        if(s.startsWith("Stopped: Grade or paired source changed; no destination was opened"))return "protected-contract-refused";
        if(s.startsWith("Stopped: Choose one bounded 1D or 3D .cube")||s.startsWith("Stopped: Choose an ASCII .cube")||s.startsWith("Stopped: Invalid .cube lines")||s.startsWith("Stopped: A single unmixed 1D or 3D LUT declaration"))return "curve-classifier-refused";
        if(s.startsWith("Stopped:"))return "other-stop";
        if(s.startsWith("Picker cancelled"))return "picker-cancelled";
        if(s.equals("Select a local document."))return "document-refused";
        if(s.startsWith("Exact linked source imported"))return "source-imported";
        if(s.startsWith("Validated local 1D curve"))return "validated-one-d";
        if(s.startsWith("Validated local 3D curve"))return "validated-three-d";
        if(s.startsWith("Validating bounded RGB"))return "validating-curve";
        if(s.startsWith("Proving picture, original and linked stereo"))return "importing";
        if(s.startsWith("Committing the selected grade"))return "saving-grade";
        if(s.startsWith("Saved grade:"))return "grade-saved";
        if(s.startsWith("Rendering exact grade"))return "rendering";
        if(s.startsWith("Cancelling"))return "cancelling";
        if(s.startsWith("Verified grade, picture and stereo"))return "render-verified";
        if(s.startsWith("Recovered verified grade"))return "recovered-output";
        if(s.startsWith("Recovered saved grade"))return "recovered-grade";
        if(s.startsWith("Writing and reading back a new MP4"))return "publishing";
        if(s.startsWith("Saved and verified new graded MP4"))return "output-saved";
        if(s.startsWith("Ready; choose one local MP4"))return "ready";
        return "other";
    }
    // Review diagnostics are bounded fixed status categories, never raw media,
    // path, exception or device data.
    private static String reviewStatusCategory(String value){
        if(value==null||value.isEmpty())return "unavailable";
        switch(value){
            case "Review stopped · choose a source or verified render.":return "review-ready";
            case "Original playback: checking private copy…":
            case "Verified render playback: checking private copy…":return "review-checking";
            case "Original playback: preparing…":
            case "Verified render playback: preparing…":return "review-preparing";
            case "Original playback: starting…":
            case "Verified render playback: starting…":return "review-starting";
            case "Original playback: advancing.":
            case "Verified render playback: advancing.":return "review-advancing";
            case "Original playback: completed.":
            case "Verified render playback: completed.":return "review-completed";
            case "Playback stopped safely · timeout.":return "review-timeout";
            case "Playback stopped safely · private media unavailable.":return "review-private-unavailable";
            case "Playback stopped safely · review unavailable.":return "review-unavailable";
            case "Playback stopped safely · review surface unavailable.":return "review-surface-unavailable";
            case "Playback stopped safely · unsupported playback.":return "review-unsupported";
            case "Playback stopped safely · decoder unavailable.":return "review-decoder-unavailable";
            case "Playback stopped safely · no playback progress observed.":return "review-progress-not-observed";
            case "Playback stopped safely · could not prepare review.":return "review-prepare-refused";
            case "Playback stopped safely · review interrupted.":return "review-interrupted";
            case "Playback stopped safely · private identity changed.":return "review-identity-changed";
            default:return "other";
        }
    }
    private String safeStatus(){
        try{return lab==null?"unavailable":step.startsWith("review-")?reviewStatusCategory(text("review-status")):statusCategory(text("status"));}catch(Throwable ignored){return "unavailable";}
    }
    private String safeWindow(){
        try{if(ui==null)return "unavailable";AccessibilityNodeInfo n=ui.getRootInActiveWindow();if(n==null)return "none";
            try{return equal(n.getPackageName(),DOCS)?"documentsui":equal(n.getPackageName(),TARGET)?"target":"other";}
            finally{n.recycle();}
        }catch(Throwable ignored){return "unavailable";}
    }
    private void failureDiagnostic(Throwable e){
        String reason=e instanceof ProbeFailure?((ProbeFailure)e).reason:"unexpected-exception";
        mark("failure stage="+PHASES[phase]+" step="+step+" reason="+reason+" status="+safeStatus()+" window="+safeWindow());
    }
    private void mark(String v){Bundle b=new Bundle();b.putString("stream","\nCUT_FILES_PILOT_V1 "+v+"\n");sendStatus(0,b);}
    private void pass(){mark("stage="+PHASES[phase++]+" result=passed");step="stage-entry";}
    private void await(Check test,long ms)throws Exception{
        long until=SystemClock.elapsedRealtime()+ms;
        do{waitForIdleSync();if(test.test())return;SystemClock.sleep(80);}while(SystemClock.elapsedRealtime()<until);
        throw new ProbeFailure("timeout");
    }
    private static boolean equal(CharSequence v,String s){return v!=null&&s.contentEquals(v);}
    private static View byText(View v,String title){
        if(v instanceof Button&&equal(((Button)v).getText(),title))return v;
        if(v instanceof ViewGroup){ViewGroup g=(ViewGroup)v;for(int i=0;i<g.getChildCount();i++){View match=byText(g.getChildAt(i),title);if(match!=null)return match;}}
        return null;
    }
    private static boolean hasText(View v,String title){
        if(v instanceof TextView&&equal(((TextView)v).getText(),title))return true;
        if(v instanceof ViewGroup){ViewGroup g=(ViewGroup)v;for(int i=0;i<g.getChildCount();i++)if(hasText(g.getChildAt(i),title))return true;}
        return false;
    }
    private boolean readyDesk(){
        boolean[] ready={false};runOnMainSync(()->ready[0]=hasText(desk.getWindow().getDecorView(),"New workspace or open a portable project"));
        return ready[0];
    }
    private void button(Activity a,String key,boolean title)throws Exception{
        boolean[] clicked={false};String[] reason={"button-unavailable"};
        runOnMainSync(()->{View root=a.getWindow().getDecorView(),v=title?byText(root,key):root.findViewWithTag(key);
            if(!(v instanceof Button)||!v.isShown()||!v.isEnabled())return;
            v.requestRectangleOnScreen(new Rect(0,0,v.getWidth(),v.getHeight()),true);Rect r=new Rect();
            reason[0]="button-offscreen";if(v.getGlobalVisibleRect(r)&&r.width()>0&&r.height()>0){
                reason[0]="click-not-performed";clicked[0]=v.performClick();
            }
        });if(!clicked[0])throw new ProbeFailure(reason[0]);waitForIdleSync();
    }
    private boolean enabled(String tag){
        boolean[] yes={false};runOnMainSync(()->{View v=lab.getWindow().getDecorView().findViewWithTag(tag);yes[0]=v!=null&&v.isEnabled();});return yes[0];
    }
    private String text(String tag){
        String[] value={""};runOnMainSync(()->{View v=lab.getWindow().getDecorView().findViewWithTag(tag);
            if(v instanceof TextView)value[0]=((TextView)v).getText().toString();});return value[0];
    }
    private void status(String marker,long ms)throws Exception{await(()->text("status").contains(marker),ms);}
    private boolean pkg(String name){
        AccessibilityNodeInfo n=ui.getRootInActiveWindow();if(n==null)return false;
        try{return equal(n.getPackageName(),name);}finally{n.recycle();}
    }
    private void collect(AccessibilityNodeInfo n,String packageName,String[] names,boolean editable,List<AccessibilityNodeInfo> result,int depth)throws Exception{
        if(depth>40||result.size()>8)throw new ProbeFailure("tree-bound");
        if(!equal(n.getPackageName(),packageName))return;
        boolean matches=editable?n.isEditable():false;
        for(String s:names)matches|=equal(n.getText(),s)||equal(n.getContentDescription(),s);
        if(matches&&n.isVisibleToUser()&&n.isEnabled())result.add(AccessibilityNodeInfo.obtain(n));
        if(n.getChildCount()>100)throw new ProbeFailure("tree-bound");
        for(int i=0;i<n.getChildCount();i++){AccessibilityNodeInfo c=n.getChild(i);if(c!=null)try{collect(c,packageName,names,editable,result,depth+1);}finally{c.recycle();}}
    }
    private AccessibilityNodeInfo unique(String name,boolean editable,String... labels)throws Exception{
        AccessibilityNodeInfo root=ui.getRootInActiveWindow();if(root==null)return null;
        List<AccessibilityNodeInfo> found=new ArrayList<>();
        try{if(equal(root.getPackageName(),name))collect(root,name,labels,editable,found,0);}
        finally{root.recycle();}
        if(found.size()==1)return found.get(0);
        for(AccessibilityNodeInfo n:found)n.recycle();
        if(found.size()>1)throw new ProbeFailure("ambiguous-widget");
        return null;
    }
    private boolean visible(String name,String... labels)throws Exception{
        AccessibilityNodeInfo n=unique(name,false,labels);if(n==null)return false;n.recycle();return true;
    }
    private void tap(String packageName,String... labels)throws Exception{
        await(()->visible(packageName,labels),15000);
        AccessibilityNodeInfo n=unique(packageName,false,labels);if(n==null)throw new ProbeFailure("widget-disappeared");
        boolean clicked=false;
        try{for(int i=0;i<7&&n!=null;i++){
            if(!equal(n.getPackageName(),packageName))break;
            if(n.isClickable()&&n.isVisibleToUser()&&n.isEnabled()){
                clicked=n.performAction(AccessibilityNodeInfo.ACTION_CLICK);break;
            }
            AccessibilityNodeInfo parent=n.getParent();n.recycle();n=parent;
        }}finally{if(n!=null)n.recycle();}
        if(!clicked)throw new ProbeFailure("click-not-performed");
    }
    /** Same actual accessibility node, not a matching display name, position,
     * bounds, view resource ID or whichever item happened to appear first. */
    private static boolean sameNode(AccessibilityNodeInfo a,AccessibilityNodeInfo b){
        return a!=null&&b!=null&&a.getWindowId()==b.getWindowId()&&a.equals(b);
    }
    private static boolean shownLocal(AccessibilityNodeInfo n){
        return n!=null&&equal(n.getPackageName(),DOCS)&&n.isVisibleToUser()&&n.isEnabled();
    }
    private static boolean actionable(AccessibilityNodeInfo n){return shownLocal(n)&&n.isClickable();}
    private AccessibilityNodeInfo actionWithinRow(AccessibilityNodeInfo label,AccessibilityNodeInfo row){
        AccessibilityNodeInfo n=AccessibilityNodeInfo.obtain(label),candidate=null;
        try{
            for(int i=0;n!=null&&i<=40;i++){
                if(!equal(n.getPackageName(),DOCS))break;
                if(sameNode(n,row)){AccessibilityNodeInfo result=candidate;candidate=null;return result;}
                if(candidate==null&&actionable(n))candidate=AccessibilityNodeInfo.obtain(n);
                AccessibilityNodeInfo parent=n.getParent();n.recycle();n=parent;
            }
            return null;
        }finally{if(n!=null)n.recycle();if(candidate!=null)candidate.recycle();}
    }
    private AccessibilityNodeInfo documentRow(String label)throws Exception{
        AccessibilityNodeInfo root=ui.getRootInActiveWindow();if(root==null){documentWaitReason="directory-list-not-observed";return null;}
        List<AccessibilityNodeInfo> owned=new ArrayList<>();
        try{
            if(!equal(root.getPackageName(),DOCS)){documentWaitReason="directory-list-not-observed";return null;}
            List<AccessibilityNodeInfo> reported=root.findAccessibilityNodeInfosByViewId(DIRECTORY_LIST);
            List<AccessibilityNodeInfo> lists=new ArrayList<>();
            if(reported!=null){
                owned.addAll(reported);if(reported.size()>8)throw new ProbeFailure("tree-bound");
                for(AccessibilityNodeInfo n:reported)if(shownLocal(n)&&equal(n.getViewIdResourceName(),DIRECTORY_LIST))lists.add(n);
            }
            DocumentRowSelection.Result<AccessibilityNodeInfo> dir=DocumentRowSelection.uniqueIdentity(lists,FilesQualification::sameNode);
            if(dir.state!=DocumentRowSelection.State.UNIQUE){
                documentWaitReason=dir.state==DocumentRowSelection.State.AMBIGUOUS?"ambiguous-directory-list":"directory-list-not-observed";
                // A root transition can temporarily expose two lists. Wait for
                // one actual list; never select from either by order.
                return null;
            }
            AccessibilityNodeInfo list=dir.target;if(list.getChildCount()>100)throw new ProbeFailure("tree-bound");
            List<DocumentRowSelection.Match<AccessibilityNodeInfo>> rows=new ArrayList<>();
            for(int i=0;i<list.getChildCount();i++){
                AccessibilityNodeInfo row=list.getChild(i);if(row==null)continue;owned.add(row);
                if(!equal(row.getPackageName(),DOCS)||!row.isVisibleToUser())continue;
                List<AccessibilityNodeInfo> labels=new ArrayList<>();
                try{collect(row,DOCS,new String[]{label},false,labels,0);}finally{owned.addAll(labels);}
                boolean rowAction=actionable(row);
                for(AccessibilityNodeInfo n:labels){
                    AccessibilityNodeInfo action=rowAction?null:actionWithinRow(n,row);
                    if(action!=null)owned.add(action);
                    rows.add(new DocumentRowSelection.Match<>(list,row,rowAction,action));
                    if(rows.size()>100)throw new ProbeFailure("tree-bound");
                }
            }
            DocumentRowSelection.Result<AccessibilityNodeInfo> selected=DocumentRowSelection.select(lists,rows,FilesQualification::sameNode);
            if(selected.state==DocumentRowSelection.State.AMBIGUOUS)throw new ProbeFailure("ambiguous-document-row");
            if(selected.state==DocumentRowSelection.State.NOT_ACTIONABLE)throw new ProbeFailure("document-row-not-actionable");
            if(selected.state==DocumentRowSelection.State.NONE){documentWaitReason="document-row-not-observed";return null;}
            if(!actionable(selected.target))throw new ProbeFailure("document-row-not-actionable");
            return AccessibilityNodeInfo.obtain(selected.target);
        }finally{
            java.util.Set<AccessibilityNodeInfo> recycled=java.util.Collections.newSetFromMap(new java.util.IdentityHashMap<>());
            for(AccessibilityNodeInfo n:owned)if(n!=null&&n!=root&&recycled.add(n))n.recycle();
            root.recycle();
        }
    }
    private void documentTap(String exactLabel)throws Exception{
        documentWaitReason="document-row-not-observed";
        try{await(()->{AccessibilityNodeInfo target=documentRow(exactLabel);if(target==null)return false;target.recycle();return true;},15000);}
        catch(ProbeFailure e){if("timeout".equals(e.reason))throw new ProbeFailure(documentWaitReason);throw e;}
        // Re-observe real directory row immediately before the action.
        AccessibilityNodeInfo n=documentRow(exactLabel);if(n==null)throw new ProbeFailure("widget-disappeared");
        try{if(!actionable(n)||!n.performAction(AccessibilityNodeInfo.ACTION_CLICK))throw new ProbeFailure("click-not-performed");}
        finally{n.recycle();}
    }
    private PickerCancellation.Window pickerWindow(){
        String window=safeWindow();
        if("documentsui".equals(window))return PickerCancellation.Window.DOCUMENTSUI;
        if("target".equals(window))return PickerCancellation.Window.TARGET;
        if("other".equals(window))return PickerCancellation.Window.OTHER;
        return PickerCancellation.Window.UNAVAILABLE;
    }
    private void backToLab()throws Exception{
        step="picker-cancel";
        // Explicit cancellation alone. The platform may consume Back to
        // leave a folder or dismiss its own UI before returning to CUT.
        PickerCancellation.Result result=PickerCancellation.cancel(new PickerCancellation.Driver(){
            public PickerCancellation.Window active(){return pickerWindow();}
            public boolean backOnlyInDocumentsUi(){
                step="picker-cancel";return pkg(DOCS)&&ui.performGlobalAction(AccessibilityService.GLOBAL_ACTION_BACK);
            }
            public PickerCancellation.Window observeAfterBack(){
                step="picker-cancel-return";long end=SystemClock.elapsedRealtime()+2500;
                do{
                    waitForIdleSync();PickerCancellation.Window current=pickerWindow();
                    if(current==PickerCancellation.Window.TARGET||current==PickerCancellation.Window.OTHER)return current;
                    SystemClock.sleep(80);
                }while(SystemClock.elapsedRealtime()<end);
                return pickerWindow();
            }
        });
        if(result==PickerCancellation.Result.UNEXPECTED_WINDOW)throw new ProbeFailure("cancel-unexpected-window");
        if(result==PickerCancellation.Result.BACK_REFUSED)throw new ProbeFailure("cancel-back-refused");
        if(result==PickerCancellation.Result.EXHAUSTED)throw new ProbeFailure("cancel-exhausted");
        need(result==PickerCancellation.Result.RETURNED&&pkg(TARGET));
    }
    /** Observe and activate only the actual Downloads sidebar row, never the
     * directory title, breadcrumb, adjacent root, or an arbitrary ancestor.
     * Every attempt obtains a new actual active-window accessibility tree. */
    private RootNavigation.Observation rootAttempt(int expectedWindow)throws Exception{
        AccessibilityNodeInfo root=ui.getRootInActiveWindow();
        if(root==null)return RootNavigation.Observation.WINDOW_CHANGED;
        List<AccessibilityNodeInfo> owned=new ArrayList<>();
        try{
            if(!equal(root.getPackageName(),DOCS)||root.getWindowId()!=expectedWindow)return RootNavigation.Observation.WINDOW_CHANGED;
            List<AccessibilityNodeInfo> reported=root.findAccessibilityNodeInfosByViewId(ROOTS_LIST);
            List<AccessibilityNodeInfo> lists=new ArrayList<>();
            if(reported!=null){
                owned.addAll(reported);if(reported.size()>8)throw new ProbeFailure("tree-bound");
                for(AccessibilityNodeInfo n:reported)if(shownLocal(n)&&equal(n.getViewIdResourceName(),ROOTS_LIST)){
                    if(n.getWindowId()!=root.getWindowId())return RootNavigation.Observation.LIST_AMBIGUOUS;
                    lists.add(n);
                }
            }
            DocumentRowSelection.Result<AccessibilityNodeInfo> sidebar=DocumentRowSelection.uniqueIdentity(lists,FilesQualification::sameNode);
            if(sidebar.state==DocumentRowSelection.State.AMBIGUOUS)return RootNavigation.Observation.LIST_AMBIGUOUS;
            if(sidebar.state!=DocumentRowSelection.State.UNIQUE)return RootNavigation.Observation.LIST_MISSING;
            AccessibilityNodeInfo list=sidebar.target;if(list.getChildCount()>100)throw new ProbeFailure("tree-bound");
            List<DocumentRowSelection.Match<AccessibilityNodeInfo>> rows=new ArrayList<>();
            for(int i=0;i<list.getChildCount();i++){
                AccessibilityNodeInfo row=list.getChild(i);if(row==null)continue;owned.add(row);
                if(!equal(row.getPackageName(),DOCS)||!row.isVisibleToUser())continue;
                List<AccessibilityNodeInfo> labels=new ArrayList<>();
                try{collect(row,DOCS,new String[]{"Downloads"},false,labels,0);}finally{owned.addAll(labels);}
                for(AccessibilityNodeInfo label:labels){
                    if(row.getWindowId()!=root.getWindowId()||label.getWindowId()!=root.getWindowId())
                        return RootNavigation.Observation.ROW_AMBIGUOUS;
                    // AOSP RootsFragment attaches an item listener to its
                    // ListView. Only the row itself is the intended root action;
                    // never climb outside it or click a descendant action icon.
                    rows.add(new DocumentRowSelection.Match<>(list,row,actionable(row),null));
                    if(rows.size()>100)throw new ProbeFailure("tree-bound");
                }
            }
            DocumentRowSelection.Result<AccessibilityNodeInfo> selected=DocumentRowSelection.select(lists,rows,FilesQualification::sameNode);
            if(selected.state==DocumentRowSelection.State.AMBIGUOUS)return RootNavigation.Observation.ROW_AMBIGUOUS;
            if(selected.state==DocumentRowSelection.State.NONE)return RootNavigation.Observation.ROW_MISSING;
            if(selected.state!=DocumentRowSelection.State.UNIQUE||!actionable(selected.target))return RootNavigation.Observation.NOT_ACTIONABLE;
            // If the window has changed, refuse. A recreated same-window
            // tree may only be reacquired from scratch on a bounded retry.
            AccessibilityNodeInfo live=ui.getRootInActiveWindow();
            if(live==null)return RootNavigation.Observation.WINDOW_CHANGED;
            try{
                if(!equal(live.getPackageName(),DOCS)||live.getWindowId()!=root.getWindowId())return RootNavigation.Observation.WINDOW_CHANGED;
                if(!sameNode(root,live))return RootNavigation.Observation.STALE;
                return selected.target.performAction(AccessibilityNodeInfo.ACTION_CLICK)?
                    RootNavigation.Observation.CLICKED:RootNavigation.Observation.CLICK_REFUSED;
            }finally{if(live!=root){live.recycle();}}
        }finally{
            java.util.Set<AccessibilityNodeInfo> recycled=java.util.Collections.newSetFromMap(new java.util.IdentityHashMap<>());
            for(AccessibilityNodeInfo n:owned)if(n!=null&&n!=root&&recycled.add(n))n.recycle();
            root.recycle();
        }
    }
    private void downloadsRoot()throws Exception{
        AccessibilityNodeInfo active=ui.getRootInActiveWindow();
        if(active==null)throw new ProbeFailure("root-window-changed");
        final int expectedWindow;
        try{
            if(!equal(active.getPackageName(),DOCS))throw new ProbeFailure("root-window-changed");
            expectedWindow=active.getWindowId();
        }finally{active.recycle();}
        long end=SystemClock.elapsedRealtime()+15000;
        RootNavigation.Observation result=RootNavigation.select(new RootNavigation.Driver(){
            public RootNavigation.Observation observeAndClick()throws Exception{return rootAttempt(expectedWindow);}
            public boolean waitForReobserve(){
                if(SystemClock.elapsedRealtime()>=end)return false;
                SystemClock.sleep(250);waitForIdleSync();
                return SystemClock.elapsedRealtime()<end;
            }
        });
        // A refused action or a disappearing drawer is never success. The
        // subsequent actual fixture row, grant and independent readback remain mandatory.
        switch(result){
            case CLICKED:return;
            case LIST_MISSING:throw new ProbeFailure("root-list-not-observed");
            case ROW_MISSING:throw new ProbeFailure("root-row-not-observed");
            case LIST_AMBIGUOUS:throw new ProbeFailure("ambiguous-root-list");
            case ROW_AMBIGUOUS:throw new ProbeFailure("ambiguous-root-row");
            case NOT_ACTIONABLE:throw new ProbeFailure("root-row-not-actionable");
            case STALE:throw new ProbeFailure("root-stale-window");
            case CLICK_REFUSED:throw new ProbeFailure("root-click-refused");
            case WINDOW_CHANGED:throw new ProbeFailure("root-window-changed");
            default:throw new AssertionError("root navigation contract");
        }
    }
    private void folder()throws Exception{
        step="picker-open";await(()->pkg(DOCS),15000);need(pkg(DOCS));
        // Always navigate to the explicit local root. No recent/cloud search,
        // URI construction, provider bypass or alternative package.
        step="picker-drawer";tap(DOCS,"Show roots");step="picker-root";downloadsRoot();step="picker-folder";documentTap(FOLDER);
    }
    private void open(String tag,String member)throws Exception{
        step="picker-button";button(lab,tag,false);step="picker-open";await(()->pkg(DOCS),15000);
        if(member==null){backToLab();step="picker-cancel-status";status("Picker cancelled",15000);return;}
        folder();step="picker-file";documentTap(member);step="picker-selection-return";await(()->pkg(TARGET),20000);
    }
    // Diagnostic observation only after an actual Save return timeout.
    // Never press a replace/overwrite confirmation, never infer success.
    private String saveReturnReason(){
        try{
            if(pkg(DOCS)){
                if(visible(DOCS,"Replace","REPLACE","Overwrite","OVERWRITE"))return "save-replace-action-visible";
                AccessibilityNodeInfo editable=unique(DOCS,true);
                if(editable!=null){editable.recycle();if(visible(DOCS,"Save","SAVE"))return "save-form-visible";}
            }
        }catch(Throwable ignored){}
        return "timeout";
    }
    private void create(String name)throws Exception{
        step="picker-button";button(lab,"save",false);folder();step="save-filename";
        await(()->{AccessibilityNodeInfo n=unique(DOCS,true);if(n==null)return false;n.recycle();return true;},15000);
        AccessibilityNodeInfo box=unique(DOCS,true);need(box!=null);
        try{Bundle b=new Bundle();b.putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE,name);
            need(box.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT,b));}
        finally{box.recycle();}
        await(()->{AccessibilityNodeInfo n=unique(DOCS,true);if(n==null)return false;try{return equal(n.getText(),name);}finally{n.recycle();}},10000);
        step="save-click";tap(DOCS,"Save","SAVE");step="save-create-return";
        try{await(()->pkg(TARGET),20000);}
        catch(ProbeFailure e){if("timeout".equals(e.reason))throw new ProbeFailure(saveReturnReason());throw e;}
        step="save-verified-status";status("Saved and verified new graded MP4",120000);
    }
    private void launchDesk()throws Exception{
        step="desk-launch";desk=startActivitySync(new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
            .setClassName(TARGET,"org.geminert6.cut.MainActivity").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
        step="desk-ready";await(()->pkg(TARGET)&&readyDesk(),60000);
    }
    private void launchPilot()throws Exception{
        // Observe only the real Activity lifecycle. No instrumentation picker
        // monitor or substitute ActivityResult is installed.
        step="pilot-entry";need(openedLab==null);button(desk,"Paired Color Pilot · experimental",true);
        step="pilot-confirm";tap(TARGET,"Open pilot","OPEN PILOT");
        step="pilot-resume";await(()->openedLab!=null,15000);lab=openedLab;need(lab!=null);
        step="pilot-enter";await(()->enabled("enter"),15000);button(lab,"enter",false);
        step="pilot-ready";await(()->!enabled("enter")&&(enabled("source")||enabled("curve")||enabled("save")),60000);
    }
    private void closeLab()throws Exception{
        step="lab-close";Activity old=lab;need(old!=null);runOnMainSync(old::finish);
        await(()->{boolean[] done={false};runOnMainSync(()->done[0]=old.isDestroyed());return done[0]&&pkg(TARGET);},15000);lab=null;
    }
    private boolean reviewCovered(){
        boolean[] covered={false};runOnMainSync(()->{
            View v=lab.getWindow().getDecorView().findViewWithTag("review-cover");
            covered[0]=v!=null&&v.getVisibility()==View.VISIBLE;
        });return covered[0];
    }
    private void reviewReady(boolean verified)throws Exception{
        step="review-ready";runOnMainSync(()->{
            View v=lab.getWindow().getDecorView().findViewWithTag("review-surface");
            if(v!=null)v.requestRectangleOnScreen(new Rect(0,0,v.getWidth(),v.getHeight()),true);
        });
        await(()->enabled("review-source")&&enabled("review-output")==verified&&!enabled("review-stop")&&reviewCovered()
            &&text("review-status").equals("Review stopped · choose a source or verified render."),20000);
    }
    private void reviewPlay(boolean verified)throws Exception{
        reviewReady(verified);
        String tag=verified?"review-output":"review-source",label=verified?"Verified render playback":"Original playback";
        step="review-play";button(lab,tag,false);
        step="review-observed";await(()->{
            String status=text("review-status");
            return (status.equals(label+": advancing.")&&!reviewCovered())||
                (status.equals(label+": completed.")&&reviewCovered()&&!enabled("review-stop"));
        },35000);
        // Require actual completion/lease release for both tiny clips.
        // The original-review stage separately exercises explicit early Stop.
        step="review-release";
        await(()->!enabled("review-stop")&&reviewCovered()&&enabled(tag)
            &&text("review-status").equals(label+": completed."),35000);
    }
    private void originalReview()throws Exception{
        reviewPlay(false);
        // Then exercise a separate explicit early stop, without waiting for
        // a playback proof. Both controls must actually be enabled/activated.
        step="review-play";button(lab,"review-source",false);
        step="review-explicit-stop";button(lab,"review-stop",false);
        reviewReady(false);
        // Real Activity destruction while another review request is active;
        // re-open must neither adopt a late fd nor auto-play.
        step="review-play";button(lab,"review-source",false);
        step="review-close-active";need(enabled("review-stop"));closeLab();launchPilot();
        reviewReady(false);
        step="review-reopened-controls";need(enabled("curve")&&enabled("curve3")&&text("selection").contains("64,000 stereo sample pairs"));
    }
    private void grade(String tag,String member,String kind,int strength,String output,boolean reopen,boolean cancel)throws Exception{
        open(tag,member);step="grade-selected-status";status("Validated local "+kind+" curve",30000);
        step="grade-strength";button(lab,strength==50?"half":"full",false);step="grade-apply";button(lab,"apply",false);step="grade-saved-status";status("Saved grade: "+strength+"%",30000);
        step="grade-saved-controls";need(text("amount").equals(strength+"% · saved")&&enabled("render"));
        if(reopen){closeLab();launchPilot();step="grade-reopen-controls";need(text("amount").equals(strength+"% · saved")&&text("recipe").startsWith(kind+" .cube")&&enabled("render"));}
        if(cancel){
            step="render-start";button(lab,"render",false);step="render-cancel";button(lab,"cancel",false);
            step="render-cancel-status";await(()->enabled("render")&&text("status").startsWith("Stopped:"),120000);
        }
        step="render-start";button(lab,"render",false);step="render-verified-status";status("Verified grade, picture and stereo",360000);
        step="render-controls";need(enabled("save")&&!enabled("curve")&&!enabled("render"));
        if(reopen){closeLab();launchPilot();step="render-reopen-status";status("Recovered verified grade",80000);step="render-reopen-controls";need(enabled("save"));}
        if(cancel){
            // The existing 1D-half exact render/reopen/cancellation stages
            // remain mandatory; add actual private edited playback before save.
            reviewPlay(true);
            step="review-reopened-controls";need(enabled("save")&&!enabled("curve")&&!enabled("render"));
            pass();
            open("save",null);step="save-cancel-controls";need(enabled("save"));
        }
        create(output);step="saved-controls";need(!enabled("save")&&enabled("curve")&&enabled("render"));
    }
    @Override public void onCreate(Bundle b){super.onCreate(b);start();}
    @Override public void onStart(){
        boolean ok=false;Bundle result=new Bundle();Application app=(Application)getTargetContext().getApplicationContext();
        try{
            need(TARGET.equals(getTargetContext().getPackageName())&&Build.VERSION.SDK_INT==34
                &&java.util.Arrays.asList(Build.SUPPORTED_ABIS).contains("x86_64")&&("ranchu".equals(Build.HARDWARE)||"goldfish".equals(Build.HARDWARE)));
            runOnMainSync(()->app.registerActivityLifecycleCallbacks(observer));
            ui=getUiAutomation();need(ui!=null);
            // Test-side UI observation requests resource IDs already exposed
            // by system accessibility, not a new app permission or data grant.
            AccessibilityServiceInfo info=ui.getServiceInfo();need(info!=null);
            info.flags|=AccessibilityServiceInfo.FLAG_REPORT_VIEW_IDS;ui.setServiceInfo(info);
            mark("picker=actual-system-documentsui");
            launchDesk();launchPilot();step="opt-in-controls";need(enabled("source")&&!enabled("curve")&&!enabled("render"));pass();
            open("source",null);step="source-cancel-controls";need(enabled("source")&&!enabled("render"));pass();
            open("source",SOURCE);step="source-import-status";status("Exact linked source imported",240000);
            step="source-import-controls";need(text("selection").contains("40 frames")&&text("selection").contains("64,000 stereo sample pairs")&&enabled("curve")&&enabled("curve3"));pass();
            originalReview();pass();
            open("curve",THREE);step="refusal-status";status("does not match the explicitly chosen LUT type",30000);step="refusal-controls";need(!enabled("apply")&&!enabled("render"));pass();
            open("curve","bad-domain.cube");step="refusal-status";status("Unsupported bounded unit-domain RGB 1D .cube curve",30000);step="refusal-controls";need(!enabled("apply")&&!enabled("render"));pass();
            grade("curve",ONE,"1D",50,"cut-pilot-1d-half.mp4",true,true);pass();
            grade("curve",ONE,"1D",100,"cut-pilot-1d-full.mp4",false,false);pass();
            grade("curve3",THREE,"3D",50,"cut-pilot-3d-half.mp4",true,false);pass();
            grade("curve3",THREE,"3D",100,"cut-pilot-3d-full.mp4",true,false);pass();
            closeLab();launchPilot();step="desk-reopen-controls";need(text("amount").equals("100% · saved")&&text("recipe").startsWith("3D .cube")&&!enabled("save")&&enabled("render"));pass();
            closeLab();step="desk-close";runOnMainSync(desk::finish);Activity last=desk;
            await(()->{boolean[] done={false};runOnMainSync(()->done[0]=last.isDestroyed());return done[0];},15000);pass();ok=true;
        }catch(Throwable e){if(phase<PHASES.length){mark("stage="+PHASES[phase]+" result=failed");failureDiagnostic(e);}}
        finally{runOnMainSync(()->app.unregisterActivityLifecycleCallbacks(observer));result.putString("stream","\nCUT_FILES_PILOT_V1 overall="+(ok?"passed":"failed")+"\n");finish(ok?Activity.RESULT_OK:Activity.RESULT_CANCELED,result);}
    }
}
