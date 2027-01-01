package org.geminert6.cut;

import android.app.*;
import android.content.*;
import android.graphics.Rect;
import android.net.Uri;
import android.os.*;
import android.system.Os;
import android.view.View;
import android.widget.*;
import cutnative.HighPairProject;
import org.json.JSONObject;
import java.io.*;
import java.nio.file.Files;
import java.util.concurrent.atomic.AtomicBoolean;

/** Real QA app Activity/ContentResolver/widgets and actual software media output.
 * Android Files picker RESULT is synthetic; no external user or phone. */
public final class Cube3DEditorQualification extends Instrumentation {
    private static final String[] PHASES={"opt-in","paired-source","picker-validation","typed-grade-reopen","cancel-render","half-readback","stale-grade-refusal","full-render-reopen","verified-save-readback","source-preserved","cleanup"};
    private Activity a;private File root,fixtures,area;private boolean owns;private int phase=0;private String[] rootBefore;
    private final AtomicBoolean stop=new AtomicBoolean();
    private void mark(String v){Bundle b=new Bundle();b.putString("stream","\nCUT_CUBE3D_UI_V1 "+v+"\n");sendStatus(0,b);}
    private void pass(){mark("stage="+PHASES[phase++]+" result=passed");}
    private static void need(boolean b)throws IOException{if(!b)throw new IOException("3D look editor native contract");}
    interface Check{boolean ok()throws Exception;}
    private void await(Check c,long ms)throws Exception{long end=SystemClock.elapsedRealtime()+ms;
        while(SystemClock.elapsedRealtime()<end){waitForIdleSync();if(c.ok())return;SystemClock.sleep(40);}throw new IOException("Expected editable 3D look widget state not reached");}
    private View view(String tag){return a.getWindow().getDecorView().findViewWithTag(tag);}
    private boolean enabled(String tag){boolean[] b={false};runOnMainSync(()->{View v=view(tag);b[0]=v!=null&&v.isEnabled();});return b[0];}
    private String text(String tag){String[] t={""};runOnMainSync(()->{View v=view(tag);if(v instanceof TextView)t[0]=((TextView)v).getText().toString();});return t[0];}
    private void click(String tag)throws Exception{boolean[] done={false};runOnMainSync(()->{
        View v=view(tag);if(!(v instanceof Button)||!v.isShown()||!v.isEnabled())return;
        v.requestRectangleOnScreen(new Rect(0,0,v.getWidth(),v.getHeight()),true);Rect r=new Rect();
        if(v.getGlobalVisibleRect(r)&&r.width()>0&&r.height()>0)done[0]=v.performClick();
    });need(done[0]);waitForIdleSync();}
    private void status(String marker,long ms)throws Exception{await(()->text("status").contains(marker),ms);}
    private void launch()throws Exception{
        a=startActivitySync(new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER).setClassName(getTargetContext().getPackageName(),"org.geminert6.cut.LookEditorLabLauncher").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
        waitForIdleSync();need(a instanceof LookEditorActivity&&enabled("enter")&&!enabled("render")&&!enabled("curve"));
        click("enter");await(()->!enabled("enter")&&(enabled("source")||enabled("curve")||enabled("discard")),60000);
    }
    private void close()throws Exception{Activity old=a;if(old==null)return;runOnMainSync(old::finish);
        await(()->{boolean[] gone={false};runOnMainSync(()->gone[0]=old.isDestroyed());return gone[0];},10000);a=null;}
    private void picker(String tag,String action,String type,String member)throws Exception{
        IntentFilter filter=new IntentFilter(action);filter.addCategory(Intent.CATEGORY_OPENABLE);filter.addDataType(type);
        Intent reply=member==null?null:new Intent().setData(Uri.parse("content://"+LookEditorFixtureProvider.AUTH+"/"+member)).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION|Intent.FLAG_GRANT_WRITE_URI_PERMISSION);
        ActivityMonitor monitor=addMonitor(filter,new ActivityResult(member==null?Activity.RESULT_CANCELED:Activity.RESULT_OK,reply),true);
        try{click(tag);await(()->monitor.getHits()==1,10000);}finally{removeMonitor(monitor);}
    }
    private void confirmDiscard(int which,String label)throws Exception{
        boolean[] b={false};runOnMainSync(()->{
            AlertDialog d=((LookEditorActivity)a).discardDialogForQa();if(d==null||!d.isShowing())return;
            Button x=d.getButton(which);if(x!=null&&x.isEnabled()&&x.isShown()&&label.equals(x.getText().toString()))b[0]=x.performClick();
        });need(b[0]);waitForIdleSync();
    }
    private void asset(String n)throws Exception{
        File file=new File(fixtures,n);need(file.createNewFile());
        try(InputStream in=getContext().getAssets().open(n);FileOutputStream out=new FileOutputStream(file)){
            byte[] b=new byte[8192];for(int x;(x=in.read(b))!=-1;)if(x>0)out.write(b,0,x);out.getFD().sync();}
        Os.chmod(file.getPath(),0600);
    }
    private byte[] oracle(String n)throws Exception{byte[] b=Files.readAllBytes(new File(fixtures,n).toPath());need(b.length==CurveSwatches.BYTES);return b;}
    private void actual(File file,String expected,String another,String third,String label)throws Exception{
        HighProfileClock.Rate rate=new HighProfileClock.Rate(30,1);String vd=HighProfileCodecs.softwareOnlyCandidates(1280,720,rate,false,0).get(0).name;
        byte[] got=HighProfileVideoRenderer.readCurveFixtureSwatches(getTargetContext(),file,vd,stop);CurveSwatches.verify(oracle(expected),got);
        need(CurveSwatches.rejects(oracle(another),got)&&CurveSwatches.rejects(oracle(third),got));
        byte[] wrongFrame=oracle(expected);System.arraycopy(wrongFrame,96,wrongFrame,0,96);need(CurveSwatches.rejects(wrongFrame,got));
        AacEditProof edit=AacEditProof.read(file);need(edit.present==64000);
        File pcm=File.createTempFile("look-decoded-",".pcm",fixtures);
        try(HighProfileVideoRenderer.OwnedFd fd=HighProfileVideoRenderer.OwnedFd.open(root,file,false)){
            String ad=HighPairNative.reopenedSoftwareDecoderForQa(fd);NativeMedia.Counts n=NativeMedia.audio(file,1,pcm,stop,new AacPresentationClock(edit),ad);
            need(n.channels==2&&n.samples==64000&&pcm.length()==256000);NativeMedia.sameAudio(new File(fixtures,"cube-audio.pcm"),pcm,stop);
            HighPairNative.stillNamesFile(fd,file);
        }finally{Files.delete(pcm.toPath());}
        mark("readback strength="+label+" frames=40 colorComponents="+got.length+" stereoPairs=64000 channels=2");
    }
    private static void remove(File owned,File f)throws Exception{
        need(f.equals(f.getCanonicalFile())&&f.toPath().startsWith(owned.toPath()));
        if(f.isDirectory()){File[] kids=f.listFiles();need(kids!=null);for(File x:kids)remove(owned,x);}Files.delete(f.toPath());
    }
    private void cleanup()throws Exception{
        close();LookEditorActivity.awaitIdleForQa();if(owns){
            // Only the exact fixture/result trees owned by this isolated invocation.
            if(area.exists()){
                LookEditorStore s=new LookEditorStore(getTargetContext());JSONObject pending=s.receipt();if(pending!=null)s.discard(pending,new AtomicBoolean(false));
                remove(area,area);
            }
            if(fixtures.exists())remove(fixtures,fixtures);
            need(getTargetContext().getSharedPreferences(LookEditorStore.PREFS,0).edit().remove("current").commit());owns=false;
            String[] after=root.list();need(rootBefore!=null&&after!=null);java.util.Arrays.sort(after);need(java.util.Arrays.equals(rootBefore,after));
        }
    }
    @Override public void onCreate(Bundle b){super.onCreate(b);start();}
    @Override public void onStart(){
        Bundle result=new Bundle();boolean ok=false;
        try{
            need(HighProfileQaBuild.PAIRED_CUBE3D_EDITOR_QA&&HighProfileQaBuild.PAIRED_CUBE3D_QA&&HighProfileQaBuild.PAIRED_LOOK_EDITOR_QA
                &&HighProfileQaBuild.PAIRED_LOOK_QA&&HighProfileQaBuild.PAIRED_AV_QA&&!HighProfileQaBuild.PAIRED_EDITOR_QA&&!HighProfileQaBuild.SOFTWARE_EDITOR_QA);
            HighProfileCodecs.requireSoftwareGuest(1280,720,new HighProfileClock.Rate(30,1));mark("lane=SOFTWARE_ONLY");mark("picker=synthetic-result");
            root=getTargetContext().getNoBackupFilesDir().getCanonicalFile();area=new File(root,LookEditorStore.AREA);fixtures=new File(root,LookEditorFixtureProvider.ROOT);
            rootBefore=root.list();need(rootBefore!=null);java.util.Arrays.sort(rootBefore);
            need(!area.exists()&&!fixtures.exists()&&!getTargetContext().getSharedPreferences(LookEditorStore.PREFS,0).contains("current")&&fixtures.mkdir());owns=true;
            Os.chmod(fixtures.getPath(),0700);
            for(String n:new String[]{"cube-source.mp4","crossmix.cube","unsupported-1d.cube","unsupported-domain.cube","cube-zero.bin","cube-half.bin","cube-full.bin","cube-audio.pcm"})asset(n);
            File original=new File(fixtures,"cube-source.mp4"),dest=new File(fixtures,"look-result.mp4"),bypassDestination=new File(fixtures,"bypass-result.mp4");
            for(File file:new File[]{dest,bypassDestination}){need(file.createNewFile());Os.chmod(file.getPath(),0600);}
            String sourceHash=HighPairNative.hash(original,stop),cubeHash=Cube3DRender.sha(Files.readAllBytes(new File(fixtures,"crossmix.cube").toPath()));
            launch();need(enabled("source")&&!enabled("render")&&text("limits").contains("3D RGB .cube"));pass();
            picker("source",Intent.ACTION_OPEN_DOCUMENT,"video/mp4","cube-source.mp4");status("Exact linked source imported",240000);
            LookEditorStore s=new LookEditorStore(getTargetContext());HighPairProject p=s.current();JSONObject source=LookEditorStore.state(p);
            String base=source.getString("revision");need(sourceHash.equals(source.getString("originalSha"))&&enabled("curve")&&text("selection").contains("40 frames")&&!enabled("render"));pass();
            picker("curve",Intent.ACTION_OPEN_DOCUMENT,"*/*",null);status("Picker cancelled",10000);need(!enabled("apply"));
            picker("curve",Intent.ACTION_OPEN_DOCUMENT,"*/*","crossmix.cube");status("Validated local 3D curve",30000);
            need(enabled("apply")&&!enabled("render")&&text("amount").contains("50%"));
            click("full");need(text("amount").contains("100%")&&!enabled("render"));
            click("zero");need(text("amount").contains("0%")&&!enabled("render"));
            click("half");click("apply");status("Saved grade: 50%",30000);LookEditorStore.Edit half=s.edit(p);
            need(half.strength==50&&half.base.equals(base)&&half.curveSha.equals(cubeHash));
            for(String bad:new String[]{"unsupported-1d.cube","unsupported-domain.cube"}){
                // Distinguish each picker RESULT/failure from the previous
                // warning, rather than matching a stale generic status label.
                picker("curve",Intent.ACTION_OPEN_DOCUMENT,"*/*",null);status("Picker cancelled",10000);
                picker("curve",Intent.ACTION_OPEN_DOCUMENT,"*/*",bad);
                await(()->enabled("render")&&text("status").startsWith("Stopped:"),30000);
                need(s.edit(p).token.equals(half.token)&&text("amount").equals("50% · saved"));
            }pass();
            close();launch();need(text("amount").equals("50% · saved")&&text("recipe").contains(half.curveSha.substring(0,12))&&enabled("render"));pass();
            click("render");click("cancel");await(()->enabled("render")&&text("status").startsWith("Stopped:"),120000);need(s.receipt()==null&&s.edit(p).token.equals(half.token));pass();
            click("render");status("Verified grade, picture and stereo",360000);JSONObject first=s.receipt();File generated=s.verify(p,first,stop);
            need(first.getString("token").equals(half.token));
            actual(generated,"cube-half.bin","cube-zero.bin","cube-full.bin","50");pass();

            // Simulate a separately committed newer recipe during the stale
            // receipt's lifetime, after proving normal UI edits are locked.
            need(!enabled("half")&&!enabled("curve")&&enabled("save"));
            LookEditorStore.Edit changed=s.apply(p,half.raw,100,half.token,stop);
            need(!changed.token.equals(half.token)&&changed.base.equals(base));
            picker("save",Intent.ACTION_CREATE_DOCUMENT,"video/mp4","bypass-result.mp4");status("no destination was opened",30000);
            need(bypassDestination.length()==0&&generated.isFile()&&s.receipt()!=null);
            close();launch();need(text("status").contains("stale render")&&enabled("discard")&&!enabled("save")&&text("amount").startsWith("100%"));
            click("discard");confirmDiscard(AlertDialog.BUTTON_NEGATIVE,"Keep");need(generated.isFile()&&s.receipt()!=null);
            click("discard");confirmDiscard(AlertDialog.BUTTON_POSITIVE,"Discard render");status("Rendered copy discarded",30000);
            need(!generated.exists()&&s.receipt()==null&&s.edit(p).token.equals(changed.token));pass();

            // 0% is selectable and persisted; 50%/100% are the two actual
            // independently read-back rendered outputs in this UI lane.
            click("zero");click("apply");status("Saved grade: 0%",30000);LookEditorStore.Edit zero=s.edit(p);
            close();launch();need(text("amount").equals("0% · saved")&&s.edit(p).token.equals(zero.token));
            click("full");need(!enabled("render")&&enabled("apply"));click("apply");status("Saved grade: 100%",30000);
            LookEditorStore.Edit full=s.edit(p);need(full.strength==100&&!full.token.equals(changed.token)&&!full.token.equals(zero.token)&&full.curveSha.equals(half.curveSha));
            close();launch();need(text("amount").equals("100% · saved")&&enabled("render"));
            click("render");status("Verified grade, picture and stereo",360000);JSONObject last=s.receipt();File finalStage=s.verify(p,last,stop);
            need(last.getString("token").equals(full.token)&&!LookEditorStore.pair(last).getString("sha").equals(LookEditorStore.pair(first).getString("sha")));close();launch();
            need(enabled("save")&&text("status").contains("Recovered verified grade")&&s.verify(p,s.receipt(),stop).equals(finalStage));pass();
            picker("save",Intent.ACTION_CREATE_DOCUMENT,"video/mp4","cube-source.mp4");status("Nothing was overwritten",30000);
            need(sourceHash.equals(HighPairNative.hash(original,stop))&&s.receipt()!=null);
            picker("save",Intent.ACTION_CREATE_DOCUMENT,"video/mp4","look-result.mp4");status("Saved and verified new graded MP4",40000);
            need(s.receipt()==null&&!finalStage.exists()&&HighPairNative.hash(dest,stop).equals(LookEditorStore.pair(last).getString("sha")));
            actual(dest,"cube-full.bin","cube-zero.bin","cube-half.bin","100");pass();
            JSONObject originalPaths=new JSONObject(p.files(base));
            need(sourceHash.equals(HighPairNative.hash(original,stop))&&sourceHash.equals(HighPairNative.hash(new File(originalPaths.getString("Original")),stop))
               &&s.edit(p).token.equals(full.token)&&LookEditorStore.state(p).getString("revision").equals(base)
               &&Cube3DRender.sha(Files.readAllBytes(new File(fixtures,"crossmix.cube").toPath())).equals(cubeHash)
               &&Cube3DRender.sha(s.edit(p).raw).equals(cubeHash));
            pass();cleanup();pass();ok=true;
        }catch(Throwable e){if(phase<PHASES.length)mark("stage="+PHASES[phase]+" result=failed");}
        finally{try{cleanup();}catch(Exception e){ok=false;}result.putString("stream","\nCUT_CUBE3D_UI_V1 overall="+(ok?"passed":"failed")+"\n");finish(ok?Activity.RESULT_OK:Activity.RESULT_CANCELED,result);}
    }
}
