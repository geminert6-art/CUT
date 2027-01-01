package org.geminert6.cut;
import java.io.*;import java.nio.file.*;import java.util.*;import java.util.concurrent.atomic.AtomicBoolean;
/** Actual synthetic APK fixture and FFmpeg reference only. Never Android media runtime. */
public final class HighPairFixtureContractTest {
    static void require(boolean b){if(!b)throw new AssertionError("Paired fixture contract refused");}
    static double rms(byte[] p,int ch,int from,int to){double sum=0;for(int i=from;i<to;i++){long a=NativeMedia.shortAt(p,4*i+2*ch);sum+=a*a;}return Math.sqrt(sum/(to-from));}
    static void beacon(byte[] p,int ch,int from,int to){require(rms(p,ch,from,to)>3000&&rms(p,1-ch,from,to)<500);}
    static void refused(File ref,byte[] variant)throws Exception{
        File f=File.createTempFile("pair-qa-host-",".pcm");try{Files.write(f.toPath(),variant);try{NativeMedia.sameAudio(ref,f,new AtomicBoolean());throw new AssertionError("Lost asymmetric channel/timing proof");}catch(IOException expected){}}finally{Files.delete(f.toPath());}
    }
    public static void main(String[] args)throws Exception{
        File input=new File(args[0]),ref=new File(args[1]);byte[] pcm=Files.readAllBytes(ref.toPath());
        require(input.length()>0&&pcm.length==64000*4);
        byte[] a={(byte)0x11,(byte)0x90};require(HighPairFormat.acceptsAsc(a)&&HighPairFormat.acceptsAsc(new byte[]{0x11,(byte)0x90,0x56,(byte)0xe5,0}));
        for(byte[] b:new byte[][]{{0x12,0x10},{0x11,(byte)0x88},{0x11,(byte)0x90,0x56,(byte)0xe5,(byte)0x80},{0x11,(byte)0x90,0},{0x11,(byte)0x90,0x56,(byte)0xe5,0,0},null})require(!HighPairFormat.acceptsAsc(b));
        AacEditProof inputEdit=AacEditProof.read(input);require(inputEdit.present==153600&&inputEdit.start==1024&&inputEdit.coded==inputEdit.present+inputEdit.start+inputEdit.padding);
        require(inputEdit.admits(3200000,153600,0,true,(int)inputEdit.start,true,(int)inputEdit.padding));
        require(!inputEdit.admits(3200000,153599,0,true,(int)inputEdit.start,true,(int)inputEdit.padding));
        beacon(pcm,0,5400,8350);beacon(pcm,1,24000,30100);beacon(pcm,0,45000,49500);beacon(pcm,1,58200,61000);
        byte[] swapped=pcm.clone();for(int i=0;i<pcm.length;i+=4){swapped[i]=pcm[i+2];swapped[i+1]=pcm[i+3];swapped[i+2]=pcm[i];swapped[i+3]=pcm[i+1];}refused(ref,swapped);
        byte[] shifted=new byte[pcm.length];System.arraycopy(pcm,0,shifted,4*1600,pcm.length-4*1600);refused(ref,shifted);refused(ref,new byte[pcm.length]);
        System.out.println("Actual paired fixture 96 frames' audio presentation, 153600 -> 64000 reference stereo pairs; distinct left/right beacons, swap/one-frame-shift/mute refusals and strict codec config passed. Host-only, not Android execution.");
    }
}
