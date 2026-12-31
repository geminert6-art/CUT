package org.geminert6.cut;

import android.app.*;
import android.content.*;
import android.os.Bundle;
import cutnative.*;
import org.json.*;
import java.io.*;
import java.util.*;
import java.util.concurrent.atomic.AtomicBoolean;

/** Actual native test entry point for a disposable Android install. A build of
 * this runner is not evidence that the installed test has passed. */
public final class NativeQualification extends Instrumentation {
 private final AtomicBoolean stop=new AtomicBoolean();
 @Override public void onCreate(Bundle args){super.onCreate(args);start();}
 private void pass(String message){Bundle b=new Bundle();b.putString("stream","\nPASS "+message+"\n");sendStatus(0,b);}
 private void trace(NativeMedia.Phase p){Bundle b=new Bundle();b.putString("stream","\nCUT_EXPORT_STAGE_V1 "+p.name()+"\n");sendStatus(0,b);}
 private static void need(boolean value,String message)throws IOException{if(!value)throw new IOException(message);}
 private File stage(Store store,String asset)throws Exception{
  File f=new File(store.makeStage(false));
  try(InputStream in=getContext().getAssets().open(asset);FileOutputStream out=new FileOutputStream(f)){byte[] b=new byte[65536];for(int n;(n=in.read(b))!=-1;)if(n>0)out.write(b,0,n);out.getFD().sync();}return f;
 }
 @Override public void onStart(){
  Bundle report=new Bundle();
  NativeMedia.AacClockEvidence evidence=new NativeMedia.AacClockEvidence();
  NativeMedia.ExportPcmEvidence pcmEvidence=new NativeMedia.ExportPcmEvidence();
  try{
   File root=new File(getTargetContext().getNoBackupFilesDir(),"cut-native-qualification-"+UUID.randomUUID());need(root.mkdir(),"private fixture dir unavailable");
   // Ordinary app-private filesystem; no adb or root permissions. This gate
   // includes real Android SELinux/filesystem behavior of the shared journal.
   Store store=Cutnative.openStore(new File(root,"store").getCanonicalPath());
   String projectID=store.create("Native qualification");
   Project project=store.open(projectID);pass("app-private journal init");
   for(String name:new String[]{"silent.mp4","tone.mp4"}){
     File selected=stage(store,name);
     File sourcePcm=name.equals("tone.mp4")?new File(root,"tone-source.pcm"):null;
     JSONObject metadata=NativeMedia.probe(selected,"",sourcePcm,stop,evidence);
     need(metadata.getLong("frames")==96,"source decoder frame count");
     if(name.equals("tone.mp4")){
       need(metadata.getInt("audioChannels")==2&&metadata.getLong("audioSamples")==153600&&metadata.getLong("audioOffsetSamples")==0,"source AAC exact samples");
       File reference=new File(root,"tone-reference.pcm");
       try(InputStream in=getContext().getAssets().open("tone-reference.pcm");FileOutputStream out=new FileOutputStream(reference)){byte[] b=new byte[65536];for(int n;(n=in.read(b))!=-1;)if(n>0)out.write(b,0,n);out.getFD().sync();}
       need(reference.length()==614400&&sourcePcm.length()==614400,"source AAC exact reference byte count");
       NativeMedia.sameAudio(reference,sourcePcm,stop);
     }
     project.addVideo(selected.getAbsolutePath(),name,metadata.toString());
     store.removeStage(selected.getAbsolutePath());pass("fully decoded "+name+" and autosaved original");
   }
   JSONObject doc=new JSONObject(project.document());JSONArray clips=doc.getJSONArray("clips");
   String first=clips.getJSONObject(0).getString("id"), second=clips.getJSONObject(1).getString("id");
   project.trim(first,7,61);project.split(first,31);project.trim(second,16,80);project.reorder(second,0);project.audio(second,false,-3000);
   project.undo();project.redo();
   project=store.open(projectID);JSONObject plan=new JSONObject(project.plan());need(plan.getLong("frames")==118,"edited exact frame plan");pass("trim/split/reorder/gain/autosave/restart");
   trace(NativeMedia.Phase.PROOF_REPROBE);
   JSONArray proof=new JSONArray(),segments=plan.getJSONArray("segments");Map<String,NativeMedia.Original> originals=new LinkedHashMap<>();
   File work=new File(root,"render");need(work.mkdir(),"native work directory unavailable");
   for(int i=0;i<segments.length();i++){
    String id=segments.getJSONObject(i).getString("assetId");if(originals.containsKey(id))continue;
    File original=new File(project.original(id)),pcm=new File(work,id+".pcm");
    JSONObject p=NativeMedia.probe(original,id,pcm,stop,evidence);proof.put(p);originals.put(id,new NativeMedia.Original(original,pcm,p));
   }
   trace(NativeMedia.Phase.ADMIT);
   JSONObject admitted=new JSONObject(project.admit(proof.toString()));
   trace(NativeMedia.Phase.OUTPUT_STAGE);
   File output=new File(store.makeStage(true));NativeMedia.Counts counts=NativeMedia.export(admitted.getJSONObject("plan"),originals,work,output,stop,ignored->{},this::trace,pcmEvidence);
   trace(NativeMedia.Phase.REVISION_VERIFY);
   project.verifyOutput(admitted.getString("revision"),counts.frames,counts.samples);need(counts.frames==118,"native decoded frames");pass("actual AVC + AAC native transcode, mux and independent frame/audio verification");
   trace(NativeMedia.Phase.PORTABLE_PACK);String pkg=store.makeStage(true);project.pack(pkg);trace(NativeMedia.Phase.PORTABLE_IMPORT);String importedID=store.importPackage(pkg);
   trace(NativeMedia.Phase.PORTABLE_VERIFY);
   Project imported=store.open(importedID);need(imported.document().equals(project.document()),"portable round-trip differs");pass("native portable .g6project write and import");
   // Launch actual entry point in same signed, disposable target install.
   Intent launch=new Intent(getTargetContext(),MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
   trace(NativeMedia.Phase.ACTIVITY_LAUNCH);
   Activity activity=startActivitySync(launch);waitForIdleSync();need(activity instanceof MainActivity,"actual Activity launch failed");
   pass("MainActivity launch");
   runOnMainSync(activity::finish);
   report.putString("stream","\nPASS native qualification. Manual SAF, accessibility and real device hardware matrix remain required.\n");finish(Activity.RESULT_OK,report);
  }catch(Throwable failure){report.putString("stream","\nFAIL native qualification: "+failure+"\n"+(evidence.failedLine==null?"":evidence.failedLine+"\n")+(pcmEvidence.failedLine==null?"":pcmEvidence.failedLine+"\n")+(pcmEvidence.formatLine==null?"":pcmEvidence.formatLine+"\n")+(pcmEvidence.clockLine==null?"":pcmEvidence.clockLine+"\n"));finish(Activity.RESULT_CANCELED,report);}
 }
}
