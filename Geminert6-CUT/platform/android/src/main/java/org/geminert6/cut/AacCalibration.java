package org.geminert6.cut;
import java.io.*;
/** Separate deterministic test-only signal used to qualify the active encoder;
 * no user audio enters the delay estimator. */
final class AacCalibration {
    static final int N=16384,MAX_DELAY=4096,TAIL=8192,FRAME=1024;
    private AacCalibration(){}
    static IOException invalid(){return new IOException("AAC codec calibration is unqualified.");}
    static short[] signal(){
        short[] a=new short[N*2];int[][] bursts={{2371,1897,711,2137,1321,4973},{4739,1561,2971,541,1847,3571},{6911,1021,911,3179,2731,6073},{8677,1607,1433,4289,799,2539},{11019,1783,3671,1091,1973,5393},{13511,1591,2477,6029,1229,2111}};
        for(int[] b:bursts)for(int j=0;j<b[1];j++){
            int at=b[0]+j;double t=j/48000.0,frac=j/(double)b[1],env=Math.min(1,Math.min(j,b[1]-1-j)/96.0);
            double l=4800*Math.sin(2*Math.PI*(b[2]*t+340*t*frac))+2900*Math.sin(2*Math.PI*(b[3]*t-220*t*frac));
            double r=4300*Math.sin(2*Math.PI*(b[4]*t-270*t*frac))+2700*Math.sin(2*Math.PI*(b[5]*t+170*t*frac));
            a[at*2]=(short)Math.round(env*l);a[at*2+1]=(short)Math.round(env*r);
        }return a;
    }
    static byte[] pcm(short[] s){byte[] a=new byte[s.length*2];for(int i=0;i<s.length;i++){a[2*i]=(byte)s[i];a[2*i+1]=(byte)(s[i]>>8);}return a;}
    static short[] load(File f)throws IOException{
        try(RandomAccessFile r=new RandomAccessFile(f,"r")){long n=r.length();if(n<4||n>4L*(N+TAIL+MAX_DELAY+FRAME)||n%4!=0)throw invalid();byte[] b=new byte[(int)n];r.readFully(b);short[] x=new short[b.length/2];for(int i=0;i<x.length;i++)x[i]=(short)((b[i*2]&255)|((b[i*2+1]&255)<<8));return x;}
    }
    static final class Score{final int lag;final double ref,best,next;Score(int l,double r,double b,double n){lag=l;ref=r;best=b;next=n;}}
    static Score infer(short[] ref,short[] raw,int from,int to)throws IOException{
        if(ref.length!=N*2||raw.length%2!=0||from<0||to>N||to<=from||raw.length/2<N+MAX_DELAY)throw invalid();
        long refPower=0;for(int i=from*2;i<to*2;i++){long v=ref[i];refPower+=v*v;}
        long best=Long.MAX_VALUE,next=Long.MAX_VALUE;int lagBest=-1;
        for(int lag=0;lag<=MAX_DELAY;lag++){long score=0;for(int i=from*2;i<to*2;i++){long d=(long)ref[i]-raw[i+lag*2];score+=d*d;}if(score<best){next=best;best=score;lagBest=lag;}else if(score<next){next=score;}}
        long count=2L*(to-from);double r=Math.sqrt(refPower/(double)count),a=Math.sqrt(best/(double)count),b=Math.sqrt(next/(double)count);
        if(lagBest<0||r<300||a>Math.max(180,r*.25)||b-a<Math.max(40,r*.025))throw invalid();return new Score(lagBest,r,a,b);
    }
    static int delay(short[] reference,short[] raw)throws IOException{
        Score first=infer(reference,raw,1536,8192),second=infer(reference,raw,8192,15872);if(first.lag!=second.lag)throw invalid();int delay=first.lag;
        for(int at=0;at<reference.length;at+=4096){int n=Math.min(4096,reference.length-at);long power=0,error=0;for(int i=at;i<at+n;i++){long v=reference[i],d=v-raw[i+delay*2];power+=v*v;error+=d*d;}if(Math.sqrt(error/(double)n)>Math.max(220,Math.sqrt(power/(double)n)*.40))throw invalid();}return delay;
    }
    static int lead(int delay)throws IOException{if(delay<0||delay>MAX_DELAY)throw invalid();return (FRAME-delay%FRAME)%FRAME;}
}
