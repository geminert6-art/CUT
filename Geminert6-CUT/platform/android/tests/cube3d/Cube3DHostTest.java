package org.geminert6.cut;

import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.util.*;

public final class Cube3DHostTest{
    private static final int W=1280,H=720;
    private static void need(boolean v)throws IOException{if(!v)throw new IOException("Independent 3D interpolation contract");}
    private static byte[] ascii(String s){return s.getBytes(StandardCharsets.US_ASCII);}
    private static void reject(byte[] raw)throws Exception{
        try{SoftwareCube3D.parse(raw);throw new AssertionError("unexpected 3D admission");}catch(IOException good){}
    }
    private static String analytic(int edge,boolean identity){
        StringBuilder b=new StringBuilder("LUT_3D_SIZE "+edge+"\n");
        for(int z=0;z<edge;z++)for(int y=0;y<edge;y++)for(int x=0;x<edge;x++){
            double r=x/(double)(edge-1),g=y/(double)(edge-1),v=z/(double)(edge-1);
            b.append(identity?r:r*g).append(" ").append(identity?g:g*v).append(" ").append(identity?v:v*r).append("\n");
        }return b.toString();
    }
    private static int channel(int color,int n){return color>>>(16-8*n)&255;}
    private static double[] math(double r,double g,double b){
        return new double[]{.06+.38*r+.17*g+.27*r*(1-b)+.10*g*b,
            .05+.22*r+.43*g+.20*g*(1-r)+.09*r*b,
            .10+.18*(1-r)+.38*b+.24*g*b+.08*r*g};
    }
    private static void analyticTests(SoftwareCube3D actual)throws Exception{
        String good=analytic(2,false);
        for(String bad:new String[]{"","LUT_1D_SIZE 2\n0 0 0\n1 1 1","LUT_3D_SIZE 1\n",good+"1 1 1\n",good+"LUT_3D_SIZE 2",
            good+"DOMAIN_MIN 0 0 0","LUT_3D_SIZE 18\n","LUT_3D_SIZE 33\n","LUT_3D_SIZE -1\n","LUT_3D_SIZE 02\n",
            "LUT_3D_SIZE 2\n0 0 0\n","DOMAIN_MIN 0 .1 0\n"+good,"DOMAIN_MAX 1 1 2\n"+good,"DOMAIN_MAX 1 1 1\nDOMAIN_MAX 1 1 1\n"+good,
            "DOMAIN_MIN 0 0 0\nLUT_1D_SIZE 2\n"+good,"TITLE \"bad\n"+good,"LUT_3D_INPUT_RANGE 0 1\n"+good,good.replace("0.0","NaN"),
            good.replace("0.0","-.1"),good.replace("0.0","1.001"),good.replace("0.0","0x0"),good.replace("0.0","1e999999999"),
            good.replace("0.0","Infinity"),good.replace("0.0","1.0000000000000000001"),"DOMAIN_MAX 0.999999999999999999 1 1\n"+good,
            "DOMAIN_MIN 0 1e-99 0\n"+good,good.replace("\n","\r"),"#\u0000\n"+good,"#"+String.join("",Collections.nCopies(260,"a"))+"\n"+good})
            reject(ascii(bad));
        reject(null);reject(new byte[]{(byte)128});reject(new byte[SoftwareCube3D.BYTE_LIMIT+1]);
        SoftwareCube3D product=SoftwareCube3D.parse(ascii("TITLE \"Nonseparable\"\r\nDOMAIN_MIN 0 0 0\nDOMAIN_MAX 1 1 1\n"+good)),
                id=SoftwareCube3D.parse(ascii(analytic(17,true))),lattice=SoftwareCube3D.parse(ascii(analytic(5,false)));
        Random rand=new Random(98241);
        for(int i=0;i<4104;i++){
            int r=i<8?(i&1)*255:rand.nextInt(256),g=i<8?(i>>1&1)*255:rand.nextInt(256),b=i<8?(i>>2&1)*255:rand.nextInt(256);
            int[] values={r,g,b};double[] exp={r*g/255.0,g*b/255.0,b*r/255.0};double[] original=math(r/255.0,g/255.0,b/255.0);
            for(int n:new int[]{0,50,100}){
                int a=product.rgb(r,g,b,n),m=lattice.rgb(r,g,b,n),c=actual.rgb(r,g,b,n),iv=id.rgb(r,g,b,n);
                for(int k=0;k<3;k++){
                    double want=(1-n/100.0)*values[k]+(n/100.0)*exp[k],cross=(1-n/100.0)*values[k]+(n/100.0)*255*original[k];
                    need(Math.abs(channel(a,k)-want)<=1&&Math.abs(channel(m,k)-want)<=1&&Math.abs(channel(c,k)-cross)<=1&&channel(iv,k)==values[k]);
                }
            }
        }
        // A 3D cross-column must respond to another input channel, not a
        // disguised per-channel 1D or channel permutation implementation.
        need(channel(product.rgb(192,64,8,100),0)==48&&channel(product.rgb(192,192,8,100),0)==145);
        for(int n:new int[]{-1,1,25,99,101})try{actual.rgb(128,64,48,n);throw new AssertionError("bad strength");}catch(IOException refused){}
        for(int[] c:new int[][]{{-1,0,0},{0,256,0},{0,0,256}})try{actual.rgb(c[0],c[1],c[2],50);throw new AssertionError();}catch(IOException refused){}
        byte[] p=new byte[W*H*3/2];rand.nextBytes(p);byte[] old=p.clone();actual.grade(p,W,H,0);need(Arrays.equals(old,p));
        try{actual.grade(p,720,1280,50);throw new AssertionError();}catch(IOException refused){}
        try{actual.grade(new byte[1],W,H,100);throw new AssertionError();}catch(IOException refused){}
        // Four distinct lumas in one chroma block. Compare independently
        // computed BT.709 + continuous cross-channel look, including all
        // four chroma contributions rather than just the first pixel.
        int area=W*H;Arrays.fill(p,(byte)80);Arrays.fill(p,area,area+area/4,(byte)145);Arrays.fill(p,area+area/4,p.length,(byte)98);
        int[] loc={0,1,W,W+1},yin={16,65,135,235};
        for(int i=0;i<4;i++)p[loc[i]]=(byte)yin[i];
        actual.grade(p,W,H,100);double us=0,vs=0;
        for(int i=0;i<4;i++){
            double y=(yin[i]-16.0)/219,u=(145-128.0)/224,v=(98-128.0)/224;
            double r=limit(y+1.5748*v),g=limit(y-2*.0722*(1-.0722)/.7152*u-2*.2126*(1-.2126)/.7152*v),b=limit(y+1.8556*u);
            double[] q=math(r,g,b);double l=.2126*q[0]+.7152*q[1]+.0722*q[2];
            need(Math.abs((p[loc[i]]&255)-(16+219*l))<2.5);us+=(q[2]-l)/(2*(1-.0722));vs+=(q[0]-l)/(2*(1-.2126));
        }
        need(Math.abs((p[area]&255)-(128+224*us/4))<2.5&&Math.abs((p[area+area/4]&255)-(128+224*vs/4))<2.5);
        System.out.println("3D parser rejection, red-fastest axes, independent products at 2/5 grids, 17-edge identity, 4104 RGB lattice points at 0/50/100, typed bounds and mixed-chroma proof passed.");
    }
    static double limit(double x){return Math.max(0,Math.min(1,x));}
    static void sample(byte[] p,byte[] out,int f){
        for(int y=0;y<4;y++)for(int x=0;x<8;x++)for(int k=0;k<3;k++){
            int d=k==0?1:2,offset=k==0?0:k==1?W*H:W*H*5/4,pw=W/d;
            int cx=(80+x*160)/d,cy=(90+y*180)/d,s=0;
            for(int j=-2;j<2;j++)for(int i=-2;i<2;i++)s+=p[offset+(cy+j)*pw+cx+i]&255;
            out[(f*32+y*8+x)*3+k]=(byte)((s+8)/16);
        }
    }
    public static void main(String[] args)throws Exception{
        Path dir=Paths.get(args[0]);SoftwareCube3D cube=SoftwareCube3D.parse(Files.readAllBytes(dir.resolve("crossmix.cube")));
        analyticTests(cube);
        byte[][] samples={new byte[3840],new byte[3840],new byte[3840]},ref={Files.readAllBytes(dir.resolve("cube-zero.bin")),Files.readAllBytes(dir.resolve("cube-half.bin")),Files.readAllBytes(dir.resolve("cube-full.bin"))};
        byte[] original=new byte[W*H*3/2],buf=original.clone();DataInputStream in=new DataInputStream(new BufferedInputStream(System.in));
        for(int frame=0;frame<40;frame++){
            in.readFully(original);
            for(int n=0;n<3;n++){
                System.arraycopy(original,0,buf,0,buf.length);cube.grade(buf,W,H,n*50);if(n==0)need(Arrays.equals(buf,original));
                sample(buf,samples[n],frame);
            }
        }
        need(in.read()==-1);
        int wrong=0;
        for(int n=0;n<3;n++){
            CurveSwatches.verify(ref[n],samples[n]);int max=0;long sum=0;
            for(int i=0;i<3840;i++){int d=Math.abs((ref[n][i]&255)-(samples[n][i]&255));sum+=d;max=Math.max(max,d);}
            for(int i=0;i<40;i++)for(int m=0;m<3;m++)if(m!=n){
                byte[] fail=ref[n].clone();System.arraycopy(ref[m],i*96,fail,i*96,96);need(CurveSwatches.rejects(fail,samples[n]));wrong++;
            }
            System.out.println("3D strength "+n*50+"% / 40 frame charts / 3840 color components vs independent FFmpeg trilinear: max="+max+", mean="+sum/3840.0);
        }
        int slip=0;for(int n=1;n<3;n++)for(int i=0;i<40;i++)for(int j=0;j<40;j++)if(i!=j){
            byte[] fail=ref[n].clone();System.arraycopy(ref[n],j*96,fail,i*96,96);need(CurveSwatches.rejects(fail,samples[n]));slip++;
        }
        System.out.println("Rejected all "+wrong+" wrong-strength single-frame controls and "+slip+" misplaced-frame controls.");
    }
}
