package org.geminert6.cut;

import java.io.*;
import java.util.*;

/** Header-only proof for the narrow single AAC presentation edit allowed by
 * the native 720p30 SDR profile. No arbitrary delay correction or PCM padding. */
final class AacEditProof {
    static final long MAX_CODED=3600L*1600+8192,MAX_FILE=256L<<20,SR=48000;
    static final long MAX_TRIM=8192,MAX_PACKETS=25000;
    final long coded,present,start,padding;
    AacEditProof(long coded,long present,long start){this.coded=coded;this.present=present;this.start=start;this.padding=coded-present-start;}
    static IOException invalid(){return new IOException("Unqualified AAC edit metadata.");}
    static void require(boolean ok)throws IOException{if(!ok)throw invalid();}
    static long u32(RandomAccessFile r)throws IOException{return Integer.toUnsignedLong(r.readInt());}
    static int four(String s){return (s.charAt(0)<<24)|(s.charAt(1)<<16)|(s.charAt(2)<<8)|s.charAt(3);}
    static final class Box {final int type;final long data,end;Box(int t,long d,long e){type=t;data=d;end=e;}}
    static final class Reader implements Closeable {
        final RandomAccessFile r;final long size;int count;
        Reader(File f)throws IOException{r=new RandomAccessFile(f,"r");try{size=r.length();}catch(IOException e){r.close();throw e;}}
        public void close()throws IOException{r.close();}
        List<Box> children(long at,long end)throws IOException{
            require(at>=0&&end<=size&&at<=end);List<Box> result=new ArrayList<>();
            while(at<end){require(++count<=1024&&end-at>=8);r.seek(at);long n=u32(r);int t=r.readInt();long h=8;
                if(n==1){require(end-at>=16);n=r.readLong();h=16;}
                require(n>=h&&n<=end-at);result.add(new Box(t,at+h,at+n));at+=n;
            }return result;
        }
        List<Box> children(Box b)throws IOException{return children(b.data,b.end);}
        Box unique(List<Box> bs,String name,boolean required)throws IOException{
            Box found=null;for(Box b:bs)if(b.type==four(name)){require(found==null);found=b;}require(!required||found!=null);return found;
        }
        int version(Box b)throws IOException{require(b.end-b.data>=4);r.seek(b.data);int v=r.readInt();require(v==0||v==0x01000000);return v>>>24;}
        long[] clockBox(Box b)throws IOException{
            int v=version(b);long at=b.data+(v==0?12:20);require(b.end-at>=(v==0?8:12));r.seek(at);long scale=u32(r),duration=v==0?u32(r):r.readLong();
            require(scale>0&&duration>0);return new long[]{scale,duration};
        }
        int handler(Box b)throws IOException{require(b.end-b.data>=12);r.seek(b.data+8);return r.readInt();}
        long[] edit(Box b)throws IOException{
            int v=version(b);require(b.end-b.data==(v==0?20:28));r.seek(b.data+4);require(u32(r)==1);
            long duration=v==0?u32(r):r.readLong(),start=v==0?r.readInt():r.readLong();require(duration>0&&start>=0&&r.readShort()==1&&r.readShort()==0);return new long[]{duration,start};
        }
        long codedSamples(List<Box> mdia)throws IOException{
            List<Box> minf=children(unique(mdia,"minf",true));List<Box> stbl=children(unique(minf,"stbl",true));Box stts=unique(stbl,"stts",true),stsz=unique(stbl,"stsz",true);
            require(version(stts)==0&&stts.end-stts.data>=8);r.seek(stts.data+4);long entries=u32(r);require(entries>=1&&entries<=MAX_PACKETS&&stts.end-stts.data==8+entries*8);
            long coded=0,packets=0;for(long i=0;i<entries;i++){long n=u32(r),d=u32(r);require(n>=1&&n<=MAX_PACKETS-packets&&d>=1&&d<=MAX_CODED&&n*d<=MAX_CODED-coded);coded+=n*d;packets+=n;}
            require(version(stsz)==0&&stsz.end-stsz.data>=12);r.seek(stsz.data+4);long fixed=u32(r),sizes=u32(r);require(sizes==packets&&stsz.end-stsz.data==12+(fixed==0?sizes*4:0));return coded;
        }
    }
    static AacEditProof read(File file)throws IOException{
        try(Reader a=new Reader(file)){
            require(a.size>=16&&a.size<=MAX_FILE);List<Box> root=a.children(0,a.size);require(a.unique(root,"moof",false)==null&&a.unique(root,"mdat",true)!=null);
            List<Box> moov=a.children(a.unique(root,"moov",true));require(a.unique(moov,"mvex",false)==null);long[] movie=a.clockBox(a.unique(moov,"mvhd",true));
            AacEditProof proof=null;int videos=0,audios=0;
            for(Box track:moov)if(track.type==four("trak")){
                List<Box> bs=a.children(track),mdia=a.children(a.unique(bs,"mdia",true));int h=a.handler(a.unique(mdia,"hdlr",true));
                if(h==four("vide")){require(++videos==1);continue;}
                require(h==four("soun")&&++audios==1);long[] media=a.clockBox(a.unique(mdia,"mdhd",true));require(media[0]==SR&&media[1]<=MAX_CODED&&media[1]==a.codedSamples(mdia));
                long[] edit=a.edit(a.unique(a.children(a.unique(bs,"edts",true)),"elst",true));require(edit[0]<=movie[1]&&edit[0]<=Long.MAX_VALUE/SR);
                long scaled=edit[0]*SR;require(scaled%movie[0]==0);long present=scaled/movie[0];require(present>=1&&present<=3600L*1600+1024&&edit[1]<=media[1]&&present<=media[1]-edit[1]);
                proof=new AacEditProof(media[1],present,edit[1]);require(proof.start+proof.padding>0&&proof.start+proof.padding<=MAX_TRIM);
            }
            require(videos==1&&audios==1&&proof!=null);return proof;
        }
    }
    boolean admits(long declaredUs,long actual,long firstOffset,boolean delayPresent,int delay,boolean paddingPresent,int pad){
        long codedUs=coded*1000000L/SR,presentUs=present*1000000L/SR;
        return declaredUs>=0&&(declaredUs==codedUs||declaredUs==codedUs-1||declaredUs==codedUs+1||declaredUs==presentUs||declaredUs==presentUs-1||declaredUs==presentUs+1)
                &&actual==present&&delayPresent&&paddingPresent&&delay>=0&&pad>=0&&delay==start&&pad==padding&&(firstOffset==0||firstOffset==start);
    }
}
