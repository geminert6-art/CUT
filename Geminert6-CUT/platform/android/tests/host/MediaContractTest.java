package org.geminert6.cut;
import java.io.*;
import java.nio.file.*;
import java.util.Arrays;
import java.util.concurrent.atomic.AtomicBoolean;

/** CPU-only contract checks. Loading android.jar stubs is not running Android. */
public final class MediaContractTest {
 static void expect(boolean condition,String message){if(!condition)throw new AssertionError(message);}
 interface Attempt{void run()throws Exception;}
 static void rejected(Attempt a,String message)throws Exception{try{a.run();throw new AssertionError(message);}catch(IOException good){}}
 static byte[] pcm(int frames,int phase,int amplitude){byte[] b=new byte[frames*4];for(int i=0;i<frames;i++){int v=((i+phase)%80<40?amplitude:-amplitude);NativeMedia.writeShort(b,i*4,v);NativeMedia.writeShort(b,i*4+2,-v);}return b;}
 public static void main(String[] args)throws Exception{
  expect(NativeMedia.clock(33333,1,30),"floor clock");
  expect(NativeMedia.clock(33334,1,30),"round clock");
  expect(!NativeMedia.clock(33400,1,30),"off-grid");
  expect(NativeMedia.amplified(30000,2)==32767,"positive clipping");
  expect(NativeMedia.amplified(-30000,2)==-32768,"negative clipping");
  byte[] sig=new byte[432], near=new byte[432];Arrays.fill(sig,(byte)90);Arrays.fill(near,(byte)93);NativeMedia.sameFrame(sig,near);
  Arrays.fill(near,144,288,(byte)200);rejected(()->NativeMedia.sameFrame(sig,near),"wrong chroma accepted");
  Path temp=Files.createTempDirectory("cut-audio-test");File expected=temp.resolve("expected").toFile(), actual=temp.resolve("actual").toFile();AtomicBoolean cancel=new AtomicBoolean();
  try{
    Files.write(expected.toPath(),pcm(4096,0,10000));Files.write(actual.toPath(),pcm(4096,0,9900));NativeMedia.sameAudio(expected,actual,cancel);
    Files.write(actual.toPath(),pcm(4096,40,10000));rejected(()->NativeMedia.sameAudio(expected,actual,cancel),"shifted PCM accepted");
    Files.write(actual.toPath(),new byte[4096*4]);rejected(()->NativeMedia.sameAudio(expected,actual,cancel),"incorrectly muted audio accepted");
    Files.write(expected.toPath(),new byte[4096*4]);Files.write(actual.toPath(),new byte[5120*4]);NativeMedia.sameAudio(expected,actual,cancel);
    byte[] tail=new byte[5120*4];NativeMedia.writeShort(tail,4096*4+2,3000);Files.write(actual.toPath(),tail);rejected(()->NativeMedia.sameAudio(expected,actual,cancel),"audible extra padding accepted");
    cancel.set(true);rejected(()->NativeMedia.sameAudio(expected,actual,cancel),"cancel ignored");
  }finally{Files.deleteIfExists(expected.toPath());Files.deleteIfExists(actual.toPath());Files.deleteIfExists(temp);}
  System.out.println("PASS host-only media checks: frame microclock, clipping, luma/chroma discrepancy, aligned PCM, shift, mute, padding, cancellation");
 }
}
