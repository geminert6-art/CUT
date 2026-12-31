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
import java.security.MessageDigest;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicBoolean;

/** Hardware gate, intentionally distinct from R0 and host/JVM tests. A
 * report is a pass only if real hardware decoding, encoding and fresh
 * re-decoding completed for the actual named configuration. */
public final class HighProfileNativeQualification extends Instrumentation {
    private void report(String message){Bundle b=new Bundle();b.putString("stream","\n"+message+"\n");sendStatus(0,b);}
    private static void need(boolean b,String message)throws IOException{if(!b)throw new IOException(message);}
    @Override public void onCreate(Bundle args){super.onCreate(args);start();}
    private String copyFixture(String fixture, File output)throws Exception{
        MessageDigest digest=MessageDigest.getInstance("SHA-256");
        try(InputStream in=getContext().getAssets().open(fixture);FileOutputStream out=new FileOutputStream(output)){
            byte[] b=new byte[131072];for(int n;(n=in.read(b))!=-1;)if(n>0){out.write(b,0,n);digest.update(b,0,n);}out.getFD().sync();
        }
        StringBuilder s=new StringBuilder();for(byte b:digest.digest())s.append(String.format(java.util.Locale.ROOT,"%02x",b&255));return s.toString();
    }
    @Override public void onStart(){
        Bundle result=new Bundle();File output=null;AtomicBoolean stop=new AtomicBoolean();
        try{
            File root=new File(getTargetContext().getNoBackupFilesDir(),"cut-high-native-qualification-"+UUID.randomUUID()).getCanonicalFile();
            HighStore store=Cutnative.openHighStore(root.getPath());
            String tone=store.makeImportStage();
            try{
                copyFixture("tone.mp4",new File(tone));
                boolean rejected=false;try{HighProfileVideoRenderer.inspectAuthorized(getTargetContext(),new File(tone),stop);}
                catch(IOException expected){rejected=true;}
                need(rejected,"audio-containing source was admitted");
            }finally{store.removeImportStage(tone);}
            String stage=store.makeImportStage();String digest=copyFixture("silent.mp4",new File(stage));
            HighProfileVideoRenderer.ProposedSource profile=HighProfileVideoRenderer.inspectAuthorized(getTargetContext(),new File(stage),stop);
            need(profile.width==1280&&profile.height==720&&profile.rate.num==30&&profile.frames==96,"synthetic fixture profile");
            String decoder,encoder;
            try{
                decoder=HighProfileCodecs.candidates(1280,720,profile.rate,false,0,false).get(0).name;
                encoder=HighProfileCodecs.candidates(1280,720,profile.rate,true,8_000_000,false).get(0).name;
            }catch(IOException blocked){
                result.putString("stream","\nBLOCKED hardware qualification: "+blocked.getMessage()+"\nNo software codec substituted; no hardware claim.\n");
                finish(Activity.RESULT_CANCELED,result);return;
            }
            report("Attempt exact hardware pair: "+decoder+" / "+encoder);
            HighProfileVideoRenderer.proveAuthorizedSource(getTargetContext(),new File(stage),profile,decoder,stop);
            String id=store.importVideo(stage,"Synthetic app-private fixture",1280,720,30,96,digest);
            HighProject p=store.open(id);JSONObject before=new JSONObject(p.state());
            JSONObject trimmed=new JSONObject(p.trim(before.getString("revision"),8,48));
            HighProject reopened=Cutnative.openHighStore(root.getPath()).open(id);
            JSONObject state=new JSONObject(reopened.state());
            need(state.getLong("first")==8&&state.getLong("end")==48&&state.getString("revision").equals(trimmed.getString("revision")),"persistent exact source selection");
            String revision=state.getString("revision");File source=new File(reopened.original(revision));
            stop.set(true);boolean cancelled=false;
            try{HighProfileVideoRenderer.render(getTargetContext(),source,1280,720,profile.rate,96,8,48,8_000_000,64L<<20,decoder,encoder,stop);}
            catch(IOException expected){cancelled=true;}
            need(cancelled,"cancelled job unexpectedly admitted");stop.set(false);
            output=HighProfileVideoRenderer.render(getTargetContext(),source,1280,720,profile.rate,96,8,48,8_000_000,64L<<20,decoder,encoder,stop);
            HighProfileVideoRenderer.ProposedSource finalProfile=HighProfileVideoRenderer.inspectAuthorized(getTargetContext(),output,stop);
            need(finalProfile.frames==40&&finalProfile.width==1280&&finalProfile.height==720&&finalProfile.rate.num==30,"independent output descriptor");
            HighProfileVideoRenderer.proveAuthorizedSource(getTargetContext(),output,finalProfile,decoder,stop);
            need(output.delete(),"private temporary output cleanup");output=null;
            result.putString("stream","\nPASS 720p30 hardware candidate on "+decoder+" / "+encoder+" for synthetic 40-frame trim only. No UHD, high-rate, long-duration or device-matrix claim.\n");
            finish(Activity.RESULT_OK,result);
        }catch(Throwable e){
            if(output!=null)output.delete();
            result.putString("stream","\nFAIL high-profile native qualification: "+e+"\n");finish(Activity.RESULT_CANCELED,result);
        }
    }
}
