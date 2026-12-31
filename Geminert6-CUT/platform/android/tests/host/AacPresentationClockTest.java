package org.geminert6.cut;
import java.io.IOException;
public final class AacPresentationClockTest {
 static final long C=191488,N=188800,D=2048,P=640;
 static long us(long s){return s*1000000L/48000;}
 static AacPresentationClock start(long origin)throws IOException{AacPresentationClock c=new AacPresentationClock(new AacEditProof(C,N,D));for(long i=0;i<C;i+=1024)c.packet(us(origin+i));return c;}
 static void hold(long inputOrigin,long outputOrigin)throws IOException{
  AacPresentationClock c=start(inputOrigin);long e=0;
  for(long r=D;r<C;r+=1024){long n=r==D?1024-P:1024;c.pcm(us(r+outputOrigin),e,n);e+=n;}
  c.finish(e);
 }
 static void continuous(long origin)throws IOException{
  AacPresentationClock c=start(0);long e=0;while(e<N){long n=Math.min(1024,N-e);c.pcm(us(origin+e),e,n);e+=n;}c.finish(e);
 }
 interface Act{void run()throws IOException;}
 static void reject(Act a)throws IOException{try{a.run();throw new AssertionError("invalid clock accepted");}catch(IOException expected){}}
 public static void main(String[] args)throws Exception{
  hold(0,0);hold(-D,-D);hold(0,-D);continuous(0);continuous(D);
  reject(()->{AacPresentationClock c=start(0);c.pcm(us(D),0,383);c.pcm(us(D+1024),383,1024);});
  reject(()->{AacPresentationClock c=start(0);c.pcm(us(D),0,384);c.pcm(us(D+2048),384,1024);});
  reject(()->{AacPresentationClock c=start(0);c.pcm(us(D),0,384);c.pcm(us(D),384,1024);});
  reject(()->{AacPresentationClock c=new AacPresentationClock(new AacEditProof(C,N,D));c.packet(us(-1600));});
  reject(()->{AacPresentationClock c=new AacPresentationClock(new AacEditProof(C,N,D));c.packet(0);c.packet(us(2048));});
  reject(()->start(0).finish(N-1));
  System.out.println("Persisted AAC presentation clock model passed.");
 }
}
