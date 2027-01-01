package org.geminert6.cut;

import java.io.*;
import java.nio.file.*;
import java.util.Arrays;

/** Java kernel vs independently generated FFmpeg RGB-strength references. */
public final class LookStrengthHostTest{
    static final int W=1280,H=720;
    static void need(boolean b)throws IOException{if(!b)throw new IOException("strength host contract");}
    static void chart(byte[] pixels,byte[] sig,int f){
        for(int y=0;y<4;y++)for(int x=0;x<8;x++)for(int k=0;k<3;k++){
            int d=k==0?1:2,off=k==0?0:k==1?W*H:W*H*5/4,pw=W/d;
            int col=(80+x*160)/d,row=(90+y*180)/d,sum=0;
            for(int j=-2;j<2;j++)for(int i=-2;i<2;i++)sum+=pixels[off+(row+j)*pw+col+i]&255;
            sig[(f*32+y*8+x)*3+k]=(byte)((sum+8)/16);
        }
    }
    public static void main(String[] args)throws Exception{
        Path path=Paths.get(args[0]);SoftwareCurve1D lut=SoftwareCurve1D.parse(Files.readAllBytes(path.resolve("amber-print.cube")));
        for(int bad:new int[]{-1,101}){try{lut.atStrength(bad);throw new AssertionError("out-of-range");}catch(IOException ok){}}
        SoftwareCurve1D half=lut.atStrength(50),zero=lut.atStrength(0);
        need(zero.isIdentity()&&!half.isIdentity()&&lut.atStrength(100)==lut);
        byte[] sig0=new byte[3840],sig50=new byte[3840],sig100=new byte[3840],original=new byte[W*H*3/2];
        DataInputStream in=new DataInputStream(new BufferedInputStream(System.in));
        for(int i=0;i<40;i++){
            in.readFully(original);byte[] frame=original.clone();
            zero.grade(frame,W,H);need(Arrays.equals(frame,original));chart(frame,sig0,i);
            half.grade(frame,W,H);chart(frame,sig50,i);System.arraycopy(original,0,frame,0,frame.length);
            lut.grade(frame,W,H);chart(frame,sig100,i);
        }
        need(in.read()==-1);
        byte[] ref0=Files.readAllBytes(path.resolve("look-plain.bin")),ref50=Files.readAllBytes(path.resolve("look-half.bin")),ref100=Files.readAllBytes(path.resolve("look-expected.bin"));
        CurveSwatches.verify(ref0,sig0);CurveSwatches.verify(ref50,sig50);CurveSwatches.verify(ref100,sig100);
        for(int i=0;i<40;i++){
            byte[] wrong=ref50.clone();System.arraycopy(ref0,i*96,wrong,i*96,96);need(CurveSwatches.rejects(wrong,sig50));
            System.arraycopy(ref100,i*96,wrong,i*96,96);need(CurveSwatches.rejects(wrong,sig50));
        }
        int max=0;double mean=0;for(int i=0;i<sig50.length;i++){int d=Math.abs((sig50[i]&255)-(ref50[i]&255));mean+=d;max=Math.max(max,d);}
        System.out.println("40 frame exact bypass verified; 3840 half-grade components vs independently mixed FFmpeg LUT: maximum="+max+", mean="+mean/3840+"; all 80 one-frame wrong-strength controls refused. Full-strength regression still matches.");
    }
}
