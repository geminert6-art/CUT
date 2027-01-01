package org.geminert6.cut.colorpilot.qualification;

import android.app.Activity;
import android.app.Application;
import android.accessibilityservice.AccessibilityService;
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
    private static final String[] PHASES={"opt-in","actual-chooser-cancel","local-source","wrong-kind-refused","nonunit-refused",
        "1d-half-save","1d-full-save","3d-half-save","3d-full-save","desk-reopen","cleanup"};
    private Activity desk,lab;private volatile Activity openedLab;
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
    private static void need(boolean b)throws IOException{if(!b)throw new IOException("Files qualification contract");}
    private void mark(String v){Bundle b=new Bundle();b.putString("stream","\nCUT_FILES_PILOT_V1 "+v+"\n");sendStatus(0,b);}
    private void pass(){mark("stage="+PHASES[phase++]+" result=passed");}
    private void await(Check test,long ms)throws Exception{
        long until=SystemClock.elapsedRealtime()+ms;
        do{waitForIdleSync();if(test.test())return;SystemClock.sleep(80);}while(SystemClock.elapsedRealtime()<until);
        throw new IOException("Expected actual widget state not reached");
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
        boolean[] clicked={false};
        runOnMainSync(()->{View root=a.getWindow().getDecorView(),v=title?byText(root,key):root.findViewWithTag(key);
            if(!(v instanceof Button)||!v.isShown()||!v.isEnabled())return;
            v.requestRectangleOnScreen(new Rect(0,0,v.getWidth(),v.getHeight()),true);Rect r=new Rect();
            if(v.getGlobalVisibleRect(r)&&r.width()>0&&r.height()>0)clicked[0]=v.performClick();
        });need(clicked[0]);waitForIdleSync();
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
        need(depth<=40&&result.size()<=8);
        if(!equal(n.getPackageName(),packageName))return;
        boolean matches=editable?n.isEditable():false;
        for(String s:names)matches|=equal(n.getText(),s)||equal(n.getContentDescription(),s);
        if(matches&&n.isVisibleToUser()&&n.isEnabled())result.add(AccessibilityNodeInfo.obtain(n));
        need(n.getChildCount()<=100);
        for(int i=0;i<n.getChildCount();i++){AccessibilityNodeInfo c=n.getChild(i);if(c!=null)try{collect(c,packageName,names,editable,result,depth+1);}finally{c.recycle();}}
    }
    private AccessibilityNodeInfo unique(String name,boolean editable,String... labels)throws Exception{
        AccessibilityNodeInfo root=ui.getRootInActiveWindow();if(root==null)return null;
        List<AccessibilityNodeInfo> found=new ArrayList<>();
        try{if(equal(root.getPackageName(),name))collect(root,name,labels,editable,found,0);}
        finally{root.recycle();}
        if(found.size()==1)return found.get(0);
        for(AccessibilityNodeInfo n:found)n.recycle();
        if(found.size()>1)throw new IOException("Ambiguous actual Files widget");
        return null;
    }
    private boolean visible(String name,String... labels)throws Exception{
        AccessibilityNodeInfo n=unique(name,false,labels);if(n==null)return false;n.recycle();return true;
    }
    private void tap(String packageName,String... labels)throws Exception{
        await(()->visible(packageName,labels),15000);
        AccessibilityNodeInfo n=unique(packageName,false,labels);need(n!=null);
        boolean clicked=false;
        try{for(int i=0;i<7&&n!=null;i++){
            if(!equal(n.getPackageName(),packageName))break;
            if(n.isClickable()&&n.isVisibleToUser()&&n.isEnabled()){
                clicked=n.performAction(AccessibilityNodeInfo.ACTION_CLICK);break;
            }
            AccessibilityNodeInfo parent=n.getParent();n.recycle();n=parent;
        }}finally{if(n!=null)n.recycle();}
        need(clicked);
    }
    private void backToLab()throws Exception{
        need(pkg(DOCS)&&ui.performGlobalAction(AccessibilityService.GLOBAL_ACTION_BACK));
        await(()->pkg(TARGET),15000);
    }
    private void folder()throws Exception{
        await(()->pkg(DOCS),15000);need(pkg(DOCS));
        // Always navigate to the explicit local root. No recent/cloud search,
        // URI construction, provider bypass or alternative package.
        tap(DOCS,"Show roots");tap(DOCS,"Downloads");tap(DOCS,FOLDER);
    }
    private void open(String tag,String member)throws Exception{
        button(lab,tag,false);await(()->pkg(DOCS),15000);
        if(member==null){backToLab();status("Picker cancelled",15000);return;}
        folder();tap(DOCS,member);await(()->pkg(TARGET),20000);
    }
    private void create(String name)throws Exception{
        button(lab,"save",false);folder();
        await(()->{AccessibilityNodeInfo n=unique(DOCS,true);if(n==null)return false;n.recycle();return true;},15000);
        AccessibilityNodeInfo box=unique(DOCS,true);need(box!=null);
        try{Bundle b=new Bundle();b.putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE,name);
            need(box.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT,b));}
        finally{box.recycle();}
        await(()->{AccessibilityNodeInfo n=unique(DOCS,true);if(n==null)return false;try{return equal(n.getText(),name);}finally{n.recycle();}},10000);
        tap(DOCS,"Save","SAVE");await(()->pkg(TARGET),20000);
        status("Saved and verified new graded MP4",120000);
    }
    private void launchDesk()throws Exception{
        desk=startActivitySync(new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
            .setClassName(TARGET,"org.geminert6.cut.MainActivity").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
        await(()->pkg(TARGET)&&readyDesk(),60000);
    }
    private void launchPilot()throws Exception{
        // Observe only the real Activity lifecycle. No instrumentation picker
        // monitor or substitute ActivityResult is installed.
        need(openedLab==null);button(desk,"Paired Color Pilot · experimental",true);
        tap(TARGET,"Open pilot","OPEN PILOT");
        await(()->openedLab!=null,15000);lab=openedLab;need(lab!=null);
        await(()->enabled("enter"),15000);button(lab,"enter",false);
        await(()->!enabled("enter")&&(enabled("source")||enabled("curve")||enabled("save")),60000);
    }
    private void closeLab()throws Exception{
        Activity old=lab;need(old!=null);runOnMainSync(old::finish);
        await(()->{boolean[] done={false};runOnMainSync(()->done[0]=old.isDestroyed());return done[0]&&pkg(TARGET);},15000);lab=null;
    }
    private void grade(String tag,String member,String kind,int strength,String output,boolean reopen,boolean cancel)throws Exception{
        open(tag,member);status("Validated local "+kind+" curve",30000);
        button(lab,strength==50?"half":"full",false);button(lab,"apply",false);status("Saved grade: "+strength+"%",30000);
        need(text("amount").equals(strength+"% · saved")&&enabled("render"));
        if(reopen){closeLab();launchPilot();need(text("amount").equals(strength+"% · saved")&&text("recipe").startsWith(kind+" .cube")&&enabled("render"));}
        if(cancel){
            button(lab,"render",false);button(lab,"cancel",false);
            await(()->enabled("render")&&text("status").startsWith("Stopped:"),120000);
        }
        button(lab,"render",false);status("Verified grade, picture and stereo",360000);
        need(enabled("save")&&!enabled("curve")&&!enabled("render"));
        if(reopen){closeLab();launchPilot();status("Recovered verified grade",80000);need(enabled("save"));}
        if(cancel){open("save",null);need(enabled("save"));}
        create(output);need(!enabled("save")&&enabled("curve")&&enabled("render"));
    }
    @Override public void onCreate(Bundle b){super.onCreate(b);start();}
    @Override public void onStart(){
        boolean ok=false;Bundle result=new Bundle();Application app=(Application)getTargetContext().getApplicationContext();
        try{
            need(TARGET.equals(getTargetContext().getPackageName())&&Build.VERSION.SDK_INT==34
                &&java.util.Arrays.asList(Build.SUPPORTED_ABIS).contains("x86_64")&&("ranchu".equals(Build.HARDWARE)||"goldfish".equals(Build.HARDWARE)));
            runOnMainSync(()->app.registerActivityLifecycleCallbacks(observer));
            ui=getUiAutomation();need(ui!=null);mark("picker=actual-system-documentsui");
            launchDesk();launchPilot();need(enabled("source")&&!enabled("curve")&&!enabled("render"));pass();
            open("source",null);need(enabled("source")&&!enabled("render"));pass();
            open("source",SOURCE);status("Exact linked source imported",240000);
            need(text("selection").contains("40 frames")&&text("selection").contains("64,000 stereo sample pairs")&&enabled("curve")&&enabled("curve3"));pass();
            open("curve",THREE);status("does not match the explicitly chosen LUT type",30000);need(!enabled("apply")&&!enabled("render"));pass();
            open("curve","bad-domain.cube");status("Unsupported bounded unit-domain RGB 1D .cube curve",30000);need(!enabled("apply")&&!enabled("render"));pass();
            grade("curve",ONE,"1D",50,"cut-pilot-1d-half.mp4",true,true);pass();
            grade("curve",ONE,"1D",100,"cut-pilot-1d-full.mp4",false,false);pass();
            grade("curve3",THREE,"3D",50,"cut-pilot-3d-half.mp4",true,false);pass();
            grade("curve3",THREE,"3D",100,"cut-pilot-3d-full.mp4",true,false);pass();
            closeLab();launchPilot();need(text("amount").equals("100% · saved")&&text("recipe").startsWith("3D .cube")&&!enabled("save")&&enabled("render"));pass();
            closeLab();runOnMainSync(desk::finish);Activity last=desk;
            await(()->{boolean[] done={false};runOnMainSync(()->done[0]=last.isDestroyed());return done[0];},15000);pass();ok=true;
        }catch(Throwable e){if(phase<PHASES.length)mark("stage="+PHASES[phase]+" result=failed");}
        finally{runOnMainSync(()->app.unregisterActivityLifecycleCallbacks(observer));result.putString("stream","\nCUT_FILES_PILOT_V1 overall="+(ok?"passed":"failed")+"\n");finish(ok?Activity.RESULT_OK:Activity.RESULT_CANCELED,result);}
    }
}
