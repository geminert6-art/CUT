package org.geminert6.cut;

import android.app.Activity;
import android.app.Instrumentation;
import android.os.Bundle;
import cutnative.Cutnative;
import cutnative.HighStore;
import cutnative.HighProject;
import org.json.JSONObject;
import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.IOException;
import java.io.FileNotFoundException;
import java.security.MessageDigest;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicBoolean;

/** Actual app-private native hardware gate. Only fixed stage/status markers
 * are public evidence. A codec advertisement is never a successful case. */
public final class HighProfileNativeQualification extends Instrumentation {
    private void mark(String value){Bundle b=new Bundle();b.putString("stream","\nCUT_HP_V1 "+value+"\n");sendStatus(0,b);}
    private static void need(boolean b)throws IOException{if(!b)throw new IOException("Native high-profile assertion failed");}
    @Override public void onCreate(Bundle args){super.onCreate(args);start();}
    private String copyFixture(String fixture, File output)throws Exception{
        MessageDigest digest=MessageDigest.getInstance("SHA-256");
        try(InputStream in=getContext().getAssets().open(fixture);FileOutputStream out=new FileOutputStream(output)){
            byte[] b=new byte[131072];for(int n;(n=in.read(b))!=-1;)if(n>0){out.write(b,0,n);digest.update(b,0,n);}out.getFD().sync();
        }
        StringBuilder s=new StringBuilder();for(byte b:digest.digest())s.append(String.format(java.util.Locale.ROOT,"%02x",b&255));return s.toString();
    }
    private HighStore newStore()throws Exception{
        File root=new File(getTargetContext().getNoBackupFilesDir(),"cut-high-native-qualification-"+UUID.randomUUID()).getCanonicalFile();
        return Cutnative.openHighStore(root.getPath());
    }
    private boolean rejectAudio()throws Exception{
        HighStore store=newStore();
        String tone=store.makeImportStage();
        try{
            copyFixture("tone.mp4",new File(tone));
            try{HighProfileVideoRenderer.inspectAuthorized(getTargetContext(),new File(tone),new AtomicBoolean());return false;}
            catch(IOException expected){return expected.getMessage()!=null&&expected.getMessage().contains("audio is never discarded");}
        }finally{store.removeImportStage(tone);}
    }

    private static final class Case {
        final String key,asset;
        final int w,h,fps,frames,first,end,bitrate;
        Case(String key,String asset,int w,int h,int fps,int frames,int first,int end,int bitrate){
            this.key=key;this.asset=asset;this.w=w;this.h=h;this.fps=fps;this.frames=frames;this.first=first;this.end=end;this.bitrate=bitrate;
        }
    }
    private void stage(Case c,String stage,String result){mark("case="+c.key+" stage="+stage+" result="+result);}
    private void verdict(Case c,String result){mark("case="+c.key+" result="+result);}

    /** No fallback, no skipped stage counted as success. Only lack of an
     * advertised exact named hardware pair is classified as unsupported. */
    private String qualify(Case c){
        String step="fixture", stagePath=null;
        HighStore store=null;File output=null;
        AtomicBoolean stop=new AtomicBoolean();
        boolean stageOutstanding=false;
        String result="failed";
        try{
            // A default R0 APK need not contain the separate UHD fixture. Its
            // absence is not-run (never passed), and the high CI mode must include it.
            try(InputStream in=getContext().getAssets().open(c.asset)){need(in.read()!=-1);}
            catch(FileNotFoundException missing){stage(c,step,"not-run");result="not-run";return result;}
            stageOutstanding=true;
            store=newStore();
            stagePath=store.makeImportStage();
            String digest=copyFixture(c.asset,new File(stagePath));
            HighProfileVideoRenderer.ProposedSource profile=HighProfileVideoRenderer.inspectAuthorized(getTargetContext(),new File(stagePath),stop);
            need(profile.width==c.w&&profile.height==c.h&&profile.rate.num==c.fps&&profile.frames==c.frames);
            stage(c,step,"passed");stageOutstanding=false;

            step="named-hardware";stageOutstanding=true;
            final String decoder,encoder;
            try{
                decoder=HighProfileCodecs.candidates(c.w,c.h,profile.rate,false,0,false).get(0).name;
                encoder=HighProfileCodecs.candidates(c.w,c.h,profile.rate,true,c.bitrate,false).get(0).name;
            }catch(IOException unsupported){stage(c,step,"unsupported");stageOutstanding=false;result="unsupported";return result;}
            stage(c,step,"passed");stageOutstanding=false;

            step="source-decode";stageOutstanding=true;
            HighProfileVideoRenderer.proveAuthorizedSource(getTargetContext(),new File(stagePath),profile,decoder,stop);
            stage(c,step,"passed");stageOutstanding=false;

            step="v2-reopen";stageOutstanding=true;
            String id=store.importVideo(stagePath,"Original synthetic fixture",c.w,c.h,c.fps,c.frames,digest);
            HighProject project=store.open(id);
            JSONObject initial=new JSONObject(project.state());
            JSONObject trimmed=new JSONObject(project.trim(initial.getString("revision"),c.first,c.end));
            // Build a distinct bridge handle and reopen the actual persisted journal.
            File root=new File(stagePath).getParentFile().getParentFile();
            HighProject reopened=Cutnative.openHighStore(root.getCanonicalPath()).open(id);
            JSONObject st=new JSONObject(reopened.state());
            need(st.getLong("first")==c.first&&st.getLong("end")==c.end&&st.getString("revision").equals(trimmed.getString("revision")));
            need(!st.getString("revision").equals(initial.getString("revision")));
            String revision=st.getString("revision");File source=new File(reopened.original(revision));
            stage(c,step,"passed");stageOutstanding=false;

            step="cancel-refusal";stageOutstanding=true;
            stop.set(true);boolean cancelled=false;
            try{
                File unexpected=HighProfileVideoRenderer.render(getTargetContext(),source,c.w,c.h,profile.rate,c.frames,c.first,c.end,c.bitrate,96L<<20,decoder,encoder,stop);
                unexpected.delete();
            }catch(IOException expected){cancelled=expected.getMessage()!=null&&expected.getMessage().contains("cancelled");}
            need(cancelled);stop.set(false);
            stage(c,step,"passed");stageOutstanding=false;

            step="native-render";stageOutstanding=true;
            output=HighProfileVideoRenderer.render(getTargetContext(),source,c.w,c.h,profile.rate,c.frames,c.first,c.end,c.bitrate,96L<<20,decoder,encoder,stop);
            need(output.isFile()&&output.length()>0);
            stage(c,step,"passed");stageOutstanding=false;

            step="fresh-output-decode";stageOutstanding=true;
            HighProfileVideoRenderer.ProposedSource finalProfile=HighProfileVideoRenderer.inspectAuthorized(getTargetContext(),output,stop);
            need(finalProfile.frames==c.end-c.first&&finalProfile.width==c.w&&finalProfile.height==c.h&&finalProfile.rate.num==c.fps);
            HighProfileVideoRenderer.proveAuthorizedSource(getTargetContext(),output,finalProfile,decoder,stop);
            stage(c,step,"passed");stageOutstanding=false;

            step="private-output-cleanup";stageOutstanding=true;
            need(output.delete());output=null;
            stage(c,step,"passed");stageOutstanding=false;result="passed";return result;
        }catch(Throwable failure){
            if(stageOutstanding||step.equals("fixture"))stage(c,step,"failed");
            result="failed";return result;
        }finally{
            if(output!=null)output.delete();
            if(store!=null&&stagePath!=null)try{store.removeImportStage(stagePath);}catch(Exception ignored){}
            verdict(c,result);
        }
    }
    @Override public void onStart(){
        Bundle result=new Bundle();
        Case baseline=new Case("720p30","silent.mp4",1280,720,30,96,8,48,8_000_000);
        Case uhd=new Case("2160p240","high-uhd240.mp4",3840,2160,240,24,4,20,80_000_000);
        boolean audio=false;
        try{audio=rejectAudio();}catch(Throwable ignored){}
        mark("audio-rejection="+(audio?"passed":"failed"));
        String low, high;
        if(audio){
            low=qualify(baseline);
            high=qualify(uhd);
        }else{
            verdict(baseline,"not-run");verdict(uhd,"not-run");
            low=high="not-run";
        }
        boolean passed=audio&&low.equals("passed")&&high.equals("passed");
        result.putString("stream","\nCUT_HP_V1 overall="+(passed?"passed":"failed")+"\n");
        finish(passed?Activity.RESULT_OK:Activity.RESULT_CANCELED,result);
    }
}
