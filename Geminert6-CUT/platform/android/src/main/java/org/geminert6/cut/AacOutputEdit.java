package org.geminert6.cut;
import java.io.*;import java.nio.*;import java.nio.channels.*;import java.nio.file.*;import java.nio.file.attribute.PosixFilePermissions;import java.security.*;import java.util.*;

/** Narrow rewrite of an app-generated, closed mux stage, never a user file.
 * Packet bytes and all chunk locations stay intact. */
final class AacOutputEdit {
    static final long LIMIT=256L<<20, MOOV_LIMIT=8L<<20;
    static final int SR=48000, FPS=30, MAX_BOXES=1024;
    static IOException bad(){return new IOException("Unqualified own-output MP4 edit.");}
    static void need(boolean v)throws IOException{if(!v)throw bad();}
    static int four(String s){return (s.charAt(0)<<24)|(s.charAt(1)<<16)|(s.charAt(2)<<8)|s.charAt(3);}
    static long u32(int v){return v&0xffffffffL;}
    static ByteBuffer buf(byte[] a){return ByteBuffer.wrap(a).order(ByteOrder.BIG_ENDIAN);}
    static int ver(byte[] a)throws IOException{need(a.length>=4);int f=buf(a).getInt();need(f==0||f==0x01000000);return f>>>24;}
    static long get32(byte[] a,int at)throws IOException{need(at>=0&&at+4<=a.length);return u32(buf(a).getInt(at));}
    static long get64(byte[] a,int at)throws IOException{need(at>=0&&at+8<=a.length);long n=buf(a).getLong(at);need(n>=0);return n;}
    static void set32(byte[] a,int at,long n)throws IOException{need(n>=0&&n<=0xffffffffL&&at>=0&&at+4<=a.length);buf(a).putInt(at,(int)n);}
    static void set64(byte[] a,int at,long n)throws IOException{need(n>=0&&at>=0&&at+8<=a.length);buf(a).putLong(at,n);}
    static final class Box {
        final int type;final byte[] body;
        Box(int type,byte[] body){this.type=type;this.body=body;}
        byte[] bytes()throws IOException{need(body.length<=MOOV_LIMIT-8);ByteBuffer b=ByteBuffer.allocate(body.length+8);return b.putInt(body.length+8).putInt(type).put(body).array();}
    }
    static Box box(String type,byte[] body){return new Box(four(type),body);}
    static List<Box> children(byte[] a)throws IOException{return children(a,0);}
    static List<Box> children(byte[] a,int start)throws IOException{
        need(start>=0&&start<=a.length);List<Box> out=new ArrayList<>();ByteBuffer b=buf(a);int p=start;
        while(p<a.length){need(out.size()<MAX_BOXES&&a.length-p>=8);long n=u32(b.getInt(p));int t=b.getInt(p+4);need(n>=8&&n<=a.length-p);int e=p+(int)n;out.add(new Box(t,Arrays.copyOfRange(a,p+8,e)));p=e;}
        return out;
    }
    static Box unique(List<Box> l,String t,boolean req)throws IOException{Box v=null;for(Box b:l)if(b.type==four(t)){need(v==null);v=b;}need(!req||v!=null);return v;}
    static byte[] join(List<Box> l)throws IOException{ByteArrayOutputStream o=new ByteArrayOutputStream();for(Box b:l){byte[] v=b.bytes();need((long)o.size()+v.length<=MOOV_LIMIT);o.write(v);}return o.toByteArray();}
    static byte[] clock(Box b)throws IOException{int v=ver(b.body),at=v==0?12:20;long scale=get32(b.body,at),d=v==0?get32(b.body,at+4):get64(b.body,at+4);need(scale>0&&d>0);return ByteBuffer.allocate(16).putLong(scale).putLong(d).array();}
    static long scale(Box b)throws IOException{return buf(clock(b)).getLong();}
    static long duration(Box b)throws IOException{return buf(clock(b)).getLong(8);}
    static int handler(Box b)throws IOException{need(b.body.length>=12&&ver(b.body)==0);return buf(b.body).getInt(8);}
    static Box movieTime(Box b,long samples)throws IOException{byte[] a=b.body.clone();int v=ver(a),at=v==0?12:20;set32(a,at,SR);if(v==0)set32(a,at+4,samples);else set64(a,at+4,samples);return new Box(b.type,a);}
    static Box trackTime(Box b,long samples)throws IOException{
        byte[] a=b.body.clone();need(a.length>=4);int v=buf(a).getInt()>>>24;need(v==0||v==1);int at=v==0?20:28;
        if(v==0)set32(a,at,samples);else set64(a,at,samples);return new Box(b.type,a);
    }
    static Box edit(long samples,long delay)throws IOException{need(samples>0&&samples<=5760000&&delay>=0&&delay<=8192);return box("edts",box("elst",ByteBuffer.allocate(20).putInt(0).putInt(1).putInt((int)samples).putInt((int)delay).putShort((short)1).putShort((short)0).array()).bytes());}
    static long[] readEdit(Box b)throws IOException{Box e=unique(children(b.body),"elst",true);int v=ver(e.body);need(e.body.length==(v==0?20:28)&&get32(e.body,4)==1);long d=v==0?get32(e.body,8):get64(e.body,8),m=v==0?buf(e.body).getInt(12):buf(e.body).getLong(16);int at=v==0?16:24;need(d>0&&m>=0&&buf(e.body).getInt(at)==0x00010000);return new long[]{d,m};}
    static final class Top {
        final int type; final long start,data,end;
        Top(int t,long s,long d,long e){type=t;start=s;data=d;end=e;}
    }
    static List<Top> top(RandomAccessFile r)throws IOException{
        long len=r.length();need(len>16&&len<=LIMIT);List<Top> l=new ArrayList<>();long p=0;
        while(p<len){need(l.size()<16&&len-p>=8);r.seek(p);long n=u32(r.readInt());int t=r.readInt();long h=8;if(n==1){need(len-p>=16);n=r.readLong();h=16;}
            need(n>=h&&n<=len-p);l.add(new Top(t,p,p+h,p+n));p+=n;
        }return l;
    }
    static Top findTop(List<Top> l,String t)throws IOException{Top v=null;for(Top b:l)if(b.type==four(t)){need(v==null);v=b;}need(v!=null);return v;}
    static byte[] read(RandomAccessFile r,Top t)throws IOException{long n=t.end-t.data;need(n>=0&&n<=MOOV_LIMIT);byte[] a=new byte[(int)n];r.seek(t.data);r.readFully(a);return a;}
    static final class Range {final long a,b;Range(long a,long b){this.a=a;this.b=b;}}
    static final class Table {
        final byte[] bytes;final long ticks,packets,scale;final List<Range> ranges;
        Table(byte[] b,long t,long p,long s,List<Range> r){bytes=b;ticks=t;packets=p;scale=s;ranges=r;}
    }
    static Table table(List<Box> mdia,boolean video,long frames,long samples,long delay,Top mdat)throws IOException{
        Box mdhd=unique(mdia,"mdhd",true);long sc=scale(mdhd),d=duration(mdhd);need(sc<=1000000000);
        List<Box> minf=children(unique(mdia,"minf",true).body),dinf=children(unique(minf,"dinf",true).body);Box dref=unique(dinf,"dref",true);need(ver(dref.body)==0&&get32(dref.body,4)==1);
        List<Box> refs=children(dref.body,8);need(refs.size()==1&&refs.get(0).type==four("url ")&&refs.get(0).body.length==4&&buf(refs.get(0).body).getInt()==1);
        Box stbl=unique(minf,"stbl",true);List<Box> l=children(stbl.body);
        Box stsd=unique(l,"stsd",true);need(ver(stsd.body)==0&&get32(stsd.body,4)==1);List<Box> descriptions=children(stsd.body,8);need(descriptions.size()==1);Box desc=descriptions.get(0);need(desc.type==four(video?"avc1":"mp4a")&&desc.body.length>=8&&buf(desc.body).getShort(6)==1);
        Box stts=unique(l,"stts",true);long n=get32(stts.body,4);need(ver(stts.body)==0&&n>=1&&n<=6000&&stts.body.length==8+n*8);
        long count=0,total=0;
        for(int i=0;i<n;i++){long c=get32(stts.body,8+i*8),delta=get32(stts.body,12+i*8);need(c>=1&&c<=6000-count&&delta>=1&&delta<=0xffffffffL&&c*delta<=Long.MAX_VALUE-total);
            if(video)need(delta*FPS==sc);else need(sc==SR&&delta==1024);count+=c;total+=c*delta;}
        need(total==d);
        if(video)need(count==frames&&total*FPS==frames*sc);
        else need(sc==SR&&total>=samples+delay&&total-samples<=8192);
        Box ctts=unique(l,"ctts",false);if(ctts!=null){long m=get32(ctts.body,4);need(ver(ctts.body)==0&&m>=1&&m<=6000&&ctts.body.length==8+m*8);long c=0;for(int i=0;i<m;i++){long z=get32(ctts.body,8+i*8);need(z>0&&z<=count-c&&get32(ctts.body,12+i*8)==0);c+=z;}need(c==count);}
        Box stsz=unique(l,"stsz",true);long fixed=get32(stsz.body,4);need(ver(stsz.body)==0&&get32(stsz.body,8)==count&&stsz.body.length==12+(fixed==0?count*4:0));
        long[] sizes=new long[(int)count];for(int i=0;i<count;i++){sizes[i]=fixed==0?get32(stsz.body,12+i*4):fixed;need(sizes[i]>0&&sizes[i]<=8L<<20);}
        Box stco=unique(l,"stco",false),co64=unique(l,"co64",false);need((stco==null)!=(co64==null));Box co=stco==null?co64:stco;int units=stco==null?8:4;long chunks=get32(co.body,4);need(ver(co.body)==0&&chunks>=1&&chunks<=count&&co.body.length==8+chunks*units);
        Box stsc=unique(l,"stsc",true);long rows=get32(stsc.body,4);need(ver(stsc.body)==0&&rows>=1&&rows<=chunks&&stsc.body.length==8+rows*12&&get32(stsc.body,8)==1);
        long prior=0;for(int i=0;i<rows;i++){long first=get32(stsc.body,8+i*12),per=get32(stsc.body,12+i*12);need(first>prior&&first<=chunks&&per>=1&&per<=count&&get32(stsc.body,16+i*12)==1);prior=first;}
        List<Range> ranges=new ArrayList<>();int ri=0,si=0;
        for(int c=1;c<=chunks;c++){while(ri+1<rows&&get32(stsc.body,8+(ri+1)*12)<=c)ri++;long per=get32(stsc.body,12+ri*12);need(per<=count-si);long p=units==4?get32(co.body,8+(c-1)*units):get64(co.body,8+(c-1)*units);need(p>=mdat.data&&p<mdat.end);long sum=0;
            for(int j=0;j<per;j++){need(sizes[si]<=mdat.end-p-sum);sum+=sizes[si++];}ranges.add(new Range(p,p+sum));}
        need(si==count);return new Table(stbl.body,total,count,sc,ranges);
    }
    static final class Track {
        final boolean video;final Table table;final List<Box> children;final Box oldEdit,mdia;
        Track(Box t,long frames,long samples,long delay,Top mdat)throws IOException{
            children=children(t.body);mdia=unique(children,"mdia",true);List<Box> md=children(mdia.body);int h=handler(unique(md,"hdlr",true));need(h==four("vide")||h==four("soun"));video=h==four("vide");
            unique(children,"tkhd",true);oldEdit=unique(children,"edts",false);table=table(md,video,frames,samples,delay,mdat);
        }
        Box rebuilt(long samples,long delay)throws IOException{
            List<Box> out=new ArrayList<>();for(Box b:children){
                if(b.type==four("edts"))continue;
                if(b.type==four("tkhd")){out.add(trackTime(b,samples));if(!video)out.add(edit(samples,delay));}
                else out.add(b);
            }return box("trak",join(out));
        }
    }
    static final class Movie {
        final Top moov,mdat;final List<Top> tops;final byte[] moovBytes;final List<Box> boxes;final Box mvhd;final Track video,audio;
        Movie(RandomAccessFile r,long frames,long samples,long delay)throws IOException{
            tops=top(r);Top ftyp=findTop(tops,"ftyp");need(ftyp.start==0&&ftyp.end-ftyp.data>=8);moov=findTop(tops,"moov");mdat=findTop(tops,"mdat");
            for(Top t:tops)need(t.type==four("ftyp")||t.type==four("mdat")||t.type==four("moov")||t.type==four("free")||t.type==four("skip"));
            need(moov.end-moov.start<=MOOV_LIMIT&&mdat.end>mdat.data);moovBytes=read(r,moov);boxes=children(moovBytes);mvhd=unique(boxes,"mvhd",true);need(unique(boxes,"mvex",false)==null);
            Track v=null,a=null;for(Box b:boxes)if(b.type==four("trak")){Track t=new Track(b,frames,samples,delay,mdat);if(t.video){need(v==null);v=t;}else{need(a==null);a=t;}}
            need(v!=null&&a!=null);video=v;audio=a;List<Range> ranges=new ArrayList<>();ranges.addAll(v.table.ranges);ranges.addAll(a.table.ranges);Collections.sort(ranges,Comparator.comparingLong(z->z.a));
            long end=mdat.data;for(Range z:ranges){need(z.a>=end&&z.b<=mdat.end&&z.b>z.a);end=z.b;}
        }
        void verifyOriginal(long frames)throws IOException{
            long movieScale=scale(mvhd);need(movieScale>0&&movieScale<=1000000000);
            long maxTk=0;
            for(Track t:new Track[]{video,audio}){byte[] tk=unique(t.children,"tkhd",true).body;int version=buf(tk).getInt()>>>24;need(version==0||version==1);long d=version==0?get32(tk,20):get64(tk,28);need(d>0&&d<=130*movieScale&&t.table.ticks<=130*t.table.scale&&Math.abs(d*t.table.scale-t.table.ticks*movieScale)<=t.table.scale);maxTk=Math.max(maxTk,d);}
            need(Math.abs(duration(mvhd)-maxTk)<=1);
            if(video.oldEdit!=null){long[] e=readEdit(video.oldEdit);need(e[1]==0&&e[0]<=Long.MAX_VALUE/FPS&&Math.abs(e[0]*FPS-frames*movieScale)<FPS);}
            if(audio.oldEdit!=null){long[] e=readEdit(audio.oldEdit);need(e[1]==0&&e[0]<=Long.MAX_VALUE/SR&&Math.abs(e[0]*SR-audio.table.ticks*movieScale)<SR);}
        }
        Box rebuild(long samples,long delay)throws IOException{
            List<Box> out=new ArrayList<>();int vi=0,ai=0;
            for(Box b:boxes){
                if(b.type==four("mvhd"))out.add(movieTime(b,samples));
                else if(b.type==four("trak")){int h=handler(unique(children(unique(children(b.body),"mdia",true).body),"hdlr",true));if(h==four("vide")){need(++vi==1);out.add(video.rebuilt(samples,delay));}else{need(h==four("soun")&&++ai==1);out.add(audio.rebuilt(samples,delay));}}
                else out.add(b);
            }need(vi==1&&ai==1);return box("moov",join(out));
        }
        void verifyFinal(Movie old,long samples,long delay)throws IOException{
            need(scale(mvhd)==SR&&duration(mvhd)==samples&&video.oldEdit==null&&audio.oldEdit!=null);
            long[] ed=readEdit(audio.oldEdit);need(ed[0]==samples&&ed[1]==delay);
            for(Track t:new Track[]{video,audio}){byte[] tk=unique(t.children,"tkhd",true).body;int v=buf(tk).getInt()>>>24;need(v==0||v==1);need((v==0?get32(tk,20):get64(tk,28))==samples);}
            need(Arrays.equals(video.mdia.body,old.video.mdia.body)&&Arrays.equals(audio.mdia.body,old.audio.mdia.body)&&Arrays.equals(video.table.bytes,old.video.table.bytes)&&Arrays.equals(audio.table.bytes,old.audio.table.bytes)&&video.table.ticks==old.video.table.ticks&&audio.table.ticks==old.audio.table.ticks&&mdat.start==old.mdat.start&&mdat.data==old.mdat.data&&mdat.end==old.mdat.end);
        }
    }
    static void transfer(RandomAccessFile in,OutputStream out,long start,long end)throws IOException{
        need(start>=0&&end>=start&&end<=in.length());in.seek(start);byte[] b=new byte[65536];for(long n=end-start;n>0;){int k=(int)Math.min(n,b.length);in.readFully(b,0,k);out.write(b,0,k);n-=k;}
    }
    static void zero(OutputStream out,long n)throws IOException{need(n>=0&&n<=MOOV_LIMIT);byte[] b=new byte[8192];while(n>0){int k=(int)Math.min(n,b.length);out.write(b,0,k);n-=k;}}
    static byte[] digest(RandomAccessFile r,long start,long end)throws IOException{
        try{MessageDigest md=MessageDigest.getInstance("SHA-256");r.seek(start);byte[] b=new byte[65536];for(long n=end-start;n>0;){int k=(int)Math.min(b.length,n);r.readFully(b,0,k);md.update(b,0,k);n-=k;}return md.digest();}catch(java.security.NoSuchAlgorithmException e){throw new IOException("SHA-256 unavailable",e);}
    }
    /** Only use own app-private raw output & fresh edit candidate; never edit input. */
    static void write(File raw,File candidate,long frames,long samples,long delay)throws IOException{write(raw,candidate,frames,samples,delay,-1);}
    static void write(File raw,File candidate,long frames,long samples,long delay,long coded)throws IOException{
        need(Files.isRegularFile(raw.toPath(),LinkOption.NOFOLLOW_LINKS)&&frames>=1&&frames<=3600&&samples==frames*1600&&delay>=1&&delay<=8192&&!Files.exists(candidate.toPath(),LinkOption.NOFOLLOW_LINKS)&&!raw.getCanonicalFile().equals(candidate.getCanonicalFile()));
        boolean owned=false,ok=false;try(RandomAccessFile in=new RandomAccessFile(raw,"r")){
            Movie old=new Movie(in,frames,samples,delay);old.verifyOriginal(frames);need(coded==-1||old.audio.table.ticks==coded);Box rebuilt=old.rebuild(samples,delay);byte[] replacement=rebuilt.bytes();need(in.length()+replacement.length<=LIMIT);
            byte[] before=digest(in,old.mdat.start,old.mdat.end);
            try(FileChannel channel=FileChannel.open(candidate.toPath(),EnumSet.of(StandardOpenOption.CREATE_NEW,StandardOpenOption.WRITE),PosixFilePermissions.asFileAttribute(PosixFilePermissions.fromString("rw-------")))){
                owned=true;OutputStream out=Channels.newOutputStream(channel);transfer(in,out,0,old.moov.start);DataOutputStream d=new DataOutputStream(out);long size=old.moov.end-old.moov.start;
                if(old.moov.data-old.moov.start==8){d.writeInt((int)size);d.writeInt(four("free"));}else{need(old.moov.data-old.moov.start==16);d.writeInt(1);d.writeInt(four("free"));d.writeLong(size);}
                zero(out,old.moov.end-old.moov.data);transfer(in,out,old.moov.end,in.length());out.write(replacement);out.flush();channel.force(true);
            }
            try(RandomAccessFile verify=new RandomAccessFile(candidate,"r")){
                Movie fin=new Movie(verify,frames,samples,delay);fin.verifyFinal(old,samples,delay);need(fin.moov.start==in.length()&&Arrays.equals(before,digest(verify,fin.mdat.start,fin.mdat.end))&&Arrays.equals(before,digest(in,old.mdat.start,old.mdat.end)));
            }ok=true;
        }finally{if(owned&&!ok)candidate.delete();}
    }
    private AacOutputEdit(){}
}
