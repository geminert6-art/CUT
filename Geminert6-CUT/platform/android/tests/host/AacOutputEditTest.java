package org.geminert6.cut;
import java.io.*;
import java.util.Arrays;
public final class AacOutputEditTest {
 static void require(boolean b){if(!b)throw new AssertionError("AAC calibration/edit test failed");}
 static void reject(short[] ref,short[] raw)throws IOException{try{AacCalibration.delay(ref,raw);throw new AssertionError("invalid calibration accepted");}catch(IOException ok){}}
 public static void main(String[] args)throws Exception {
  short[] ref=AacCalibration.signal();
  for(int lag:new int[]{0,1024,1600,2048,4096}){short[] raw=new short[(AacCalibration.N+AacCalibration.TAIL)*2];System.arraycopy(ref,0,raw,lag*2,ref.length);require(AacCalibration.delay(ref,raw)==lag);require((lag+AacCalibration.lead(lag))%1024==0);}
  reject(ref,new short[(AacCalibration.N+AacCalibration.TAIL)*2]);reject(ref,new short[ref.length]);
  short[] changed=new short[(AacCalibration.N+AacCalibration.TAIL)*2];System.arraycopy(ref,0,changed,2048*2,8192*2);System.arraycopy(ref,8192*2,changed,(8192+1600)*2,(AacCalibration.N-8192)*2);reject(ref,changed);
  if(args.length==2){
   File raw=new File(args[0]),corrected=new File(args[1]);
   AacOutputEdit.write(raw,corrected,96,153600,1024);
   AacEditProof proof=AacEditProof.read(corrected);require(proof.coded==154624&&proof.present==153600&&proof.start==1024);
   byte[] sig=java.nio.file.Files.readAllBytes(corrected.toPath());
   try{AacOutputEdit.write(raw,corrected,96,153600,1024);throw new AssertionError("overwritten");}catch(IOException ok){}
   require(Arrays.equals(sig,java.nio.file.Files.readAllBytes(corrected.toPath())));
   File bad=new File(corrected.getParentFile(),"wrong-clock.mp4");
   try{AacOutputEdit.write(raw,bad,95,152000,1024);throw new AssertionError("wrong video count");}catch(IOException ok){require(!bad.exists());}
  }
  System.out.println("Nonperiodic AAC calibration and bounded output edit checks passed.");
 }
}
