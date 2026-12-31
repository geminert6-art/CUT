package org.geminert6.cut;

import android.app.Activity;
import android.app.Instrumentation;
import android.content.Intent;
import android.content.IntentFilter;
import android.net.Uri;
import android.os.Bundle;
import android.os.SystemClock;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.SeekBar;
import android.widget.TextView;
import cutnative.Cutnative;
import cutnative.HighProject;
import cutnative.HighStore;
import org.json.JSONObject;

import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.concurrent.atomic.AtomicBoolean;

/** Actual Activity and ContentResolver exercise on the explicit disposable
 * software-only QA build. Picker results are intercepted and synthetic; this
 * does not claim system DocumentsUI, physical hardware, or user-media proof. */
public final class SoftwareUiEditorQualification extends Instrumentation {
    private static final String AUTHORITY="org.geminert6.cut.qa.fixture";
    private static final String FIXTURES="CUT-software-ui-qa-fixtures",STORE="CUT-high-v2-software-ui-qa";
    private Activity activity;
    private String stage="qa-build";
    private File fixtures;
    private final AtomicBoolean stop=new AtomicBoolean();
    private void mark(String value){Bundle b=new Bundle();b.putString("stream","\nCUT_UI_V1 "+value+"\n");sendStatus(0,b);}
    private void pass(){mark("stage="+stage+" result=passed");}
    private static void need(boolean b)throws IOException{if(!b)throw new IOException("Software-only UI qualification assertion failed");}
    @Override public void onCreate(Bundle args){super.onCreate(args);start();}
    private void asset(String name)throws IOException{
        File output=new File(fixtures,name);need(output.createNewFile());
        try(InputStream in=getContext().getAssets().open(name);FileOutputStream out=new FileOutputStream(output)){
            byte[] b=new byte[131072];for(int n;(n=in.read(b))!=-1;)if(n>0)out.write(b,0,n);out.getFD().sync();
        }
    }
    interface Check {boolean done()throws Exception;}
    private void await(Check check,long millis)throws Exception{
        long deadline=SystemClock.elapsedRealtime()+millis;
        while(SystemClock.elapsedRealtime()<deadline){
            waitForIdleSync();if(check.done())return;SystemClock.sleep(50);
        }
        throw new IOException("UI phase did not complete by deadline");
    }
    private void launch()throws Exception {
        Intent intent=new Intent(getTargetContext(),HighProfileLabActivity.class)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK).putExtra(HighProfileLabActivity.QA_EXTRA,true);
        activity=startActivitySync(intent);waitForIdleSync();
        need(activity instanceof HighProfileLabActivity);
        await(()->enabled("editor-open")||enabled("editor-save"),30_000);
    }
    private void close() {
        Activity a=activity;activity=null;if(a!=null){runOnMainSync(a::finish);waitForIdleSync();}
    }
    private View view(String tag){
        return activity.getWindow().getDecorView().findViewWithTag(tag);
    }
    private boolean enabled(String tag) {
        final boolean[] value={false};runOnMainSync(()->{View v=view(tag);value[0]=v!=null&&v.isEnabled();});return value[0];
    }
    private String text(String tag) {
        final String[] value={""};runOnMainSync(()->{View v=view(tag);if(v instanceof TextView)value[0]=((TextView)v).getText().toString();});return value[0];
    }
    private void click(String tag)throws Exception {
        final boolean[] ok={false};runOnMainSync(()->{View v=view(tag);ok[0]=v instanceof Button&&v.isEnabled()&&v.performClick();});
        need(ok[0]);waitForIdleSync();
    }
    private void edit(String tag,String value)throws Exception{
        final boolean[] ok={false};runOnMainSync(()->{View v=view(tag);if(v instanceof EditText&&v.isEnabled()){((EditText)v).setText(value);ok[0]=true;}});
        need(ok[0]);
    }
    private void document(String tag,String action,String member)throws Exception {
        // Intercept only the exact user-facing intent, never arbitrary activity or network.
        IntentFilter filter=new IntentFilter(action);filter.addCategory(Intent.CATEGORY_OPENABLE);filter.addDataType("video/mp4");
        Intent selected=new Intent().setData(Uri.parse("content://"+AUTHORITY+"/"+member))
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION|Intent.FLAG_GRANT_WRITE_URI_PERMISSION);
        ActivityMonitor mon=addMonitor(filter,new ActivityResult(Activity.RESULT_OK,selected),true);
        try{click(tag);await(()->mon.getHits()==1,5_000);need(mon.getHits()==1);}
        finally{removeMonitor(mon);}
    }
    private void visibleControls()throws Exception {
        final boolean[] ok={false};
        runOnMainSync(()->{
            View in=view("editor-first-bar"),out=view("editor-end-bar"),first=view("editor-first"),last=view("editor-end");
            ok[0]=in instanceof SeekBar&&out instanceof SeekBar&&first instanceof EditText&&last instanceof EditText
                    &&in.getContentDescription()!=null&&out.getContentDescription()!=null
                    &&first.getContentDescription()!=null&&last.getContentDescription()!=null
                    &&activity.getWindow().getDecorView().getWidth()>0;
        });
        need(ok[0]);
    }
    private void cleanup()throws Exception {
        if(fixtures==null)return;
        for(String n:new String[]{"silent.mp4","tone.mp4","output.mp4","bad-output.mp4"}){
            File f=new File(fixtures,n);if(f.exists()){need(f.equals(f.getCanonicalFile()));need(f.delete());}
        }
        need(fixtures.delete());fixtures=null;
    }
    @Override public void onStart(){
        Bundle report=new Bundle();boolean success=false;
        try{
            mark("lane=SOFTWARE_ONLY");mark("picker=synthetic-result");
            need(HighProfileQaBuild.SOFTWARE_EDITOR_QA);
            HighProfileCodecs.requireSoftwareGuest(1280,720,new HighProfileClock.Rate(30,1));
            File root=getTargetContext().getNoBackupFilesDir().getCanonicalFile(),storeRoot=new File(root,STORE);
            need(!storeRoot.exists());fixtures=new File(root,FIXTURES);need(fixtures.mkdir());
            asset("silent.mp4");asset("tone.mp4");
            need(new File(fixtures,"output.mp4").createNewFile());need(new File(fixtures,"bad-output.mp4").createNewFile());pass();

            stage="activity-launch";launch();visibleControls();need(!enabled("editor-render"));pass();
            stage="audio-refusal";
            document("editor-open",Intent.ACTION_OPEN_DOCUMENT,"tone.mp4");
            await(()->text("editor-status").contains("audio is never discarded"),60_000);
            need(!enabled("editor-render")&&text("editor-selection").contains("No admitted video"));pass();

            stage="silent-import";
            document("editor-open",Intent.ACTION_OPEN_DOCUMENT,"silent.mp4");
            await(()->text("editor-status").contains("All original frames decoded and verified"),180_000);
            need(text("editor-selection").contains("96 source frames")&&text("editor-capability").contains("SOFTWARE ONLY"));pass();

            stage="exact-trim";
            edit("editor-first","8");edit("editor-end","48");
            need(text("editor-clock").contains("40 frames")&&text("editor-clock").contains("not saved")&&!enabled("editor-render"));
            click("editor-in-plus");need(text("editor-first").equals("9"));click("editor-in-minus");need(text("editor-first").equals("8"));
            click("editor-trim");await(()->text("editor-status").contains("Exact selection saved"),30_000);
            need(text("editor-clock").contains("[8, 48)")&&enabled("editor-render"));pass();

            stage="project-reopen";close();launch();
            need(text("editor-first").equals("8")&&text("editor-end").equals("48")&&text("editor-clock").contains("40 frames"));pass();

            stage="private-preview";click("editor-play");
            await(()->text("editor-preview-note").contains("Playing private original"),30_000);
            if(enabled("editor-stop"))click("editor-stop");
            await(()->!text("editor-preview-note").contains("Playing"),10_000);pass();

            stage="native-render";click("editor-probe");
            await(()->text("editor-status").contains("Exact named pair advertises"),30_000);
            click("editor-render");await(()->text("editor-status").contains("Native encode and independent decode passed"),300_000);
            need(enabled("editor-save")&&!enabled("editor-trim")&&!enabled("editor-render"));
            HighProfilePendingReceipt pending=HighProfilePendingReceipt.read(storeRoot);
            need(pending!=null&&pending.lane==HighProfileCodecs.Lane.SOFTWARE_ONLY_EMULATOR&&pending.first==8&&pending.end==48&&pending.sourceFrames==96);
            HighStore store=Cutnative.openHighStore(storeRoot.getCanonicalPath());HighProject project=store.open(pending.project);
            need(pending.binds(new JSONObject(project.state()),HighProfileCodecs.Lane.SOFTWARE_ONLY_EMULATOR));
            File privateOutput=pending.verify(root,stop);pass();

            stage="receipt-reopen";close();launch();need(enabled("editor-save")&&!enabled("editor-open"));
            need(text("editor-status").contains("Recovered verified private output"));pass();

            stage="failed-save-retains";
            document("editor-save",Intent.ACTION_CREATE_DOCUMENT,"bad-output.mp4");
            await(()->text("editor-status").contains("Destination read-back did not match"),60_000);
            need(enabled("editor-save")&&privateOutput.isFile()&&HighProfilePendingReceipt.read(storeRoot)!=null);pass();

            stage="verified-save";
            document("editor-save",Intent.ACTION_CREATE_DOCUMENT,"output.mp4");
            await(()->text("editor-status").contains("Saved and independently verified destination read-back"),60_000);
            File output=new File(fixtures,"output.mp4");
            need(output.length()==pending.bytes&&pending.sha.equals(HighProfilePendingReceipt.digest(new FileInputStream(output),pending.bytes,stop)));
            HighProfileVideoRenderer.ProposedSource actual=HighProfileVideoRenderer.inspectAuthorized(getTargetContext(),output,stop);
            need(actual.width==1280&&actual.height==720&&actual.rate.num==30&&actual.frames==40);
            HighProfileVideoRenderer.proveSoftwareOnlySourceForQualification(getTargetContext(),output,actual,pending.decoder,stop);
            need(!enabled("editor-save")&&enabled("editor-open"));pass();

            stage="private-output-cleanup";need(!privateOutput.exists()&&HighProfilePendingReceipt.read(storeRoot)==null);
            close();cleanup();pass();success=true;
        }catch(Throwable failure){mark("stage="+stage+" result=failed");}
        finally{
            try{close();cleanup();}catch(Exception ignored){success=false;}
            report.putString("stream","\nCUT_UI_V1 overall="+(success?"passed":"failed")+"\n");
            finish(success?Activity.RESULT_OK:Activity.RESULT_CANCELED,report);
        }
    }
}
