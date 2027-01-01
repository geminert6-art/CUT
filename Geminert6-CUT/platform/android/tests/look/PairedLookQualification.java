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
import java.util.Arrays;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicBoolean;

/** Only included in the opt-in synthetic software-look instrumentation APK.
 * No Activity, external URI, permission, real phone or ordinary app route. */
public final class PairedLookQualification extends Instrumentation {
    private static final String[] PHASES={"scope","independent-fixtures","pair-and-trim","reject-and-cancel",
        "actual-render","fresh-color-readback","fresh-stereo-readback","original-preserved","cleanup"};
    private int phase=0;
    private final AtomicBoolean stop=new AtomicBoolean();
    private void mark(String message){Bundle b=new Bundle();b.putString("stream","\nCUT_LOOK_V1 "+message+"\n");sendStatus(0,b);}
    private void passed(){mark("stage="+PHASES[phase++]+" result=passed");}
    private static void need(boolean v)throws IOException{if(!v)throw new IOException("Curve qualification gate did not pass");}
    private byte[] read(String asset,int max,int exact)throws Exception{
        try(InputStream in=getContext().getAssets().open(asset);ByteArrayOutputStream out=new ByteArrayOutputStream()){
            byte[] b=new byte[8192];int n;while((n=in.read(b))!=-1){need(n>0&&n<=max-out.size());out.write(b,0,n);}
            need(out.size()>0&&(exact<0||out.size()==exact));return out.toByteArray();
        }
    }
    private void writeFixture(String asset,File dest,int max,int exact)throws Exception{
        need(dest.length()==0);
        long size=0;try(InputStream in=getContext().getAssets().open(asset);FileOutputStream out=new FileOutputStream(dest)){
            byte[] b=new byte[131072];int n;while((n=in.read(b))!=-1){need(n>0&&n<=max-size);out.write(b,0,n);size+=n;}
            need(size>0&&(exact<0||size==exact));out.getFD().sync();
        }Os.chmod(dest.getPath(),0600);
    }
    private static void remove(File allowed,File f)throws Exception{
        need(f.equals(f.getCanonicalFile())&&f.toPath().startsWith(allowed.toPath()));
        if(f.isDirectory()){File[] children=f.listFiles();need(children!=null);for(File child:children)remove(allowed,child);}
        Files.delete(f.toPath());
    }
    @Override public void onCreate(Bundle args){super.onCreate(args);start();}
    @Override public void onStart(){
        boolean ok=false;File area=null;HighPairNative.Output output=null;Bundle result=new Bundle();
        try{
            need(HighProfileQaBuild.PAIRED_LOOK_QA && HighProfileQaBuild.PAIRED_AV_QA
                && !HighProfileQaBuild.PAIRED_EDITOR_QA && !HighProfileQaBuild.SOFTWARE_EDITOR_QA);
            HighProfileClock.Rate r=new HighProfileClock.Rate(30,1);HighProfileCodecs.requireSoftwareGuest(1280,720,r);
            mark("lane=SOFTWARE_ONLY");passed();
            File root=getTargetContext().getNoBackupFilesDir().getCanonicalFile();
            area=new File(root,"cut-look-"+UUID.randomUUID());need(area.mkdir());Os.chmod(area.getPath(),0700);
            byte[] curve=read("amber-print.cube",SoftwareCurve1D.LENGTH_LIMIT,-1);
            PairedCurveRender recipe=PairedCurveRender.parse(curve);
            PairedCurveRender neutral=PairedCurveRender.parse("LUT_1D_SIZE 2\n0 0 0\n1 1 1\n".getBytes(java.nio.charset.StandardCharsets.US_ASCII));
            Arrays.fill(curve,(byte)0); // recipe retained and bound its own validated input
            byte[] expected=read("look-expected.bin",CurveSwatches.BYTES,CurveSwatches.BYTES),
                    ungraded=read("look-plain.bin",CurveSwatches.BYTES,CurveSwatches.BYTES);
            need(CurveSwatches.rejects(expected,ungraded));
            File ref=new File(area,"audio-reference.pcm");writeFixture("look-audio.pcm",ref,256000,256000);passed();

            File storeDir=new File(area,"store");HighPairStore store=Cutnative.openHighPairStore(storeDir.getPath());
            HighPairStage stage=store.makeStage();File src=new File(stage.originalPath());writeFixture("look-source.mp4",src,16<<20,-1);
            String sourceHash=HighPairNative.hash(src,stop);
            HighPairProject p=HighPairNative.importStage(getTargetContext(),stage,sourceHash,stop);
            JSONObject imported=new JSONObject(p.state());need(imported.getLong("frames")==96&&sourceHash.equals(imported.getString("originalSha")));
            String originalRev=imported.getString("revision");
            String rev=new JSONObject(p.trim(originalRev,8,48)).getString("revision");
            p=Cutnative.openHighPairStore(storeDir.getPath()).open(imported.getString("id"));
            JSONObject st=new JSONObject(p.state());need(rev.equals(st.getString("revision"))&&st.getLong("firstSample")==12800&&st.getLong("endSample")==76800);
            passed();
            String recipeID=recipe.recipeRevision(rev);
            need(!recipeID.equals(neutral.recipeRevision(rev))&&!recipeID.equals(recipe.recipeRevision(originalRev)));
            boolean refused=false;try{p.files(originalRev);}catch(Exception e){refused=true;}need(refused);
            // Exercise a pre-cancel and a real interrupted transform. Neither may
            // create a completed result, mutate a project revision or strand work.
            File[] before=root.listFiles();need(before!=null);
            stop.set(true);boolean cancelled=false;try{recipe.render(getTargetContext(),p,rev,stop);}
            catch(IOException e){cancelled=e.getMessage()!=null&&e.getMessage().toLowerCase(java.util.Locale.ROOT).contains("cancel");}
            finally{stop.set(false);}need(cancelled);
            final IOException deliberate=new IOException("synthetic curve interrupt");
            boolean interrupted=false;try{HighPairNative.renderLookFixtureForQa(getTargetContext(),p,rev,stop,b->{throw deliberate;});}
            catch(IOException e){interrupted=e==deliberate;}need(interrupted);
            File[] after=root.listFiles();need(after!=null);Arrays.sort(before);Arrays.sort(after);
            need(Arrays.equals(before,after)&&rev.equals(new JSONObject(p.state()).getString("revision")));passed();

            PairedCurveRender.Result rendered=recipe.render(getTargetContext(),p,rev,stop);
            output=rendered.media;need(recipeID.equals(rendered.recipeRevision)&&recipe.curveSha.equals(rendered.curveSha));
            need(output.frames==40&&output.samples==64000&&output.revision.equals(rev)&&output.sha.equals(HighPairNative.hash(output.file,stop)));passed();
            String decoder=HighProfileCodecs.softwareOnlyCandidates(1280,720,r,false,0).get(0).name;
            byte[] observed=HighProfileVideoRenderer.readCurveFixtureSwatches(getTargetContext(),output.file,decoder,stop);
            CurveSwatches.verify(expected,observed);need(CurveSwatches.rejects(ungraded,observed));
            byte[] unmatched=expected.clone();System.arraycopy(expected,96,unmatched,0,96);
            need(CurveSwatches.rejects(unmatched,observed));mark("readback frames="+output.frames+" colorComponents="+observed.length);passed();
            File pcm=new File(area,"fresh-decode.pcm");AacEditProof edit=AacEditProof.read(output.file);need(edit.present==64000);
            try(HighProfileVideoRenderer.OwnedFd fd=HighProfileVideoRenderer.OwnedFd.open(root,output.file,false)){
                String ad=HighPairNative.reopenedSoftwareDecoderForQa(fd);
                NativeMedia.Counts count=NativeMedia.audio(output.file,1,pcm,stop,new AacPresentationClock(edit),ad);
                need(count.channels==2&&count.samples==64000&&pcm.length()==256000);
                HighPairNative.stillNamesFile(fd,output.file);
            }
            NativeMedia.sameAudio(ref,pcm,stop);mark("readback stereoPairs="+pcm.length()/4+" channels=2");passed();
            JSONObject paths=new JSONObject(p.files(rev));
            need(sourceHash.equals(HighPairNative.hash(new File(paths.getString("Original")),stop))&&
                rev.equals(new JSONObject(p.state()).getString("revision"))&&output.sha.equals(HighPairNative.hash(output.file,stop)));passed();
            Files.delete(output.file.toPath());Files.delete(output.file.getParentFile().toPath());output=null;
            remove(area,area);area=null;passed();ok=true;
        }catch(Throwable e){if(phase<PHASES.length)mark("stage="+PHASES[phase]+" result=failed");}
        finally{
            try{if(output!=null){Files.deleteIfExists(output.file.toPath());Files.deleteIfExists(output.file.getParentFile().toPath());}
                if(area!=null&&area.exists())remove(area,area);}
            catch(Exception e){ok=false;}
        }
        result.putString("stream","\nCUT_LOOK_V1 overall="+(ok?"passed":"failed")+"\n");
        finish(ok?Activity.RESULT_OK:Activity.RESULT_CANCELED,result);
    }
}
