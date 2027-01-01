package org.geminert6.cut;

import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Paths;
import java.util.Arrays;
import java.util.Random;

public final class CurveHostTest {
    private static final String ID="LUT_1D_SIZE 2\n0 0 0\n1 1 1\n";
    private static void check(boolean b){if(!b)throw new AssertionError("curve host contract");}
    private static byte[] ascii(String s){return s.getBytes(StandardCharsets.US_ASCII);}
    private static void reject(byte[] s)throws Exception{
        try{SoftwareCurve1D.parse(s);throw new AssertionError("unexpected curve admission");}catch(IOException good){}
    }
    private static void unit()throws Exception{
        for(String s:new String[]{"","1 1 1","LUT_1D_SIZE 256\n0 0 0\n","LUT_1D_SIZE 257\n",
          "LUT_3D_SIZE 2\n0 0 0\n1 1 1\n","LUT_1D_SIZE 01\n","LUT_1D_SIZE 1\n"+ID,ID+"1 1 1\n",
          ID+"DOMAIN_MAX 1 1 1\n",ID+"LUT_1D_SIZE 2\n","FOO\n"+ID,"TITLE \"unfinished\n"+ID,
          "DOMAIN_MIN 0 0 1\n"+ID,"DOMAIN_MAX 1 0.99 1\n"+ID,"DOMAIN_MIN 0 0 0\nDOMAIN_MIN 0 0 0\n"+ID,
          "LUT_1D_SIZE 2\n0 NaN 0\n1 1 1","LUT_1D_SIZE 2\n0 0 0\nInf 1 1","LUT_1D_SIZE 2\n0 -0.1 0\n1 1 1",
          "LUT_1D_SIZE 2\n0 0 0\n1 2e9 1","LUT_1D_SIZE 2\n0 -0x2 0\n1 1 1","#\u0000\n"+ID,ID.replace("\n","\r")})reject(ascii(s));
        reject(new byte[SoftwareCurve1D.LENGTH_LIMIT+1]);reject(new byte[]{(byte)128});reject(null);
        SoftwareCurve1D id=SoftwareCurve1D.parse(ascii("# test\nTITLE \"neutral\"\r\nDOMAIN_MIN 0 0 0\nDOMAIN_MAX 1 1 1\n"+ID));
        byte[] p=new byte[1280*720*3/2];new Random(7).nextBytes(p);byte[] before=p.clone();
        id.grade(p,1280,720);check(Arrays.equals(before,p)&&id.isIdentity());
        for(int[] dimensions:new int[][]{{720,1280},{3840,2160},{2,2},{-1,1}}){try{id.grade(p,dimensions[0],dimensions[1]);throw new AssertionError();}catch(IOException ok){}}
        try{id.grade(new byte[0],1280,720);throw new AssertionError();}catch(IOException ok){}
        StringBuilder s=new StringBuilder("LUT_1D_SIZE 256\n");
        for(int x=0;x<256;x++){double a=x/255.0;s.append(a).append(' ').append(a).append(' ').append(a).append('\n');}
        check(SoftwareCurve1D.parse(ascii(s.toString())).isIdentity());

        // Four different lumas share one Cb/Cr. Independent floating-point model
        // checks clipped non-linear primaries and chroma averaged over all four,
        // not just the first pixel. Kernel must not touch any unrelated block.
        SoftwareCurve1D split=SoftwareCurve1D.parse(ascii("LUT_1D_SIZE 3\n0 .08 .1\n.7 .3 .4\n1 .83 .66\n"));
        Arrays.fill(p,(byte)80);int a=1280*720;Arrays.fill(p,a,a+a/4,(byte)151);Arrays.fill(p,a+a/4,p.length,(byte)86);
        int[] ids={0,1,1280,1281};int[] ys={16,53,156,235};
        for(int i=0;i<4;i++)p[ids[i]]=(byte)ys[i];
        split.grade(p,1280,720);double su=0,sv=0;
        double[][] controls={{0,.08,.1},{.7,.3,.4},{1,.83,.66}};
        for(int i=0;i<4;i++){
            double y=(ys[i]-16.0)/219,u=(151-128.0)/224,v=(86-128.0)/224;
            double[] in={y+2*(1-.2126)*v, y-2*.0722*(1-.0722)/.7152*u-2*.2126*(1-.2126)/.7152*v, y+2*(1-.0722)*u};
            double[] q=new double[3];
            for(int c=0;c<3;c++){
                double t=Math.max(0,Math.min(1,in[c]))*2;int low=Math.min(1,(int)t);
                q[c]=controls[low][c]+(t-low)*(controls[low+1][c]-controls[low][c]);
            }
            double l=.2126*q[0]+.7152*q[1]+.0722*q[2];
            check(Math.abs((p[ids[i]]&255)-(16+219*l))<2.0);
            su+=.5*(q[2]-l)/(1-.0722);sv+=.5*(q[0]-l)/(1-.2126);
        }
        check(Math.abs((p[a]&255)-(128+224*su/4))<2&&Math.abs((p[a+a/4]&255)-(128+224*sv/4))<2);
        byte[] e=new byte[CurveSwatches.BYTES],v=e.clone();CurveSwatches.verify(e,v);
        v[0]=7;check(CurveSwatches.rejects(e,v));for(int k=0;k<32;k++)v[k*3]=3;check(CurveSwatches.rejects(e,v));
        check(CurveSwatches.rejects(e,new byte[CurveSwatches.BYTES-1]));
    }
    public static void main(String[] args)throws Exception{
        if(args.length!=1)throw new IllegalArgumentException();unit();
        java.nio.file.Path dir=Paths.get(args[0]);SoftwareCurve1D color=SoftwareCurve1D.parse(Files.readAllBytes(dir.resolve("amber-print.cube")));
        byte[] graded=new byte[CurveSwatches.BYTES];
        byte[] p=new byte[1280*720*3/2];DataInputStream stream=new DataInputStream(new BufferedInputStream(System.in));
        for(int f=0;f<40;f++){
            stream.readFully(p);color.grade(p,1280,720);
            for(int gy=0;gy<4;gy++)for(int gx=0;gx<8;gx++)for(int k=0;k<3;k++){
                int offset=k==0?0:k==1?1280*720:1280*720*5/4,scale=k==0?1:2,stride=1280/scale;
                int x=(80+gx*160)/scale, y=(90+gy*180)/scale,sum=0;
                for(int j=-2;j<2;j++)for(int i=-2;i<2;i++)sum+=p[offset+(y+j)*stride+x+i]&255;
                graded[(f*32+gy*8+gx)*3+k]=(byte)((sum+8)/16);
            }
        }
        check(stream.read()==-1);byte[] exp=Files.readAllBytes(dir.resolve("look-expected.bin")),plain=Files.readAllBytes(dir.resolve("look-plain.bin"));
        CurveSwatches.verify(exp,graded);check(CurveSwatches.rejects(plain,graded));
        int max=0;long sum=0;
        for(int i=0;i<graded.length;i++){int diff=Math.abs((graded[i]&255)-(exp[i]&255));max=Math.max(max,diff);sum+=diff;}
        int negatives=0;
        for(int i=0;i<40;i++)for(int j=0;j<40;j++){if(i==j)continue;
            byte[] corrupted=exp.clone();System.arraycopy(exp,i*96,corrupted,j*96,96);check(CurveSwatches.rejects(corrupted,graded));negatives++;}
        System.out.println("Host RGB curve vs independent FFmpeg LUT: 40 frames, 1280 patch locations, 3840 components; max code difference="+max+", mean="+(sum/3840.0)+"; rejected "+negatives+" wrong-ordinal fixtures plus the no-op.");
    }
}
