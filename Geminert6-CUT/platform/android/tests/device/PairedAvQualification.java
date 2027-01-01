package org.geminert6.cut;

import android.app.Activity;
import android.app.Instrumentation;
import android.os.Bundle;
import android.system.Os;
import cutnative.Cutnative;
import cutnative.HighPairProject;
import cutnative.HighPairStage;
import cutnative.HighPairStore;
import org.json.JSONObject;
import java.io.*;
import java.nio.file.Files;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicBoolean;

/** Disposable separate QA only. Public evidence is bounded stage markers,
 * not media, filenames, user data or a shipping capability. */
public final class PairedAvQualification extends Instrumentation {
    private final AtomicBoolean stop=new AtomicBoolean();
    private final String[] phases={"qa-build","fixture","pair-admit","exact-reopen","cancel-stale","actual-render","independent-audio","unsupported-input","preservation","cleanup"};
    private int index=0;
    private void mark(String s){Bundle b=new Bundle();b.putString("stream","\nCUT_PAIR_V1 "+s+"\n");sendStatus(0,b);}
    private void pass(){mark("stage="+phases[index++]+" result=passed");}
    private static void need(boolean ok)throws IOException{if(!ok)throw new IOException("Paired qualification assertion failed");}
    private void copy(String asset,File dest)throws Exception{
        try(InputStream in=getContext().getAssets().open(asset);FileOutputStream out=new FileOutputStream(dest)){
            byte[] b=new byte[131072];long n=0;
            for(int got;(got=in.read(b))!=-1;){if(got<=0)continue;if((n+=got)>(96L<<20))throw new IOException("Fixture cap");out.write(b,0,got);}out.getFD().sync();
        }Os.chmod(dest.getPath(),0600);
    }
    private static void removeFixtureTree(File allowedRoot,File f)throws Exception{
        need(f.equals(f.getCanonicalFile())&&f.toPath().startsWith(allowedRoot.toPath()));
        if(f.isDirectory()){File[] rows=f.listFiles();need(rows!=null);for(File child:rows)removeFixtureTree(allowedRoot,child);}
        Files.delete(f.toPath());
    }
    @Override public void onCreate(Bundle a){super.onCreate(a);start();}
    @Override public void onStart(){
        Bundle result=new Bundle();boolean success=false;File fixtureRoot=null;HighPairNative.Output output=null;
        try{
            need(HighProfileQaBuild.PAIRED_AV_QA&&!HighProfileQaBuild.SOFTWARE_EDITOR_QA);
            HighProfileCodecs.requireSoftwareGuest(1280,720,new HighProfileClock.Rate(30,1));
            mark("lane=SOFTWARE_ONLY");pass();
            File root=getTargetContext().getNoBackupFilesDir().getCanonicalFile();fixtureRoot=new File(root,"cut-pair-test-"+UUID.randomUUID());need(fixtureRoot.mkdir());
            File area=new File(fixtureRoot,"pair-store"),ref=new File(fixtureRoot,"independent.pcm");
            HighPairStore store=Cutnative.openHighPairStore(area.getPath());HighPairStage stage=store.makeStage();
            File src=new File(stage.originalPath());copy("paired-av.mp4",src);copy("paired-reference-trim.pcm",ref);need(ref.length()==256000);
            String hash=HighPairNative.hash(src,stop);
            boolean rejectedBySilent=false;try{HighProfileVideoRenderer.inspectAuthorized(getTargetContext(),src,stop);}catch(IOException e){rejectedBySilent=e.getMessage()!=null&&e.getMessage().contains("audio is never discarded");}
            need(rejectedBySilent);pass();
            HighPairProject p=HighPairNative.importStage(getTargetContext(),stage,hash,stop);
            JSONObject first=new JSONObject(p.state());need(first.getLong("frames")==96&&first.getString("originalSha").equals(hash));pass();
            JSONObject selected=new JSONObject(p.trim(first.getString("revision"),8,48));
            String rev=selected.getString("revision");
            p=Cutnative.openHighPairStore(area.getPath()).open(first.getString("id"));JSONObject current=new JSONObject(p.state());
            need(current.getString("revision").equals(rev)&&current.getLong("firstSample")==12800&&current.getLong("endSample")==76800&&current.getLong("outputFrames")==40&&current.getLong("outputSamples")==64000);
            pass();
            boolean stale=false,cancel=false;try{p.files(first.getString("revision"));}catch(Exception e){stale=true;}
            stop.set(true);try{HighPairNative.render(getTargetContext(),p,rev,stop);}catch(IOException e){cancel=e.getMessage()!=null&&e.getMessage().toLowerCase(java.util.Locale.ROOT).contains("cancel");}stop.set(false);
            need(stale&&cancel);pass();
            output=HighPairNative.render(getTargetContext(),p,rev,stop);
            need(output.samples==64000&&output.frames==40&&output.revision.equals(rev)&&output.sha.equals(HighPairNative.hash(output.file,stop)));pass();
            // Reference was independently decoded and trimmed by the build fixture tool.
            File decoded=new File(fixtureRoot,"reopened-decode.pcm");
            AacEditProof edit=AacEditProof.read(output.file);need(edit.present==64000);
            try(HighProfileVideoRenderer.OwnedFd reopened=HighProfileVideoRenderer.OwnedFd.open(root,output.file,false)){
                String decoder=HighPairNative.reopenedSoftwareDecoderForQa(reopened);
                NativeMedia.Counts n=NativeMedia.audio(output.file,1,decoded,stop,new AacPresentationClock(edit),decoder);
                HighPairNative.stillNamesFile(reopened,output.file);
                need(n.samples==64000&&n.channels==2&&decoded.length()==ref.length()&&output.sha.equals(HighPairNative.hash(output.file,stop)));
            }
            NativeMedia.sameAudio(ref,decoded,stop);pass();
            HighPairStage wrong=store.makeStage();File silent=new File(wrong.originalPath());copy("silent.mp4",silent);
            boolean refused=false;try{HighPairNative.importStage(getTargetContext(),wrong,HighPairNative.hash(silent,stop),stop);}catch(IOException e){refused=true;}
            need(refused&&!silent.exists());pass();
            JSONObject safe=new JSONObject(p.files(rev));need(HighPairNative.hash(new File(safe.getString("Original")),stop).equals(hash)&&new JSONObject(p.state()).getString("revision").equals(rev));
            pass();
            Files.delete(output.file.toPath());Files.delete(output.file.getParentFile().toPath());output=null;
            removeFixtureTree(fixtureRoot,fixtureRoot);fixtureRoot=null;pass();success=true;
        }catch(Throwable e){if(index<phases.length)mark("stage="+phases[index]+" result=failed");}
        finally{
            try{if(output!=null){Files.deleteIfExists(output.file.toPath());Files.deleteIfExists(output.file.getParentFile().toPath());}
                if(fixtureRoot!=null&&fixtureRoot.exists())removeFixtureTree(fixtureRoot,fixtureRoot);}
            catch(Exception cleanup){success=false;}
        }
        result.putString("stream","\nCUT_PAIR_V1 overall="+(success?"passed":"failed")+"\n");finish(success?Activity.RESULT_OK:Activity.RESULT_CANCELED,result);
    }
}
