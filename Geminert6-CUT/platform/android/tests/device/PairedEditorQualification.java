package org.geminert6.cut;

import android.app.Activity;
import android.app.AlertDialog;
import android.app.Instrumentation;
import android.content.*;
import android.graphics.Rect;
import android.net.Uri;
import android.os.Bundle;
import android.os.SystemClock;
import android.view.View;
import android.widget.*;
import android.system.Os;
import cutnative.*;
import java.io.*;
import java.nio.file.Files;
import java.util.concurrent.atomic.AtomicBoolean;
import org.json.JSONObject;

/** Native Activity widgets + Android ContentResolver, canned picker RESULT. No real picker, hardware, physical speakers or ordinary CUT claim. */
public final class PairedEditorQualification extends Instrumentation {
    private static final String AUTH="org.geminert6.cut.qa.paired",FIX="CUT-paired-editor-fixtures",STORE="CUT-paired-editor-software-qa";
    private static final String[] PHASES={"opt-in","picker-cancel","paired-import","unsupported-preserved","exact-trim","reopen","cancel-render","actual-render","verified-preview","receipt-reopen","source-no-overwrite","failed-save-retains","verified-save","independent-readback","stale-output-refused","cleanup"};
    private int phase=0;private Activity a;private File root,area,fixtures,staleFile;private final AtomicBoolean stop=new AtomicBoolean();private boolean owns;
    @Override public void onCreate(Bundle b){super.onCreate(b);start();}
    private void mark(String s){Bundle b=new Bundle();b.putString("stream","\nCUT_PAIR_UI_V1 "+s+"\n");sendStatus(0,b);}
    private void passed(){mark("stage="+PHASES[phase++]+" result=passed");}
    private static void need(boolean b)throws IOException{if(!b)throw new IOException("Paired UI qualification assertion failed");}
    private interface Check{boolean ok()throws Exception;}
    private void await(Check c,long t)throws Exception{long end=SystemClock.elapsedRealtime()+t;while(SystemClock.elapsedRealtime()<end){waitForIdleSync();if(c.ok())return;SystemClock.sleep(40);}throw new IOException("UI did not reach the expected state");}
    private View view(String tag){return a.getWindow().getDecorView().findViewWithTag(tag);}
    private boolean enabled(String tag){boolean[] hit={false};runOnMainSync(()->{View v=view(tag);hit[0]=v!=null&&v.isEnabled();});return hit[0];}
    private String text(String tag){String[] s={""};runOnMainSync(()->{View v=view(tag);if(v instanceof TextView)s[0]=((TextView)v).getText().toString();});return s[0];}
    private void click(String tag)throws Exception{boolean[] hit={false};runOnMainSync(()->{View v=view(tag);if(!(v instanceof Button)||!v.isEnabled()||!v.isShown())return;
        v.requestRectangleOnScreen(new Rect(0,0,v.getWidth(),v.getHeight()),true);Rect rect=new Rect();if(v.getGlobalVisibleRect(rect)&&rect.width()>0&&rect.height()>0)hit[0]=v.performClick();});need(hit[0]);waitForIdleSync();}
    private void discardChoice(int which,String expected)throws Exception{
        boolean[] hit={false};runOnMainSync(()->{
            AlertDialog dialog=((PairEditorActivity)a).discardDialogForQa();
            if(dialog==null||!dialog.isShowing())return;
            Button b=dialog.getButton(which);hit[0]=b!=null&&b.isShown()&&b.isEnabled()&&b.getText().toString().equals(expected)&&b.performClick();
        });need(hit[0]);waitForIdleSync();
    }
    private boolean videoHidden(){boolean[] h={false};runOnMainSync(()->h[0]=view("video").getVisibility()==View.GONE);return h[0];}
    private void field(String tag,String value)throws Exception{boolean[] hit={false};runOnMainSync(()->{View v=view(tag);if(v instanceof EditText&&v.isEnabled()&&v.getContentDescription()!=null){((EditText)v).setText(value);hit[0]=true;}});need(hit[0]);}
    private void launch()throws Exception{
        // Launch the same disposable QA launcher entry present in the Android app drawer.
        Intent i=new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER).setClassName(getTargetContext().getPackageName(),"org.geminert6.cut.PairEditorLabLauncher").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        a=startActivitySync(i);waitForIdleSync();need(a instanceof PairEditorActivity);need(enabled("enter")&&!enabled("open")&&!enabled("render")&&text("lane").contains("SOFTWARE ONLY"));
        click("enter");await(()->enabled("open")||enabled("discard"),60000);
    }
    private void close()throws Exception{
        Activity last=a;if(last==null)return;
        runOnMainSync(last::finish);
        // Wait for actual Activity destruction, not merely the finish request.
        // The next launch must run onCreate and restore the durable state.
        await(()->{boolean[] gone={false};runOnMainSync(()->gone[0]=last.isDestroyed());return gone[0];},10000);
        a=null;
    }
    private void picker(String tag,String action,String member)throws Exception{
        IntentFilter filter=new IntentFilter(action);filter.addCategory(Intent.CATEGORY_OPENABLE);filter.addDataType("video/mp4");
        Intent selected=member==null?null:new Intent().setData(Uri.parse("content://"+AUTH+"/"+member)).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION|Intent.FLAG_GRANT_WRITE_URI_PERMISSION);
        ActivityMonitor mon=addMonitor(filter,new ActivityResult(member==null?Activity.RESULT_CANCELED:Activity.RESULT_OK,selected),true);
        try{click(tag);await(()->mon.getHits()==1,7000);need(mon.getHits()==1);}finally{removeMonitor(mon);}
    }
    private void awaitStatus(String s,long t)throws Exception{await(()->text("status").contains(s),t);}
    private void asset(String name)throws Exception{File f=new File(fixtures,name);need(f.createNewFile());try(InputStream in=getContext().getAssets().open(name);FileOutputStream out=new FileOutputStream(f)){
        byte[] b=new byte[131072];for(int n;(n=in.read(b))!=-1;)if(n>0)out.write(b,0,n);out.getFD().sync();}Os.chmod(f.getPath(),0600);}
    private static void rmTree(File base,File f)throws Exception{need(f.equals(f.getCanonicalFile())&&f.toPath().startsWith(base.toPath()));
        if(f.isDirectory()){File[] kids=f.listFiles();need(kids!=null);for(File kid:kids)rmTree(base,kid);}Files.delete(f.toPath());}
    private void clean()throws Exception{
        close();if(staleFile!=null&&staleFile.isFile()){PairEditorFiles.removeGenerated(root,staleFile);staleFile=null;}
        if(owns){if(fixtures.exists())rmTree(fixtures,fixtures);if(area.exists())rmTree(area,area);need(getTargetContext().getSharedPreferences(PairEditorActivity.PREFS,0).edit().remove("current").commit());owns=false;}
    }
    @Override public void onStart(){Bundle result=new Bundle();boolean success=false;
        try{need(HighProfileQaBuild.PAIRED_EDITOR_QA&&HighProfileQaBuild.PAIRED_AV_QA&&!HighProfileQaBuild.SOFTWARE_EDITOR_QA);
            HighProfileCodecs.requireSoftwareGuest(1280,720,new HighProfileClock.Rate(30,1));mark("lane=SOFTWARE_ONLY");mark("picker=synthetic-result");
            root=getTargetContext().getNoBackupFilesDir().getCanonicalFile();area=new File(root,STORE);fixtures=new File(root,FIX);
            need(!area.exists()&&!fixtures.exists()&&!getTargetContext().getSharedPreferences(PairEditorActivity.PREFS,0).contains("current")&&fixtures.mkdir());owns=true;asset("paired-av.mp4");asset("silent.mp4");asset("paired-reference-trim.pcm");
            for(String n:new String[]{"bad.mp4","result.mp4"}){File f=new File(fixtures,n);need(f.createNewFile());Os.chmod(f.getPath(),0600);}
            File selected=new File(fixtures,"paired-av.mp4");String original=HighPairNative.hash(selected,stop);
            launch();need(!enabled("render")&&text("bounds").contains("96 frames"));passed();
            picker("open",Intent.ACTION_OPEN_DOCUMENT,null);awaitStatus("Picker cancelled",10000);need(!enabled("render"));passed();
            picker("open",Intent.ACTION_OPEN_DOCUMENT,"paired-av.mp4");awaitStatus("Imported and verified both tracks",240000);need(text("selection").contains("96 source frames")&&enabled("render"));passed();
            String[] ids=new File(area,"projects").list();need(ids!=null&&ids.length==1);HighPairProject p=Cutnative.openHighPairStore(area.getPath()).open(ids[0]);
            JSONObject before=new JSONObject(p.state());String initialRev=before.getString("revision");need(original.equals(before.getString("originalSha")));
            picker("open",Intent.ACTION_OPEN_DOCUMENT,"silent.mp4");awaitStatus("Stopped:",90000);String[] staged=new File(area,"stage").list();need(staged!=null&&staged.length==0);
            need(new JSONObject(p.state()).getString("revision").equals(initialRev)&&enabled("render")&&HighPairNative.hash(selected,stop).equals(original));passed();
            field("first","48");field("end","8");need(!enabled("apply")&&!enabled("render"));field("first","8");field("end","48");
            need(text("clock").contains("64000 stereo sample pairs")&&text("clock").contains("not applied")&&!enabled("render"));click("apply");awaitStatus("Exact linked selection saved",30000);
            JSONObject trim=new JSONObject(p.state());String rev=trim.getString("revision");need(!rev.equals(initialRev)&&trim.getLong("firstSample")==12800&&trim.getLong("endSample")==76800);
            boolean rejected=false;try{p.files(initialRev);}catch(Exception e){rejected=true;}need(rejected);passed();
            // Crash before the first receipt rename: a lone incomplete .new
            // must NOT block a real session reopen or become a committed receipt.
            close();File base=PairEditorFiles.receipt(area).getBaseFile(),uncommitted=new File(base+".new");
            need(!base.exists()&&!new File(base+".bak").exists()&&uncommitted.createNewFile());
            try(FileOutputStream stream=new FileOutputStream(uncommitted)){stream.write("{\"v\":".getBytes(java.nio.charset.StandardCharsets.UTF_8));stream.getFD().sync();}
            need(PairEditorFiles.read(area)==null);launch();
            need(text("first").equals("8")&&text("end").equals("48")&&text("clock").contains("40 frames")&&enabled("render")&&!enabled("save")&&!base.exists());mark("recovery loneNew=ignored");passed();
            click("render");click("cancel");await(()->enabled("render")&&text("status").startsWith("Stopped:"),120000);
            need(PairEditorFiles.read(area)==null&&new JSONObject(p.state()).getString("revision").equals(rev));passed();
            // Deterministically request cancellation immediately AFTER the
            // actual AtomicFile commit and before its output readback. The
            // worker must still deliver the durable receipt to the live UI.
            need(PairEditorFiles.STOP_AT_COMMITTED_BOUNDARY_FOR_QA.compareAndSet(false,true));
            click("render");awaitStatus("Both tracks rendered and independently verified",420000);
            need(!PairEditorFiles.STOP_AT_COMMITTED_BOUNDARY_FOR_QA.get()&&enabled("save")&&enabled("discard")&&!enabled("render")&&!enabled("apply"));
            JSONObject receipt=PairEditorFiles.read(area);need(receipt!=null&&receipt.getLong("frames")==40&&receipt.getLong("samples")==64000&&receipt.getString("rev").equals(rev));
            File generated=PairEditorFiles.verify(root,p,receipt,stop);mark("recovery postCommitCancel=retained");passed();
            click("preview");await(()->text("preview-note").contains("Playing verified paired MP4")&&text("preview-note").contains("observed"),30000);
            need(enabled("stop-preview")&&!videoHidden());click("stop-preview");
            await(()->!enabled("stop-preview")&&videoHidden()&&!text("preview-note").contains("Playing"),10000);
            need(PairEditorFiles.verify(root,p,PairEditorFiles.read(area),stop).equals(generated));
            mark("preview playback=observed stop=confirmed");passed();
            close();launch();need(enabled("save")&&!enabled("open")&&text("status").contains("Recovered verified private pair"));passed();
            picker("save",Intent.ACTION_CREATE_DOCUMENT,"paired-av.mp4");awaitStatus("Nothing was overwritten",20000);
            need(enabled("save")&&HighPairNative.hash(selected,stop).equals(original)&&generated.exists());passed();
            picker("save",Intent.ACTION_CREATE_DOCUMENT,"bad.mp4");awaitStatus("Destination read-back did not match",30000);
            need(enabled("save")&&PairEditorFiles.verify(root,p,PairEditorFiles.read(area),stop).equals(generated));passed();
            picker("save",Intent.ACTION_CREATE_DOCUMENT,"result.mp4");awaitStatus("Saved and verified destination read-back",40000);File saved=new File(fixtures,"result.mp4");
            need(HighPairNative.hash(saved,stop).equals(receipt.getString("sha"))&&!generated.exists()&&PairEditorFiles.read(area)==null&&enabled("render"));passed();
            AacEditProof edit=AacEditProof.read(saved);need(edit.present==64000);
            String vd=HighProfileCodecs.softwareOnlyCandidates(1280,720,new HighProfileClock.Rate(30,1),false,0).get(0).name;
            HighProfileVideoRenderer.provePairedSoftwareVideoMember(getTargetContext(),saved,40,vd,stop);
            File decoded=new File(fixtures,"decoded.pcm"),ref=new File(fixtures,"paired-reference-trim.pcm");
            try(HighProfileVideoRenderer.OwnedFd fd=HighProfileVideoRenderer.OwnedFd.open(root,saved,false)){
                String named=HighPairNative.reopenedSoftwareDecoderForQa(fd);NativeMedia.Counts n=NativeMedia.audio(saved,1,decoded,stop,new AacPresentationClock(edit),named);
                need(n.channels==2&&n.samples==64000&&decoded.length()==256000&&ref.length()==256000);
                NativeMedia.sameAudio(ref,decoded,stop);HighPairNative.stillNamesFile(fd,saved);need(HighPairNative.hash(saved,stop).equals(receipt.getString("sha")));}
            mark("verified frames=40 stereoPairs=64000");passed();
            click("render");awaitStatus("Both tracks rendered and independently verified",420000);JSONObject second=PairEditorFiles.read(area);staleFile=PairEditorFiles.verify(root,p,second,stop);
            String later=new JSONObject(p.trim(rev,9,49)).getString("revision");need(!later.equals(rev));File bad=new File(fixtures,"bad.mp4");long old=bad.length();
            picker("save",Intent.ACTION_CREATE_DOCUMENT,"bad.mp4");awaitStatus("no destination was opened",20000);
            need(old==bad.length()&&HighPairNative.hash(selected,stop).equals(original)&&staleFile.isFile()&&PairEditorFiles.read(area)!=null);
            close();launch();need(enabled("discard")&&!enabled("save")&&!enabled("preview")&&!enabled("open")&&text("status").contains("stale render")&&text("first").equals("9"));
            click("discard");discardChoice(AlertDialog.BUTTON_NEGATIVE,"Keep");need(staleFile.isFile()&&PairEditorFiles.read(area)!=null&&enabled("discard")&&!enabled("render"));
            click("discard");discardChoice(AlertDialog.BUTTON_POSITIVE,"Discard render");awaitStatus("Private render discarded",30000);
            JSONObject retainedState=new JSONObject(p.state());JSONObject retainedFiles=new JSONObject(p.files(later));
            need(!staleFile.exists()&&PairEditorFiles.read(area)==null&&enabled("render")&&enabled("open")&&!enabled("discard")
               &&retainedState.getString("revision").equals(later)&&retainedState.getLong("first")==9&&retainedState.getLong("end")==49
               &&HighPairNative.hash(new File(retainedFiles.getString("Original")),stop).equals(original)&&HighPairNative.hash(selected,stop).equals(original));
            mark("stale keep=confirmed discard=confirmed");passed();clean();passed();success=true;
        }catch(Throwable e){if(phase<PHASES.length)mark("stage="+PHASES[phase]+" result=failed");}
        finally{PairEditorFiles.STOP_AT_COMMITTED_BOUNDARY_FOR_QA.set(false);try{clean();}catch(Exception ignored){success=false;}
            result.putString("stream","\nCUT_PAIR_UI_V1 overall="+(success?"passed":"failed")+"\n");finish(success?Activity.RESULT_OK:Activity.RESULT_CANCELED,result);}
    }
}
