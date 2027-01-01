package org.geminert6.cut;

import android.content.Context;
import android.media.MediaCodec;
import android.media.MediaCodecInfo;
import android.media.MediaCodecList;
import android.media.MediaExtractor;
import android.media.MediaFormat;
import android.media.MediaMuxer;
import android.system.Os;
import android.system.StructStat;
import cutnative.HighPairProject;
import cutnative.HighPairStage;
import org.json.JSONArray;
import org.json.JSONObject;

import java.io.*;
import java.nio.ByteBuffer;
import java.nio.file.Files;
import java.security.MessageDigest;
import java.util.Arrays;
import java.util.Collections;
import java.util.concurrent.atomic.AtomicBoolean;

/** Private paired V2 engine, enabled only in its separate qualification builds
 * or the explicitly opted-in nonproduction Color Pilot. The same bounded
 * API34 x86_64 named software guard applies; ordinary and hardware paths remain separate. */
final class HighPairNative {
    static final int W=1280,H=720,FPS=30;
    static final long LIMIT=96L<<20, MAX=96, RESERVE=384L<<20;
    private HighPairNative(){}
    static IOException bad(){return new IOException("Paired V2 source, native proof or revision does not match.");}
    static void need(boolean v)throws IOException{if(!v)throw bad();}
    private static HighProfileClock.Rate rate()throws IOException{return new HighProfileClock.Rate(FPS,1);}
    private static void guard(Context c,AtomicBoolean stop)throws Exception{
        need(HighProfileQaBuild.PAIRED_AV_QA||HighProfileQaBuild.COLOR_PILOT);
        HighProfileCodecs.requireSoftwareGuest(W,H,rate());
        HighProfileCodecs.checkJob(c,stop,RESERVE,0,LIMIT);
    }
    static String hash(File f,AtomicBoolean stop)throws Exception{
        if(f.length()<1||f.length()>LIMIT)throw bad();
        return HighProfilePendingReceipt.digest(new FileInputStream(f),f.length(),stop);
    }
    private static String hex(byte[] bytes){StringBuilder s=new StringBuilder(bytes.length*2);for(byte b:bytes)s.append(Character.forDigit((b&255)>>>4,16)).append(Character.forDigit(b&15,16));return s.toString();}
    static void stillNamesFile(HighProfileVideoRenderer.OwnedFd opened,File f)throws Exception{
        StructStat now=Os.lstat(f.getPath());need(now.st_dev==opened.initial.st_dev&&now.st_ino==opened.initial.st_ino);
        opened.unchanged();
    }
    private static MediaExtractor extractor(HighProfileVideoRenderer.OwnedFd opened)throws Exception{
        MediaExtractor ex=new MediaExtractor();try{ex.setDataSource(opened.fd);return ex;}catch(Exception e){ex.release();throw e;}
    }
    private static String aacName(boolean encoder,MediaFormat f)throws Exception{
        String[] allow=encoder?new String[]{"c2.android.aac.encoder","OMX.google.aac.encoder"}:new String[]{"c2.android.aac.decoder","OMX.google.aac.decoder"};
        MediaCodecInfo[] codecs=new MediaCodecList(MediaCodecList.REGULAR_CODECS).getCodecInfos();
        for(String name:allow)for(MediaCodecInfo info:codecs){
            if(!name.equals(info.getName())||info.isAlias()||info.isEncoder()!=encoder||!info.isSoftwareOnly()||info.isHardwareAccelerated())continue;
            MediaCodecInfo.CodecCapabilities capabilities=info.getCapabilitiesForType("audio/mp4a-latm");
            if(capabilities.isFeatureRequired(MediaCodecInfo.CodecCapabilities.FEATURE_SecurePlayback)||!capabilities.isFormatSupported(f))continue;
            return name;
        }
        throw new IOException("No qualified named software AAC codec on the QA emulator.");
    }
    private static MediaFormat audioFormat(HighProfileVideoRenderer.OwnedFd file)throws Exception{
        MediaExtractor ex=extractor(file);try{need(ex.getTrackCount()==2&&ex.getDrmInitData()==null);MediaFormat f=ex.getTrackFormat(1);HighPairFormat.requireStereoLc(f);return f;}finally{ex.release();}
    }
    // Only the private instrumentation's fresh final-output readback uses this.
    static String reopenedSoftwareDecoderForQa(HighProfileVideoRenderer.OwnedFd output)throws Exception{
        need(HighProfileQaBuild.PAIRED_AV_QA);
        return aacName(false,audioFormat(output));
    }
    private static void prefix(MessageDigest d,long a,long b,int c){d.update(ByteBuffer.allocate(20).putLong(a).putLong(b).putInt(c).array());}
    // Seal exact AVC codec headers and every access unit's bytes, sync flag and
    // verified ordinal. For display timestamps, Android/MP4 may round by 1 us.
    // Full native decode of source, derivative and final is independently required.
    private static final class VProof{
        final long frames;final String packets;
        VProof(long frames,String packets){this.frames=frames;this.packets=packets;}
        void matches(VProof o)throws IOException{need(frames==o.frames&&packets.equals(o.packets));}
    }
    private static VProof videoPackets(HighProfileVideoRenderer.OwnedFd opened,boolean expectPair,
            HighProfileVideoRenderer.OwnedFd copy,AtomicBoolean stop)throws Exception{
        MediaExtractor e=extractor(opened);MediaMuxer mux=null;boolean started=false;int track=-1;
        try{
            need(e.getDrmInitData()==null&&e.getTrackCount()==(expectPair?2:1));
            if(expectPair)HighPairFormat.requireStereoLc(e.getTrackFormat(1));
            MediaFormat v=e.getTrackFormat(0);
            HighProfileClock.Rate r=rate();HighProfileCodecs.requireVideoOnlyTrack(new MediaFormat[]{v},W,H,r);
            need(v.containsKey(MediaFormat.KEY_FRAME_RATE)&&v.getNumber(MediaFormat.KEY_FRAME_RATE).doubleValue()==FPS&&v.containsKey(MediaFormat.KEY_DURATION));
            long frames=r.ordinal(v.getLong(MediaFormat.KEY_DURATION));need(frames>0&&frames<=MAX);
            MessageDigest d=MessageDigest.getInstance("SHA-256");
            for(int k=0;k<=1;k++){String key="csd-"+k;ByteBuffer b=v.containsKey(key)?v.getByteBuffer(key):null;
                need(b!=null&&b.remaining()>0&&b.remaining()<=64*1024);prefix(d,k,b.remaining(),0);d.update(b.duplicate());}
            if(copy!=null){mux=new MediaMuxer(copy.fd,MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4);track=mux.addTrack(v);mux.start();started=true;}
            e.selectTrack(0);long sum=0;
            ByteBuffer buf=ByteBuffer.allocateDirect(1<<20);MediaCodec.BufferInfo info=new MediaCodec.BufferInfo();
            for(long i=0;i<frames;i++){
                NativeMedia.check(stop);long n=e.getSampleSize();int flags=e.getSampleFlags();long pts=e.getSampleTime();
                need(n>0&&n<=8L<<20&&n<=LIMIT-sum&&e.getSampleTrackIndex()==0&&(flags&~MediaExtractor.SAMPLE_FLAG_SYNC)==0
                        &&(i!=0||(flags&MediaExtractor.SAMPLE_FLAG_SYNC)!=0)&&r.ordinal(pts)==i);
                if(n>buf.capacity())buf=ByteBuffer.allocateDirect((int)n);buf.clear();need(e.readSampleData(buf,0)==(int)n);
                buf.position(0);buf.limit((int)n);prefix(d,i,n,flags);d.update(buf.duplicate());
                if(mux!=null){info.set(0,(int)n,pts,(flags&MediaExtractor.SAMPLE_FLAG_SYNC)!=0?MediaCodec.BUFFER_FLAG_KEY_FRAME:0);mux.writeSampleData(track,buf,info);}
                sum+=n;e.advance();
            }
            need(e.getSampleSize()==-1);
            if(mux!=null){mux.stop();started=false;Os.fsync(copy.fd);}
            return new VProof(frames,hex(d.digest()));
        }finally{if(mux!=null){try{if(started)mux.stop();}finally{mux.release();}}e.release();}
    }
    private static StructStat at(File f)throws Exception{return Os.lstat(f.getPath());}
    private static void namedSame(File f,StructStat s)throws Exception{
        StructStat a=at(f);need(a.st_dev==s.st_dev&&a.st_ino==s.st_ino&&a.st_nlink==1&&a.st_uid==android.os.Process.myUid()&&(a.st_mode&0077)==0);
    }
    // 'stage' is uncommitted and exclusively generated by the matching Go store.
    // Caller supplies the digest from the authorized copy, never a path from media.
    static HighPairProject importStage(Context c,HighPairStage stage,String copySHA,AtomicBoolean stop)throws Exception{
        boolean ok=false;
        try{
            guard(c,stop);File root=c.getNoBackupFilesDir().getCanonicalFile(),src=new File(stage.originalPath()),video=new File(stage.videoPath()),pcm=new File(stage.pcmPath());
            long frames,samples;String vSha,pcmSha;
            try(HighProfileVideoRenderer.OwnedFd original=HighProfileVideoRenderer.OwnedFd.open(root,src,false)){
                need(src.length()<=LIMIT&&copySHA.equals(hash(src,stop)));VProof initial;
                try(HighProfileVideoRenderer.OwnedFd dest=HighProfileVideoRenderer.OwnedFd.open(root,video,true)){
                    initial=videoPackets(original,true,dest,stop);
                }
                frames=initial.frames;samples=frames*1600;
                String vd=HighProfileCodecs.softwareOnlyCandidates(W,H,rate(),false,0).get(0).name;
                HighProfileVideoRenderer.provePairedSoftwareVideoMember(c,src,frames,vd,stop);
                try(HighProfileVideoRenderer.OwnedFd derivative=HighProfileVideoRenderer.OwnedFd.open(root,video,false)){
                    initial.matches(videoPackets(derivative,false,null,stop));
                    HighProfileVideoRenderer.ProposedSource p=HighProfileVideoRenderer.inspectAuthorized(c,video,stop);need(p.frames==frames&&p.width==W&&p.height==H&&p.rate.num==FPS);
                    HighProfileVideoRenderer.proveSoftwareOnlySourceForQualification(c,video,p,vd,stop);
                    vSha=hash(video,stop);stillNamesFile(derivative,video);
                }
                MediaFormat f=audioFormat(original);String ad=aacName(false,f);
                boolean dp=f.containsKey(MediaFormat.KEY_ENCODER_DELAY),pp=f.containsKey(MediaFormat.KEY_ENCODER_PADDING);
                long duration=f.containsKey(MediaFormat.KEY_DURATION)?f.getLong(MediaFormat.KEY_DURATION):-1;
                AacEditProof edit=AacEditProof.read(src);
                // Narrow source gate: only explicit single edit and exact declared
                // priming/padding supported, no inferred silent prefix or cropping.
                need(edit.present==samples);
                try(HighProfileVideoRenderer.OwnedFd out=HighProfileVideoRenderer.OwnedFd.open(root,pcm,true)){
                    NativeMedia.Counts counts=NativeMedia.audio(src,1,pcm,stop,null,ad);
                    namedSame(pcm,out.initial);
                    need(counts.channels==2&&counts.samples==samples&&pcm.length()==samples*4&&edit.admits(duration,counts.samples,counts.audioOffset,dp,NativeMedia.field(f,MediaFormat.KEY_ENCODER_DELAY,-1),pp,NativeMedia.field(f,MediaFormat.KEY_ENCODER_PADDING,-1)));
                }
                try(HighProfileVideoRenderer.OwnedFd checked=HighProfileVideoRenderer.OwnedFd.open(root,pcm,false)){
                    pcmSha=hash(pcm,stop);stillNamesFile(checked,pcm);
                }
                stillNamesFile(original,src);need(copySHA.equals(hash(src,stop)));
            }
            guard(c,stop);
            HighPairProject project=stage.commit(frames,samples,copySHA,vSha,pcmSha);ok=true;return project;
        }finally{if(!ok)stage.discard();}
    }
    static final class Output{
        final File file;final String sha,revision;final long frames,samples;
        Output(File f,String h,String r,long count,long n){file=f;sha=h;revision=r;frames=count;samples=n;}
    }
    // Private instrumented QA result. Caller must validate revision again before
    // any future user-facing publication; nothing here grants a SAF destination.
    static Output render(Context c,HighPairProject project,String expected,AtomicBoolean stop)throws Exception{
        return renderPrivate(c,project,expected,stop,null);
    }
    static Output renderLookFixtureForQa(Context c,HighPairProject project,String expected,AtomicBoolean stop,
            HighProfileVideoRenderer.SoftwareQaFrameLook look)throws Exception {
        need((HighProfileQaBuild.PAIRED_LOOK_QA||HighProfileQaBuild.COLOR_PILOT) && look!=null);
        return renderPrivate(c,project,expected,stop,look);
    }
    private static Output renderPrivate(Context c,HighPairProject project,String expected,AtomicBoolean stop,
            HighProfileVideoRenderer.SoftwareQaFrameLook look)throws Exception{
        guard(c,stop);File root=c.getNoBackupFilesDir().getCanonicalFile();
        JSONObject st=new JSONObject(project.state()),paths=new JSONObject(project.files(expected));need(expected.equals(st.getString("revision")));
        File video=new File(paths.getString("Video")),pcm=new File(paths.getString("PCM"));
        String vd=HighProfileCodecs.softwareOnlyCandidates(W,H,rate(),false,0).get(0).name,
               ve=HighProfileCodecs.softwareOnlyCandidates(W,H,rate(),true,8_000_000).get(0).name;
        String ae=aacName(true,NativeMedia.audioOutput());File dir=Files.createTempDirectory(root.toPath(),"cut-pair-private-").toFile(),rv=null;
        File output=new File(dir,"result.mp4"),aud=new File(dir,"encoded-audio.mp4"),raw=new File(dir,"raw-mux.mp4"),ref=new File(dir,"expected.pcm"),decoded=new File(dir,"decoded.pcm");
        boolean keep=false;
        try{
            Os.chmod(dir.getPath(),0700);
            long all=st.getLong("frames"),first=st.getLong("first"),end=st.getLong("end"),frames=st.getLong("outputFrames"),samples=st.getLong("outputSamples");
            need(all>=1&&all<=MAX&&first>=0&&first<end&&end<=all&&frames==end-first&&samples==frames*1600
                    &&st.getLong("firstSample")==first*1600&&st.getLong("endSample")==end*1600);
            if(look!=null)need((HighProfileQaBuild.PAIRED_LOOK_QA||HighProfileQaBuild.COLOR_PILOT)&&all==96&&first==8&&end==48&&frames==40&&samples==64000);
            String ad;
            try(HighProfileVideoRenderer.OwnedFd original=HighProfileVideoRenderer.OwnedFd.open(root,new File(paths.getString("Original")),false);
                HighProfileVideoRenderer.OwnedFd lease=HighProfileVideoRenderer.OwnedFd.open(root,pcm,false)){
                ad=aacName(false,audioFormat(original));
                rv=look==null?HighProfileVideoRenderer.renderSoftwareOnlyForQualification(c,video,W,H,rate(),all,first,end,8_000_000,16L<<20,vd,ve,stop):
                        HighProfileVideoRenderer.renderCurveFixtureForQa(c,video,vd,ve,stop,look);
                JSONObject segment=new JSONObject().put("outputEndSample",samples).put("originalAudio",new JSONObject().put("assetId","paired").put("gainMilliDb",0).put("sourceStartSample",first*1600).put("outputStartSample",0).put("outputEndSample",samples));
                JSONObject meta=new JSONObject().put("audioChannels",2);
                long[] audioPlan=NativeMedia.encodeAudio(new JSONArray().put(segment),samples,Collections.singletonMap("paired",new NativeMedia.Original(null,pcm,meta)),aud,ref,stop,label->{},null,null,ae,ad);
                // Independently compare exact planned PCM bytes against the stored
                // source range before lossy AAC verification. Never search for lag.
                exactSlice(pcm,ref,first*1600,samples,stop);stillNamesFile(lease,pcm);
                guard(c,stop);NativeMedia.combine(rv,aud,raw,stop);AacOutputEdit.write(raw,output,frames,samples,audioPlan[0],audioPlan[1]);
                Os.chmod(output.getPath(),0600);
                try(HighProfileVideoRenderer.OwnedFd f=HighProfileVideoRenderer.OwnedFd.open(root,output,false);
                    HighProfileVideoRenderer.OwnedFd rendered=HighProfileVideoRenderer.OwnedFd.open(root,rv,false)){
                    need(f.initial.st_size<=16L<<20);videoPackets(rendered,false,null,stop).matches(videoPackets(f,true,null,stop));
                    HighProfileVideoRenderer.provePairedSoftwareVideoMember(c,output,frames,vd,stop);
                    AacEditProof edit=AacEditProof.read(output);
                    need(edit.coded==audioPlan[1]&&edit.start==audioPlan[0]&&edit.present==samples);
                    MediaFormat af=audioFormat(f);need(ad.equals(aacName(false,af)));
                    boolean hasDelay=af.containsKey(MediaFormat.KEY_ENCODER_DELAY),hasPad=af.containsKey(MediaFormat.KEY_ENCODER_PADDING);
                    int delay=NativeMedia.field(af,MediaFormat.KEY_ENCODER_DELAY,-1),pad=NativeMedia.field(af,MediaFormat.KEY_ENCODER_PADDING,-1);
                    long duration=af.containsKey(MediaFormat.KEY_DURATION)?af.getLong(MediaFormat.KEY_DURATION):-1;
                    need(edit.admits(duration,samples,0,hasDelay,delay,hasPad,pad));
                    NativeMedia.Counts n=NativeMedia.audio(output,1,decoded,stop,new AacPresentationClock(edit),ad);
                    need(n.channels==2&&n.samples==samples&&decoded.length()==samples*4&&ref.length()==samples*4&&edit.admits(duration,n.samples,n.audioOffset,hasDelay,delay,hasPad,pad));
                    NativeMedia.sameAudio(ref,decoded,stop);
                    stillNamesFile(f,output);stillNamesFile(rendered,rv);
                }
                stillNamesFile(original,new File(paths.getString("Original")));
            }
            String digest=hash(output,stop);guard(c,stop);project.files(expected);
            need(expected.equals(new JSONObject(project.state()).getString("revision")));
            Output verified=new Output(output,digest,expected,frames,samples);keep=true;return verified;
        }finally{
            if(rv!=null)Files.deleteIfExists(rv.toPath());
            for(File f:new File[]{aud,raw,ref,decoded})Files.deleteIfExists(f.toPath());
            if(!keep){Files.deleteIfExists(output.toPath());Files.deleteIfExists(dir.toPath());}
        }
    }
    static void exactSlice(File original,File expected,long start,long count,AtomicBoolean stop)throws Exception{
        need(start>=0&&count>0&&count<=MAX*1600&&start<=MAX*1600-count&&expected.length()==count*4);
        try(RandomAccessFile a=new RandomAccessFile(original,"r");DataInputStream b=new DataInputStream(new FileInputStream(expected))){
            need(a.length()>=(start+count)*4);a.seek(start*4);byte[] x=new byte[8192],y=new byte[8192];
            for(long rem=count*4;rem>0;){NativeMedia.check(stop);int n=(int)Math.min(rem,x.length);a.readFully(x,0,n);b.readFully(y,0,n);for(int k=0;k<n;k++)need(x[k]==y[k]);rem-=n;}need(b.read()==-1);
        }
    }
}
