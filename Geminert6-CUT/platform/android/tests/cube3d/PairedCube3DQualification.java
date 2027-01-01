package org.geminert6.cut;

import android.app.Activity;
import android.app.Instrumentation;
import android.os.Bundle;
import android.system.Os;
import cutnative.*;
import org.json.JSONObject;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.Arrays;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicBoolean;

/** Separate bounded 3D grading native software proof. Nothing here invokes a UI,
 * ordinary editor, user device or external URI. */
public final class PairedCube3DQualification extends Instrumentation{
    private static final String[] STAGES={"scope","admit-cube","paired-trim","cancel-stale","half-render-readback","full-render-readback","preservation","cleanup"};
    private int phase=0;private File root,area;private String[] initialRoot;private HighPairNative.Output owned;
    private final AtomicBoolean stop=new AtomicBoolean();
    private void mark(String s){Bundle b=new Bundle();b.putString("stream","\nCUT_CUBE3D_V1 "+s+"\n");sendStatus(0,b);}
    private void pass(){mark("stage="+STAGES[phase++]+" result=passed");}
    private static void need(boolean x)throws IOException{if(!x)throw new IOException("3D software qualification contract");}
    private byte[] read(String name,int max,int exact)throws Exception{
        try(InputStream in=getContext().getAssets().open(name);ByteArrayOutputStream out=new ByteArrayOutputStream()){
            byte[] b=new byte[8192];for(int n;(n=in.read(b))!=-1;){need(n>0&&n<=max-out.size());out.write(b,0,n);}
            need(out.size()>0&&(exact<0||out.size()==exact));return out.toByteArray();
        }
    }
    private void write(String name,File dst,int max,int exact)throws Exception{
        try(InputStream in=getContext().getAssets().open(name);FileOutputStream out=new FileOutputStream(dst)){
            long size=0;byte[] b=new byte[131072];for(int i;(i=in.read(b))!=-1;){need(i>0&&i<=max-size);out.write(b,0,i);size+=i;}
            need(size>0&&(exact<0||size==exact));out.getFD().sync();
        }Os.chmod(dst.getPath(),0600);
    }
    private byte[] reference(String name)throws Exception{return read(name,3840,3840);}
    private String render(Cube3DRender look,HighPairProject p,String rev,File stereo,String expected,String wrong,String third)throws Exception{
        Cube3DRender.Result result=look.render(getTargetContext(),p,rev,stop);owned=result.media;
        need(result.strength==look.strength&&result.cubeSha.equals(look.cubeSha)&&result.recipe.equals(look.recipe(rev))&&owned.revision.equals(rev)&&owned.frames==40&&owned.samples==64000);
        String hash=owned.sha;File output=owned.file;need(hash.equals(HighPairNative.hash(output,stop)));
        HighProfileClock.Rate rate=new HighProfileClock.Rate(30,1);
        String decoder=HighProfileCodecs.softwareOnlyCandidates(1280,720,rate,false,0).get(0).name;
        byte[] actual=HighProfileVideoRenderer.readCurveFixtureSwatches(getTargetContext(),output,decoder,stop);
        byte[] ref=reference(expected);CurveSwatches.verify(ref,actual);need(CurveSwatches.rejects(reference(wrong),actual)&&CurveSwatches.rejects(reference(third),actual));
        byte[] outOfOrder=ref.clone();System.arraycopy(ref,96,outOfOrder,0,96);need(CurveSwatches.rejects(outOfOrder,actual));
        AacEditProof edit=AacEditProof.read(output);need(edit.present==64000);File decoded=File.createTempFile("cube3d-readback-",".pcm",area);
        try(HighProfileVideoRenderer.OwnedFd fd=HighProfileVideoRenderer.OwnedFd.open(root,output,false)){
            String named=HighPairNative.reopenedSoftwareDecoderForQa(fd);NativeMedia.Counts audio=NativeMedia.audio(output,1,decoded,stop,new AacPresentationClock(edit),named);
            need(audio.channels==2&&audio.samples==64000&&decoded.length()==256000);
            NativeMedia.sameAudio(stereo,decoded,stop);HighPairNative.stillNamesFile(fd,output);
        }finally{Files.delete(decoded.toPath());}
        need(hash.equals(HighPairNative.hash(output,stop)));clearOutput();
        mark("readback strength="+look.strength+" frames=40 colorComponents="+actual.length+" stereoPairs=64000 channels=2");return hash;
    }
    private void clearOutput()throws Exception{
        if(owned!=null){File f=owned.file;Files.deleteIfExists(f.toPath());Files.deleteIfExists(f.getParentFile().toPath());owned=null;}
    }
    private static void remove(File parent,File f)throws Exception{
        need(f.equals(f.getCanonicalFile())&&f.toPath().startsWith(parent.toPath()));
        if(f.isDirectory()){File[] files=f.listFiles();need(files!=null);for(File x:files)remove(parent,x);}
        Files.delete(f.toPath());
    }
    private void cleanup()throws Exception{
        clearOutput();if(area!=null){if(area.exists())remove(area,area);area=null;}
        if(initialRoot!=null){String[] entries=root.list();need(entries!=null);Arrays.sort(entries);need(Arrays.equals(initialRoot,entries));}
    }
    @Override public void onCreate(Bundle b){super.onCreate(b);start();}
    @Override public void onStart(){Bundle result=new Bundle();boolean ok=false;
        try{
            need(HighProfileQaBuild.PAIRED_CUBE3D_QA&&HighProfileQaBuild.PAIRED_AV_QA&&HighProfileQaBuild.PAIRED_LOOK_QA
                &&!HighProfileQaBuild.PAIRED_LOOK_EDITOR_QA&&!HighProfileQaBuild.PAIRED_EDITOR_QA&&!HighProfileQaBuild.SOFTWARE_EDITOR_QA);
            HighProfileCodecs.requireSoftwareGuest(1280,720,new HighProfileClock.Rate(30,1));mark("lane=SOFTWARE_ONLY");pass();
            root=getTargetContext().getNoBackupFilesDir().getCanonicalFile();initialRoot=root.list();need(initialRoot!=null);Arrays.sort(initialRoot);
            area=new File(root,"cut-cube3d-qa-"+UUID.randomUUID());need(area.mkdir());Os.chmod(area.getPath(),0700);
            byte[] srcCube=read("crossmix.cube",SoftwareCube3D.BYTE_LIMIT,-1);
            Cube3DRender half=Cube3DRender.parse(srcCube,50),full=Cube3DRender.parse(srcCube,100),zero=Cube3DRender.parse(srcCube,0);
            String sourceCubeHash=Cube3DRender.sha(srcCube);
            byte[] corrupt=srcCube.clone();Arrays.fill(corrupt,(byte)0);need(half.cubeSha.equals(sourceCubeHash));
            byte[] domain=new String(srcCube,StandardCharsets.US_ASCII).replace("DOMAIN_MIN 0 0 0","DOMAIN_MIN 0 1e-99 0").getBytes(StandardCharsets.US_ASCII);
            need(!Arrays.equals(domain,srcCube));
            for(byte[] bad:new byte[][]{corrupt,domain,"LUT_1D_SIZE 2\n0 0 0\n1 1 1\n".getBytes(StandardCharsets.US_ASCII),"LUT_3D_SIZE 33\n".getBytes(StandardCharsets.US_ASCII)}){
                boolean rejected=false;try{Cube3DRender.parse(bad,50);}catch(IOException e){rejected=true;}need(rejected);
            }
            boolean unsupported=false;try{Cube3DRender.parse(srcCube,25);}catch(IOException e){unsupported=true;}need(unsupported);
            need(CurveSwatches.rejects(reference("cube-full.bin"),reference("cube-half.bin"))&&CurveSwatches.rejects(reference("cube-zero.bin"),reference("cube-half.bin")));pass();

            File stereo=new File(area,"reference.pcm");write("cube-audio.pcm",stereo,256000,256000);
            File storeArea=new File(area,"store");HighPairStore store=Cutnative.openHighPairStore(storeArea.getPath());
            HighPairStage stage=store.makeStage();File source=new File(stage.originalPath());write("cube-source.mp4",source,16<<20,-1);
            String original=HighPairNative.hash(source,stop);HighPairProject p=HighPairNative.importStage(getTargetContext(),stage,original,stop);
            JSONObject initial=new JSONObject(p.state());String old=initial.getString("revision");
            need(initial.getLong("frames")==96&&initial.getString("originalSha").equals(original));
            String rev=new JSONObject(p.trim(old,8,48)).getString("revision");p=Cutnative.openHighPairStore(storeArea.getPath()).open(initial.getString("id"));
            JSONObject current=new JSONObject(p.state());need(rev.equals(current.getString("revision"))&&current.getLong("firstSample")==12800&&current.getLong("endSample")==76800);
            need(!half.recipe(rev).equals(full.recipe(rev))&&!half.recipe(rev).equals(zero.recipe(rev))&&!half.recipe(rev).equals(half.recipe(old)));pass();
            boolean stale=false;try{p.files(old);}catch(Exception expected){stale=true;}need(stale);
            String[] pre=root.list();need(pre!=null);Arrays.sort(pre);stop.set(true);boolean cancelled=false;
            try{half.render(getTargetContext(),p,rev,stop);}catch(IOException e){cancelled=e.getMessage()!=null&&e.getMessage().toLowerCase(java.util.Locale.ROOT).contains("cancel");}
            finally{stop.set(false);}
            String[] post=root.list();need(post!=null);Arrays.sort(post);need(cancelled&&Arrays.equals(pre,post)&&new JSONObject(p.state()).getString("revision").equals(rev));pass();
            String halfSHA=render(half,p,rev,stereo,"cube-half.bin","cube-zero.bin","cube-full.bin");pass();
            String fullSHA=render(full,p,rev,stereo,"cube-full.bin","cube-zero.bin","cube-half.bin");pass();
            JSONObject originalFiles=new JSONObject(p.files(rev));
            need(!halfSHA.equals(fullSHA)&&original.equals(HighPairNative.hash(new File(originalFiles.getString("Original")),stop))
               &&new JSONObject(p.state()).getString("revision").equals(rev)&&Cube3DRender.sha(srcCube).equals(sourceCubeHash));pass();
            cleanup();pass();ok=true;
        }catch(Throwable e){if(phase<STAGES.length)mark("stage="+STAGES[phase]+" result=failed");}
        finally{try{cleanup();}catch(Exception e){ok=false;}result.putString("stream","\nCUT_CUBE3D_V1 overall="+(ok?"passed":"failed")+"\n");finish(ok?Activity.RESULT_OK:Activity.RESULT_CANCELED,result);}
    }
}
