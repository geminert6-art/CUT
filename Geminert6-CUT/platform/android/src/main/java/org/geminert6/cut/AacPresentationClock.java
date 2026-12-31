package org.geminert6.cut;
import java.io.IOException;
/** Final own-output decoding only, with independently verified persisted AAC
 * single edit. Validate each coded packet and either exact continuous PCM or
 * exact SkipCutBuffer trailing holdback; never shift PCM for comparison. */
final class AacPresentationClock {
    static final long FRAME=1024,SR=48000,INVALID=-2,PENDING=-1;
    final long coded,present,delay,pad;
    long packets,emitted,inputOrigin=Long.MIN_VALUE,normalOrigin=Long.MIN_VALUE,rawEnd=PENDING,shiftedEnd=PENDING;
    boolean normal=true;String failedLine;
    AacPresentationClock(AacEditProof p)throws IOException{
        coded=p.coded;present=p.present;delay=p.start;pad=p.padding;
        if(coded<=0||coded>AacEditProof.MAX_CODED||coded%FRAME!=0||present<=0||delay<0||delay%FRAME!=0||pad<0||coded!=present+delay+pad||delay+pad>AacEditProof.MAX_TRIM)throw new IOException("Persisted AAC presentation clock differs.");
    }
    static long sample(long us){return Math.round(us*48000.0/1000000.0);}
    static boolean clock(long us,long samples){long q=samples*1000000L/SR;return us==q||us==q-1||us==q+1;}
    static long limited(long x,long lo,long hi,long absent){return x>=lo&&x<=hi?x:absent;}
    IOException bad(int reason,long pts,long n,String message){
        failedLine="CUT_OUTPUT_AAC_CLOCK_V1 reason="+reason+" coded="+coded+" present="+present+" delay="+delay+" padding="+pad+" packets="+packets+" inputOrigin="+limited(inputOrigin,-8192,8192,-8193)+" ptsUs="+limited(pts,-2000000,125000000,-2000001)+" emitted="+emitted+" bufferSamples="+limited(n,0,6000000,-1)+" normal="+(normal?1:0)+" rawEnd="+rawEnd+" shiftedEnd="+shiftedEnd;
        return new IOException(message);
    }
    void packet(long pts)throws IOException{
        if(pts<-2000000||pts>125000000||packets>=coded/FRAME)throw bad(1,pts,0,"Persisted AAC packet clock differs.");
        if(packets==0){inputOrigin=sample(pts);if(inputOrigin!=0&&inputOrigin!=-delay)throw bad(1,pts,0,"Persisted AAC packet clock differs.");}
        if(!clock(pts,inputOrigin+packets*FRAME))throw bad(1,pts,0,"Persisted AAC packet clock differs.");
        packets++;
    }
    private long nextHold(long old,long timestampSamples,long origin,long n){
        if(old==INVALID)return INVALID;
        long r=timestampSamples-origin;
        if(r<delay||r>=coded||r%FRAME!=0||emitted!=Math.max(0,r-delay-pad)||(old!=PENDING&&r!=old)||(old==PENDING&&(r!=delay||pad>=FRAME)))return INVALID;
        long block=emitted+n+delay+pad-r;
        if(block<=0||block%FRAME!=0||block>coded-r||r+block>packets*FRAME)return INVALID;
        return r+block;
    }
    void pcm(long pts,long before,long n)throws IOException{
        if(pts<-2000000||pts>125000000||before!=emitted||n<=0||n>present-emitted||packets<1)throw bad(2,pts,n,"Decoded audio timestamps discontinuous.");
        long at=sample(pts);if(!clock(pts,at))throw bad(2,pts,n,"Decoded audio timestamps discontinuous.");
        if(emitted==0){normalOrigin=at;if(normalOrigin!=0&&normalOrigin!=delay)normal=false;}
        if(normal&&(!clock(pts,normalOrigin+emitted)||emitted+n+delay>packets*FRAME))normal=false;
        rawEnd=nextHold(rawEnd,at,0,n);shiftedEnd=nextHold(shiftedEnd,at,-delay,n);
        if(!normal&&rawEnd==INVALID&&shiftedEnd==INVALID)throw bad(2,pts,n,"Decoded audio timestamps discontinuous.");
        emitted+=n;
    }
    void finish(long actual)throws IOException{
        if(packets!=coded/FRAME||actual!=present||emitted!=present||(!normal&&rawEnd!=coded&&shiftedEnd!=coded))throw bad(3,0,0,"Persisted AAC presentation clock differs.");
    }
}
