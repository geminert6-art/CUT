package org.geminert6.cut;

import android.media.*;
import android.graphics.ImageFormat;
import android.graphics.Rect;
import android.os.SystemClock;
import org.json.*;
import java.io.*;
import java.nio.*;
import java.util.*;
import java.util.concurrent.atomic.AtomicBoolean;

/** Offline, deliberately bounded native 720p30 SDR renderer. No network,
 * FFmpeg, native shell commands or compressed source packets in exports. */
final class NativeMedia {
    static final int W=1280,H=720,FPS=30,SR=48000,MAX_FRAMES=3600;
    static final long MAX_FILE=256L<<20;
    interface Work { void tick(String status); }
    enum Phase {PROOF_REPROBE,ADMIT,OUTPUT_STAGE,PLAN,VIDEO_ENCODER_INIT,VIDEO_FRAMES,VIDEO_EOS,AUDIO_CALIBRATION,AUDIO_ENCODER_INIT,AUDIO_PCM,AUDIO_EOS,MUX,AAC_PRESENTATION_EDIT,OUTPUT_PROFILE,VIDEO_VERIFY,AUDIO_DECODE,AUDIO_CLOCK,PCM_VERIFY,OUTPUT_SYNC,REVISION_VERIFY,PORTABLE_PACK,PORTABLE_IMPORT,PORTABLE_VERIFY,ACTIVITY_LAUNCH}
    interface PhaseTrace {void enter(Phase phase);}
    static void enter(PhaseTrace trace,Phase phase){if(trace!=null)trace.enter(phase);}
    interface Frame { void accept(long index,Image image) throws Exception; }
    static class Cancelled extends IOException { Cancelled(){super("Cancelled");} }
    static void check(AtomicBoolean stop)throws IOException {if(stop.get()||Thread.currentThread().isInterrupted())throw new Cancelled();}
    static IOException fail(String s){return new IOException(s);}
    static long us(long count,long rate){return count*1_000_000L/rate;}
    static boolean clock(long ts,long count,long rate){return Math.abs(ts-us(count,rate))<=1;}
    static int field(MediaFormat f,String key,int def){return f.containsKey(key)?f.getInteger(key):def;}
    static void checkVideo(MediaFormat f) throws IOException {
        if(!"video/avc".equals(f.getString(MediaFormat.KEY_MIME))||field(f,MediaFormat.KEY_WIDTH,0)!=W||field(f,MediaFormat.KEY_HEIGHT,0)!=H
                ||field(f,MediaFormat.KEY_ROTATION,0)!=0||field(f,"sar-width",1)<1||field(f,"sar-width",1)!=field(f,"sar-height",1)
                ||field(f,MediaFormat.KEY_COLOR_STANDARD,-1)!=MediaFormat.COLOR_STANDARD_BT709
                ||field(f,MediaFormat.KEY_COLOR_TRANSFER,-1)!=MediaFormat.COLOR_TRANSFER_SDR_VIDEO
                ||field(f,MediaFormat.KEY_COLOR_RANGE,-1)!=MediaFormat.COLOR_RANGE_LIMITED)
            throw fail("Import requires unrotated 1280 × 720 H.264 SDR Rec.709 limited-range video at 30 fps. Other profiles need conversion.");
    }
    static void checkAudio(MediaFormat f)throws IOException {
        int channels=field(f,MediaFormat.KEY_CHANNEL_COUNT,0);
        if(!"audio/mp4a-latm".equals(f.getString(MediaFormat.KEY_MIME))||field(f,MediaFormat.KEY_SAMPLE_RATE,0)!=SR||(channels!=1&&channels!=2))throw fail("Original audio needs mono or stereo AAC, 48 kHz.");
    }
    static MediaExtractor open(File f)throws IOException {
        if(!f.isFile()||f.length()<1||f.length()>MAX_FILE)throw fail("Missing or oversized private media.");
        MediaExtractor ex=new MediaExtractor();
        try {ex.setDataSource(f.getAbsolutePath());return ex;}catch(Exception e){ex.release();throw e;}
    }
    static final class Counts {long frames, samples, audioOffset; int channels;}
    interface BufferConsumer { void format(MediaFormat format)throws Exception; void output(MediaCodec codec,int index,MediaCodec.BufferInfo info)throws Exception; }

    // Full-buffer MediaCodec loop with input bounds, progress deadline and
    // independently checked decoded output. Only local qualified track chosen.
    static void decode(MediaExtractor ex,int track,boolean video,AtomicBoolean stop,BufferConsumer consumer)throws Exception {
        decode(ex,track,video,stop,consumer,null);
    }
    static void decode(MediaExtractor ex,int track,boolean video,AtomicBoolean stop,BufferConsumer consumer,AacPresentationClock gate)throws Exception {
        decode(ex,track,video,stop,consumer,gate,null);
    }
    // Separate paired QA callers pin a specific decoder and reject substitution.
    static void decode(MediaExtractor ex,int track,boolean video,AtomicBoolean stop,BufferConsumer consumer,AacPresentationClock gate,String pinnedDecoder)throws Exception {
        MediaCodec codec=null;boolean started=false;
        try {
            MediaFormat f=ex.getTrackFormat(track);
            if(video) f.setInteger(MediaFormat.KEY_COLOR_FORMAT,MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Flexible);
            else f.setInteger(MediaFormat.KEY_PCM_ENCODING,AudioFormat.ENCODING_PCM_16BIT);
            codec=pinnedDecoder==null?MediaCodec.createDecoderByType(f.getString(MediaFormat.KEY_MIME)):MediaCodec.createByCodecName(pinnedDecoder);
            if(pinnedDecoder!=null&&!pinnedDecoder.equals(codec.getName()))throw fail("Selected audio decoder differs.");
            ex.selectTrack(track);codec.configure(f,null,null,0);codec.start();started=true;
            boolean inputDone=false, outputDone=false; long last=SystemClock.elapsedRealtime(), packets=0;
            MediaCodec.BufferInfo info=new MediaCodec.BufferInfo();
            while(!outputDone){
                check(stop);boolean progress=false;
                if(!inputDone){int i=codec.dequeueInputBuffer(10_000);if(i>=0){ByteBuffer b=codec.getInputBuffer(i);if(b==null)throw fail("Decoder buffer unavailable.");b.clear();long n=ex.getSampleSize();
                    if(n<0){codec.queueInputBuffer(i,0,0,0,MediaCodec.BUFFER_FLAG_END_OF_STREAM);inputDone=true;}
                    else{if(n<1||n>b.capacity()||n>8L<<20||(ex.getSampleFlags()&(MediaExtractor.SAMPLE_FLAG_ENCRYPTED|MediaExtractor.SAMPLE_FLAG_PARTIAL_FRAME))!=0)throw fail("Encrypted, partial or oversized media sample.");
                        int got=ex.readSampleData(b,0);if(got!=n)throw fail("Truncated media sample.");
                        long pts=ex.getSampleTime();if(pts<-2_000_000L||pts>125_000_000L)throw fail("Unqualified presentation range.");
                        if(gate!=null)gate.packet(pts);codec.queueInputBuffer(i,0,got,pts,0);ex.advance();if(++packets>(video?MAX_FRAMES+2:125L*SR/256))throw fail("Media packet limit.");
                    } progress=true;
                }}
                int index=codec.dequeueOutputBuffer(info,10_000);
                if(index==MediaCodec.INFO_OUTPUT_FORMAT_CHANGED){consumer.format(codec.getOutputFormat());progress=true;}
                else if(index>=0){try{if((info.flags&MediaCodec.BUFFER_FLAG_CODEC_CONFIG)==0&&info.size>0)consumer.output(codec,index,info);outputDone=(info.flags&MediaCodec.BUFFER_FLAG_END_OF_STREAM)!=0;}finally{codec.releaseOutputBuffer(index,false);}progress=true;}
                if(progress)last=SystemClock.elapsedRealtime();else if(SystemClock.elapsedRealtime()-last>30_000)throw fail("Native decoder stalled.");
            }
        }finally{if(codec!=null){try{if(started)codec.stop();}catch(Exception ignored){}codec.release();}}
    }
    static long video(File file, boolean sourceProfile, AtomicBoolean stop, Frame frame)throws Exception {
        MediaExtractor ex=open(file);
        try{
            MediaFormat f=ex.getTrackFormat(0);checkVideo(f);
            final long[] frames={0};
            decode(ex,0,true,stop,new BufferConsumer(){
                public void format(MediaFormat out)throws Exception{
                    if(field(out,MediaFormat.KEY_WIDTH,0)<W||field(out,MediaFormat.KEY_HEIGHT,0)<H)throw fail("Decoded dimensions differ.");
                }
                public void output(MediaCodec c,int i,MediaCodec.BufferInfo info)throws Exception{
                    long n=frames[0];if(n>=MAX_FRAMES||!clock(info.presentationTimeUs,n,FPS))throw fail("Decoded video is not on the zero-origin 30 fps presentation grid.");
                    try(Image im=c.getOutputImage(i)){
                        if(im==null||im.getFormat()!=ImageFormat.YUV_420_888||im.getPlanes().length!=3||!new Rect(0,0,W,H).equals(im.getCropRect()))throw fail("Decoder cannot deliver qualified 8-bit YUV frames.");
                        if(frame!=null)frame.accept(n,im);
                    }
                    frames[0]++;
                }
            });
            if(frames[0]<1)throw fail("No decoded frames.");
            long duration=f.containsKey(MediaFormat.KEY_DURATION)?f.getLong(MediaFormat.KEY_DURATION):-1;
            if(sourceProfile&&!clock(duration,frames[0],FPS))throw fail("Decoded duration does not match the source clock.");
            return frames[0];
        }finally{ex.release();}
    }
    // AAC output PCM is inspected as actual signed little-endian samples.
    // Verify a continuous decoded sample clock; no metadata guess of duration.
    static Counts audio(File file,int track,File pcm,AtomicBoolean stop)throws Exception{return audio(file,track,pcm,stop,null);}
    static Counts audio(File file,int track,File pcm,AtomicBoolean stop,AacPresentationClock gate)throws Exception{
        return audio(file,track,pcm,stop,gate,null);
    }
    static Counts audio(File file,int track,File pcm,AtomicBoolean stop,AacPresentationClock gate,String pinnedDecoder)throws Exception{
        MediaExtractor ex=open(file);Counts count=new Counts();
        try(FileOutputStream out=pcm==null?null:new FileOutputStream(pcm)){
            checkAudio(ex.getTrackFormat(track));
            count.channels=field(ex.getTrackFormat(track),MediaFormat.KEY_CHANNEL_COUNT,0);
            if(gate!=null){MediaFormat f=ex.getTrackFormat(track);long duration=f.containsKey(MediaFormat.KEY_DURATION)?f.getLong(MediaFormat.KEY_DURATION):-1;
                if(count.channels!=2||field(f,MediaFormat.KEY_ENCODER_DELAY,-1)!=gate.delay||field(f,MediaFormat.KEY_ENCODER_PADDING,-1)!=gate.pad||(!clock(duration,gate.coded,SR)&&!clock(duration,gate.present,SR)))throw fail("Persisted AAC presentation clock differs.");}
            decode(ex,track,false,stop,new BufferConsumer(){
                boolean formatSeen=false;
                public void format(MediaFormat f)throws Exception{
                    if(field(f,MediaFormat.KEY_SAMPLE_RATE,0)!=SR||field(f,MediaFormat.KEY_CHANNEL_COUNT,0)!=count.channels||field(f,MediaFormat.KEY_PCM_ENCODING,AudioFormat.ENCODING_PCM_16BIT)!=AudioFormat.ENCODING_PCM_16BIT)throw fail("Decoder delivered an unsupported PCM format.");
                    formatSeen=true;
                }
                public void output(MediaCodec c,int i,MediaCodec.BufferInfo info)throws Exception{
                    if(!formatSeen||info.size%(count.channels*2)!=0)throw fail("Invalid PCM buffer.");
                    if(gate!=null){gate.pcm(info.presentationTimeUs,count.samples,info.size/(count.channels*2));}else{
                    if(count.samples==0){
                        long start=info.presentationTimeUs*SR;
                        count.audioOffset=Math.round(start/1_000_000.0);
                        if(!clock(info.presentationTimeUs,count.audioOffset,SR))throw fail("Audio start not sample-aligned.");
                    }
                    if(!clock(info.presentationTimeUs,count.audioOffset+count.samples,SR))throw fail("Decoded audio timestamps discontinuous.");}
                    count.samples+=info.size/(count.channels*2);
                    if(count.samples>MAX_FRAMES*1600L+1024)throw fail("Decoded audio exceeds 120 s profile.");
                    if(out!=null){
                        ByteBuffer b=c.getOutputBuffer(i);if(b==null)throw fail("Missing PCM buffer.");
                        b.position(info.offset);b.limit(info.offset+info.size);
                        byte[] temp=new byte[Math.min(info.size,65536)];
                        while(b.hasRemaining()){int n=Math.min(temp.length,b.remaining());b.get(temp,0,n);out.write(temp,0,n);}
                    }
                }
            },gate,pinnedDecoder);
            if(gate!=null){gate.finish(count.samples);count.audioOffset=0;}
            if(count.samples<1)throw fail("No decoded audio.");
            if(out!=null)out.getFD().sync();
            return count;
        }finally{ex.release();}
    }
    static void checkMp4(File file)throws IOException{
        try(DataInputStream in=new DataInputStream(new FileInputStream(file))){
            int first=in.readInt(), type=in.readInt();
            if(first<16||first>file.length()||type!=0x66747970)throw fail("The selected file is not a qualified MP4 (FTYP header required).");
        }
    }
    // Synthetic qualification diagnostics only. Never used to admit or modify output.
    static final class ExportPcmEvidence {
        String failedLine,formatLine,clockLine;
        int codecClass,encDelay=-1,encPadding=-1;long firstPts=-1,lastPts=-1,packets,finalDuration=-1;int finalDelay=-1,finalPadding=-1;
        static int trim(MediaFormat f,String k){int v=field(f,k,-1);return v>=0&&v<=8192?v:-1;}
        void encoder(MediaCodec codec,MediaFormat f){
            String name=codec.getName();codecClass="c2.android.aac.encoder".equals(name)?1:"OMX.google.aac.encoder".equals(name)?2:0;
            encDelay=trim(f,MediaFormat.KEY_ENCODER_DELAY);encPadding=trim(f,MediaFormat.KEY_ENCODER_PADDING);
        }
        void packet(long pts){if(pts>=0&&pts<=130000000&&packets<6000){if(packets==0)firstPts=pts;lastPts=pts;packets++;}}
        void mux(MediaFormat f){long d=f.containsKey(MediaFormat.KEY_DURATION)?f.getLong(MediaFormat.KEY_DURATION):-1;finalDuration=d>=0&&d<=130000000?d:-1;finalDelay=trim(f,MediaFormat.KEY_ENCODER_DELAY);finalPadding=trim(f,MediaFormat.KEY_ENCODER_PADDING);}
        void formatRecord(){formatLine="CUT_EXPORT_FORMAT_V1 codecClass="+codecClass+" encDelay="+encDelay+" encPadding="+encPadding+" packets="+packets+" firstPts="+firstPts+" lastPts="+lastPts+" finalDuration="+finalDuration+" finalDelay="+finalDelay+" finalPadding="+finalPadding;}
        static long q(double v){return Double.isFinite(v)?(long)Math.max(0,Math.min(1000000000,Math.round(v))):1000000000L;}
        static byte[] readSmall(File f)throws IOException{
            long n=f.length();if(n<32768||n>2400000||n%4!=0)throw fail("Unqualified diagnostic fixture size.");
            byte[] b=new byte[(int)n];try(DataInputStream in=new DataInputStream(new FileInputStream(f))){in.readFully(b);if(in.read()!=-1)throw fail("Unqualified diagnostic fixture size.");}return b;
        }
        static double score(byte[] a,byte[] b,int lag,int step){
            int start=Math.max(0,-lag),end=Math.min(a.length/4,b.length/4-lag);double sq=0,energy=0;
            for(int i=start;i<end;i+=step)for(int j=0;j<4;j+=2){int u=shortAt(a,i*4+j),v=shortAt(b,(i+lag)*4+j),d=u-v;sq+=(double)d*d;energy+=(double)u*u;}
            return energy>0?Math.sqrt(sq/energy)*1000000:Double.POSITIVE_INFINITY;
        }
        void capture(File expected,File decoded){failedLine=null;try{
            byte[] a=readSmall(expected),b=readSmall(decoded);int n=a.length/4,m=b.length/4,step=Math.max(1,n/512);
            double best=Double.POSITIVE_INFINITY,second=Double.POSITIVE_INFINITY;int lag=0;double[] scores=new double[4097];
            for(int l=-2048;l<=2048;l++){double s=score(a,b,l,step);scores[l+2048]=s;if(s<best){best=s;lag=l;}}
            for(int l=-2048;l<=2048;l++)if(Math.abs(l-lag)>1)second=Math.min(second,scores[l+2048]);
            int fine=Math.max(1,n/8192);failedLine="CUT_EXPORT_PCM_V1 expected="+n+" decoded="+m+" signedLag="+lag+" zeroErrorPPM="+q(score(a,b,0,fine))+" alignedErrorPPM="+q(score(a,b,lag,fine))+" candidateErrorPPM="+q(best)+" competitorErrorPPM="+q(second);
        }catch(IOException ignored){failedLine=null;}}
    }
    static final class AacClockEvidence {
        String failedLine;
        static long bounded(long v,long lo,long hi,long absent){return v>=lo&&v<=hi?v:absent;}
        void reject(long declared,Counts c,boolean dp,int delay,boolean pp,int padding,AacEditProof proof){
            failedLine="CUT_AAC_CLOCK_V1 declaredUs="+bounded(declared,0,130000000,-1)+" decodedSamples="+bounded(c.samples,0,6000000,-1)
                +" firstOffset="+bounded(c.audioOffset,-6000000,6000000,-6000001)+" delayPresent="+(dp?1:0)+" delay="+bounded(delay,0,6000000,-1)
                +" paddingPresent="+(pp?1:0)+" padding="+bounded(padding,0,6000000,-1)+" codedSamples="+(proof==null?-1:proof.coded)
                +" presentationSamples="+(proof==null?-1:proof.present)+" editStart="+(proof==null?-1:proof.start);
        }
    }
    static JSONObject probe(File file,String id,File pcm,AtomicBoolean stop)throws Exception {return probe(file,id,pcm,stop,null);}
    static JSONObject probe(File file,String id,File pcm,AtomicBoolean stop,AacClockEvidence evidence)throws Exception {
        if(evidence!=null)evidence.failedLine=null;
        checkMp4(file); MediaExtractor ex=open(file);boolean hasAudio;long audioDuration=0;boolean dp=false,pp=false;int delay=-1,padding=-1;
        try{if(ex.getTrackCount()!=1&&ex.getTrackCount()!=2)throw fail("Select a single video track and at most one audio track.");
            checkVideo(ex.getTrackFormat(0));hasAudio=ex.getTrackCount()==2;
            if(hasAudio){MediaFormat af=ex.getTrackFormat(1);checkAudio(af);audioDuration=af.containsKey(MediaFormat.KEY_DURATION)?af.getLong(MediaFormat.KEY_DURATION):-1;
                dp=af.containsKey(MediaFormat.KEY_ENCODER_DELAY);pp=af.containsKey(MediaFormat.KEY_ENCODER_PADDING);delay=dp?af.getInteger(MediaFormat.KEY_ENCODER_DELAY):-1;padding=pp?af.getInteger(MediaFormat.KEY_ENCODER_PADDING):-1;}
        }finally{ex.release();}
        long frames=video(file,true,stop,null);
        Counts audio=hasAudio?audio(file,1,pcm,stop):new Counts();
        if(hasAudio&&(audioDuration<0||!clock(audioDuration,audio.samples,SR)||(dp&&delay!=0)||(pp&&padding!=0))){
            AacEditProof proof=null;try{proof=AacEditProof.read(file);}catch(IOException unsupported){/* fail closed below */}
            if(proof==null||!proof.admits(audioDuration,audio.samples,audio.audioOffset,dp,delay,pp,padding)){
                if(evidence!=null)evidence.reject(audioDuration,audio,dp,delay,pp,padding,proof);
                throw fail("Native decoded audio duration differs from the declared presentation; a codec/priming-qualified conversion is required.");
            }
            audio.audioOffset=0; // Exact single edit begins at movie zero; retain actual presented PCM.
        }
        return new JSONObject().put("assetId",id).put("width",W).put("height",H).put("videoStream",0).put("frames",frames)
                .put("audioStream",hasAudio?1:0).put("audioChannels",audio.channels).put("audioSamples",audio.samples)
                .put("audioCodec",hasAudio?"aac":"").put("audioOffsetSamples",audio.audioOffset);
    }
    // Copy decoder image into I420 or NV12 respecting row/pixel strides.
    // Input adapters are explicit; a device lacking both standard formats
    // and flexible Image input fails rather than guessing a vendor layout.
    static byte[] pixels(Image im,boolean interleaved)throws IOException{
        byte[] data=new byte[W*H*3/2];Image.Plane[] planes=im.getPlanes();
        for(int i=0;i<3;i++){
            int w=i==0?W:W/2,h=i==0?H:H/2;Image.Plane p=planes[i];ByteBuffer b=p.getBuffer();int pos=b.position(),row=p.getRowStride(),px=p.getPixelStride();
            if(row<1||px<1||(long)pos+(long)(h-1)*row+(long)(w-1)*px>=b.limit())throw fail("Invalid YUV plane geometry.");
            int offset=i==0?0:W*H+(interleaved?i-1:(i-1)*W*H/4),step=i!=0&&interleaved?2:1;
            if(px==1&&step==1){ByteBuffer dup=b.duplicate();for(int y=0;y<h;y++){dup.position(pos+y*row);dup.get(data,offset+y*w,w);}}
            else for(int y=0;y<h;y++)for(int x=0;x<w;x++)data[offset+(y*w+x)*step]=b.get(pos+y*row+x*px);
        }
        return data;
    }
    static void fillFlexible(Image dest,byte[] i420)throws IOException{
        if(dest==null||dest.getFormat()!=ImageFormat.YUV_420_888||dest.getPlanes().length!=3)throw fail("Flexible encoder input unavailable.");
        Image.Plane[] pp=dest.getPlanes();
        for(int i=0;i<3;i++){int w=i==0?W:W/2,h=i==0?H:H/2,offset=i==0?0:W*H+(i-1)*W*H/4;Image.Plane p=pp[i];ByteBuffer b=p.getBuffer();int start=b.position(),row=p.getRowStride(),px=p.getPixelStride();if(row<1||px<1||(long)start+(long)(h-1)*row+(long)(w-1)*px>=b.limit())throw fail("Invalid encoder plane geometry.");
            if(px==1){ByteBuffer dup=b.duplicate();for(int y=0;y<h;y++){dup.position(start+y*row);dup.put(i420,offset+y*w,w);}}
            else for(int y=0;y<h;y++)for(int x=0;x<w;x++)b.put(start+y*row+x*px,i420[offset+y*w+x]);
        }
    }
    static MediaFormat videoOutput(){
        MediaFormat f=MediaFormat.createVideoFormat("video/avc",W,H);f.setInteger(MediaFormat.KEY_FRAME_RATE,FPS);f.setInteger(MediaFormat.KEY_BIT_RATE,5_000_000);f.setInteger(MediaFormat.KEY_I_FRAME_INTERVAL,2);
        f.setInteger(MediaFormat.KEY_PROFILE,MediaCodecInfo.CodecProfileLevel.AVCProfileBaseline);
        f.setInteger(MediaFormat.KEY_COLOR_STANDARD,MediaFormat.COLOR_STANDARD_BT709);f.setInteger(MediaFormat.KEY_COLOR_TRANSFER,MediaFormat.COLOR_TRANSFER_SDR_VIDEO);f.setInteger(MediaFormat.KEY_COLOR_RANGE,MediaFormat.COLOR_RANGE_LIMITED);
        if(android.os.Build.VERSION.SDK_INT>=29)f.setInteger(MediaFormat.KEY_MAX_B_FRAMES,0);return f;
    }
    static MediaFormat audioOutput(){MediaFormat f=MediaFormat.createAudioFormat("audio/mp4a-latm",SR,2);f.setInteger(MediaFormat.KEY_AAC_PROFILE,MediaCodecInfo.CodecProfileLevel.AACObjectLC);f.setInteger(MediaFormat.KEY_BIT_RATE,160000);f.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE,16384);return f;}
    static final class Encoder implements AutoCloseable{
        MediaCodec codec;MediaMuxer mux;int track=-1,color;boolean started,muxStarted,finished;long previous=-1,packets;
        final AtomicBoolean cancel; final boolean video; final ExportPcmEvidence pcmProof;
        Encoder(File file,boolean isVideo,AtomicBoolean stop)throws Exception{this(file,isVideo,stop,null);}
        Encoder(File file,boolean isVideo,AtomicBoolean stop,ExportPcmEvidence proof)throws Exception{this(file,isVideo,stop,proof,null);}
        Encoder(File file,boolean isVideo,AtomicBoolean stop,ExportPcmEvidence proof,String audioCodec)throws Exception{this(file,isVideo,stop,proof,audioCodec,false);}
        Encoder(File file,boolean isVideo,AtomicBoolean stop,ExportPcmEvidence proof,String audioCodec,boolean enforcePinnedAudio)throws Exception{
            video=isVideo;cancel=stop;pcmProof=proof;
            try{
                if(file.exists())throw fail("Encoder destination already exists.");
                MediaFormat f;
                if(video){
                    f=videoOutput();String name=null;
                    // Select a standard byte-buffer input color layout, never a
                    // vendor-specific numeric format.
                    outer: for(int c:new int[]{MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Planar,MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420SemiPlanar,MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Flexible}){
                        f.setInteger(MediaFormat.KEY_COLOR_FORMAT,c);
                        String found=new MediaCodecList(MediaCodecList.REGULAR_CODECS).findEncoderForFormat(f);
                        if(found!=null){name=found;color=c;break outer;}
                    }
                    if(name==null)throw fail("Device lacks a qualified H.264 encoder.");codec=MediaCodec.createByCodecName(name);
                }else{
                    f=audioOutput();codec=audioCodec==null?MediaCodec.createEncoderByType("audio/mp4a-latm"):MediaCodec.createByCodecName(audioCodec);
                    if(enforcePinnedAudio&&(audioCodec==null||!audioCodec.equals(codec.getName())))throw fail("Selected audio encoder differs.");
                }
                mux=new MediaMuxer(file.getAbsolutePath(),MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4);
                codec.configure(f,null,null,MediaCodec.CONFIGURE_FLAG_ENCODE);codec.start();started=true;
            }catch(Exception e){close();throw e;}
        }
        void drain(long timeout)throws Exception{
            MediaCodec.BufferInfo info=new MediaCodec.BufferInfo();
            int n=codec.dequeueOutputBuffer(info,timeout);
            if(n==MediaCodec.INFO_OUTPUT_FORMAT_CHANGED){if(muxStarted)throw fail("Encoder changed output format after start.");MediaFormat f=codec.getOutputFormat();if(!video&&pcmProof!=null)pcmProof.encoder(codec,f);track=mux.addTrack(f);mux.start();muxStarted=true;}
            else if(n>=0){
                try{
                    if(info.size>0&&(info.flags&MediaCodec.BUFFER_FLAG_CODEC_CONFIG)==0){
                        if(!muxStarted||info.presentationTimeUs<0||info.presentationTimeUs<=previous||info.size>8L<<20)throw fail("Encoded packet timing is not monotonic.");
                        ByteBuffer b=codec.getOutputBuffer(n);if(b==null)throw fail("Encoder output unavailable.");b.position(info.offset);b.limit(info.offset+info.size);
                        mux.writeSampleData(track,b,info);if(!video&&pcmProof!=null)pcmProof.packet(info.presentationTimeUs);previous=info.presentationTimeUs;if(++packets>(video?MAX_FRAMES+1:6000))throw fail("Encoded packet cap reached.");
                    }
                    if((info.flags&MediaCodec.BUFFER_FLAG_END_OF_STREAM)!=0)finished=true;
                }finally{codec.releaseOutputBuffer(n,false);}
            }
        }
        int nextInput()throws Exception{
            long deadline=SystemClock.elapsedRealtime()+30_000;while(true){check(cancel);int index=codec.dequeueInputBuffer(10_000);if(index>=0)return index;drain(10_000);if(SystemClock.elapsedRealtime()>deadline)throw fail("Native encoder stalled.");}
        }
        void frame(Image im,long n)throws Exception{
            int i=nextInput();boolean semi=color==MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420SemiPlanar;byte[] data=pixels(im,semi);
            if(color==MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Flexible){try(Image destination=codec.getInputImage(i)){fillFlexible(destination,data);}}
            else{ByteBuffer b=codec.getInputBuffer(i);if(b==null||b.capacity()<data.length)throw fail("Native encoder buffer too small.");b.clear();b.put(data);}
            codec.queueInputBuffer(i,0,data.length,us(n,FPS),0);drain(0);
        }
        void pcm(byte[] bytes,int count,long firstSample)throws Exception{
            int i=nextInput();ByteBuffer b=codec.getInputBuffer(i);if(b==null||b.capacity()<count*4)throw fail("AAC input buffer too small.");b.clear();b.put(bytes,0,count*4);codec.queueInputBuffer(i,0,count*4,us(firstSample,SR),0);drain(0);
        }
        void end(long timestamp)throws Exception{
            int i=nextInput();codec.queueInputBuffer(i,0,0,timestamp,MediaCodec.BUFFER_FLAG_END_OF_STREAM);long deadline=SystemClock.elapsedRealtime()+30_000;
            while(!finished){check(cancel);drain(10_000);if(SystemClock.elapsedRealtime()>deadline)throw fail("Encoder did not complete.");}
            if(!muxStarted||packets<1)throw fail("Encoder emitted no media.");
            mux.stop();muxStarted=false;
        }
        public void close(){if(codec!=null){try{if(started)codec.stop();}catch(Exception ignored){}try{codec.release();}catch(Exception ignored){}codec=null;}
            if(mux!=null){try{if(muxStarted)mux.stop();}catch(Exception ignored){}try{mux.release();}catch(Exception ignored){}mux=null;}}
    }
    static final class Original {final File file,pcm; final JSONObject probe; Original(File f,File p,JSONObject q){file=f;pcm=p;probe=q;}}
    static int shortAt(byte[] samples,int i){return (short)((samples[i]&255)|((samples[i+1]&255)<<8));}
    static void writeShort(byte[] b,int i,int value){b[i]=(byte)value;b[i+1]=(byte)(value>>8);}
    static int amplified(int v,double g){return (int)Math.max(-32768,Math.min(32767,Math.round(v*g)));}
    static int calibrateAac(String encoderName,File dir,AtomicBoolean stop)throws Exception{
        return calibrateAac(encoderName,dir,stop,null);
    }
    static int calibrateAac(String encoderName,File dir,AtomicBoolean stop,String pinnedDecoder)throws Exception{
        File encoded=new File(dir,"aac-calibration.mp4"),decodedFile=new File(dir,"aac-calibration.pcm");
        if(encoded.exists()||decodedFile.exists())throw fail("AAC calibration destination already exists.");
        try{
            short[] reference=AacCalibration.signal();byte[] signal=AacCalibration.pcm(reference),zeros=new byte[4096];
            long total=AacCalibration.N+AacCalibration.TAIL;
            try(Encoder e=new Encoder(encoded,false,stop,null,encoderName,pinnedDecoder!=null)){
                for(int at=0;at<total;at+=1024){check(stop);byte[] block=at<AacCalibration.N?Arrays.copyOfRange(signal,at*4,(at+1024)*4):zeros;e.pcm(block,1024,at);}
                e.end(us(total,SR));
            }
            long coded;
            try(AacEditProof.Reader r=new AacEditProof.Reader(encoded)){
                List<AacEditProof.Box> tracks=r.children(r.unique(r.children(0,r.size),"moov",true)),tr=null;int count=0;
                for(AacEditProof.Box b:tracks)if(b.type==AacEditProof.four("trak")){count++;tr=r.children(b);}
                AacEditProof.require(count==1&&tr!=null);
                List<AacEditProof.Box> md=r.children(r.unique(tr,"mdia",true));
                AacEditProof.require(r.handler(r.unique(md,"hdlr",true))==AacEditProof.four("soun"));
                long[] c=r.clockBox(r.unique(md,"mdhd",true));coded=r.codedSamples(md);AacEditProof.require(c[0]==SR&&c[1]==coded&&coded>=AacCalibration.N+AacCalibration.MAX_DELAY&&coded%1024==0&&coded<=total+4096);
                AacEditProof.Box ed=r.unique(tr,"edts",false);
                if(ed!=null){long[] edit=r.edit(r.unique(r.children(ed),"elst",true));long scale=r.clockBox(r.unique(tracks,"mvhd",true))[0];AacEditProof.require(scale>0&&scale<=1000000&&edit[1]==0&&edit[0]<=130*scale&&Math.abs(edit[0]*SR-coded*scale)<=SR);}
            }
            MediaExtractor x=open(encoded);try{if(x.getTrackCount()!=1)throw AacCalibration.invalid();MediaFormat f=x.getTrackFormat(0);checkAudio(f);if(field(f,MediaFormat.KEY_ENCODER_DELAY,0)!=0||field(f,MediaFormat.KEY_ENCODER_PADDING,0)!=0||!f.containsKey(MediaFormat.KEY_DURATION)||!clock(f.getLong(MediaFormat.KEY_DURATION),coded,SR))throw AacCalibration.invalid();}finally{x.release();}
            Counts raw=audio(encoded,0,decodedFile,stop,null,pinnedDecoder);if(raw.channels!=2||raw.audioOffset!=0||raw.samples!=coded)throw AacCalibration.invalid();
            return AacCalibration.delay(reference,AacCalibration.load(decodedFile));
        }finally{encoded.delete();decodedFile.delete();}
    }
    static long[] encodeAudio(JSONArray segments,long samples,Map<String,Original> sources,File tmp,File expectedPCM,AtomicBoolean stop,Work progress,PhaseTrace trace,ExportPcmEvidence pcmEvidence)throws Exception{
        return encodeAudio(segments,samples,sources,tmp,expectedPCM,stop,progress,trace,pcmEvidence,null,null);
    }
    static long[] encodeAudio(JSONArray segments,long samples,Map<String,Original> sources,File tmp,File expectedPCM,AtomicBoolean stop,Work progress,PhaseTrace trace,ExportPcmEvidence pcmEvidence,String pinnedEncoder,String pinnedDecoder)throws Exception{
        String encoderName=pinnedEncoder!=null?pinnedEncoder:new MediaCodecList(MediaCodecList.REGULAR_CODECS).findEncoderForFormat(audioOutput());
        if(encoderName==null)throw AacCalibration.invalid();
        enter(trace,Phase.AUDIO_CALIBRATION);
        int delay=calibrateAac(encoderName,tmp.getParentFile(),stop,pinnedDecoder),lead=AacCalibration.lead(delay);
        long start=delay+lead,total=((start+samples+1023)/1024)*1024;
        // Exact desired PCM first; render only complete AAC access unit inputs.
        enter(trace,Phase.AUDIO_ENCODER_INIT);
        try(FileOutputStream expected=new FileOutputStream(expectedPCM)){
            enter(trace,Phase.AUDIO_PCM);
            int segIndex=0;long at=0;byte[] dst=new byte[4096];RandomAccessFile pcm=null;JSONObject active=null;int channels=0;double gain=1;long srcStart=0,sliceStart=0,sliceEnd=0;
            try{
                while(at<samples){check(stop);
                    if(active==null||at>=active.getLong("outputEndSample")){
                        if(pcm!=null){pcm.close();pcm=null;}active=segments.getJSONObject(segIndex++);JSONObject slice=active.optJSONObject("originalAudio");
                        if(slice!=null){Original o=sources.get(slice.getString("assetId"));channels=o.probe.getInt("audioChannels");gain=Math.pow(10,slice.getInt("gainMilliDb")/20000.0);srcStart=slice.getLong("sourceStartSample");sliceStart=slice.getLong("outputStartSample");sliceEnd=slice.getLong("outputEndSample");if(o.pcm==null||!o.pcm.exists()||channels<1)throw fail("Approved original audio cannot be read.");pcm=new RandomAccessFile(o.pcm,"r");}
                    }
                    int n=(int)Math.min(1024,Math.min(samples-at,active.getLong("outputEndSample")-at));if(n<=0)throw fail("Audio plan has empty output segment.");
                    Arrays.fill(dst,(byte)0);
                    if(pcm!=null){
                        long first=Math.max(at,sliceStart),end=Math.min(at+n,sliceEnd);
                        if(end>first){int count=(int)(end-first);long source=srcStart+(first-sliceStart);
                            if(source<0||source+count>pcm.length()/(channels*2L))throw fail("Plan exceeds decoded audio.");byte[] raw=new byte[count*channels*2];pcm.seek(source*channels*2);pcm.readFully(raw);
                            int out=(int)((first-at)*4);for(int i=0;i<count;i++){int pos=i*channels*2;int l=amplified(shortAt(raw,pos),gain),r=channels==2?amplified(shortAt(raw,pos+2),gain):l;writeShort(dst,out+i*4,l);writeShort(dst,out+i*4+2,r);}
                        }
                    }
                    expected.write(dst,0,n*4);at+=n;
                }
                expected.getFD().sync();
            }finally{if(pcm!=null)pcm.close();}
        }
        if(expectedPCM.length()!=samples*4)throw fail("Audio plan length changed.");
        long coded;
        try(Encoder enc=new Encoder(tmp,false,stop,pcmEvidence,encoderName,pinnedEncoder!=null);RandomAccessFile expected=new RandomAccessFile(expectedPCM,"r")){
            byte[] block=new byte[4096];
            for(long at=0;at<total;at+=1024){check(stop);Arrays.fill(block,(byte)0);
                long from=Math.max(at,lead),to=Math.min(at+1024,lead+samples);
                if(to>from){expected.seek((from-lead)*4);expected.readFully(block,(int)((from-at)*4),(int)((to-from)*4));}
                enc.pcm(block,1024,at);
            }
            enter(trace,Phase.AUDIO_EOS);enc.end(us(total,SR));coded=enc.packets*1024L;
        }
        progress.tick("Audio encoded");if(coded<start+samples||coded-samples>8192)throw fail("AAC encoded packet count differs.");return new long[]{start,coded};
    }
    static byte[] frameSignature(Image im){
        byte[] sig=new byte[16*9*3];Image.Plane[] planes=im.getPlanes();
        for(int k=0;k<planes.length;k++){Image.Plane p=planes[k];ByteBuffer b=p.getBuffer();int origin=b.position(),span=k==0?80:40;
            for(int y=0;y<9;y++)for(int x=0;x<16;x++){int sum=0;for(int j=0;j<4;j++)for(int i=0;i<4;i++){int yy=y*span+span/8+j*span/4,xx=x*span+span/8+i*span/4;sum+=b.get(origin+yy*p.getRowStride()+xx*p.getPixelStride())&255;}sig[k*144+y*16+x]=(byte)(sum/16);}
        }
        return sig;
    }
    static void sameFrame(byte[] a,byte[] b)throws IOException{
        for(int plane=0;plane<3;plane++){long sum=0;int high=0;for(int i=plane*144;i<(plane+1)*144;i++){int d=Math.abs((a[i]&255)-(b[i]&255));sum+=d;if(d>28)high++;}
            if(sum>1440||high>144/7)throw fail("Independent decoded output differs from selected source video planes.");
        }
    }
    // Lossy AAC cannot equal input bytes. Compare aligned PCM windows with
    // explicit tolerances, and require missing/surplus padding to be quiet.
    // A suspended, shifted, muted-by-accident or wrong-gain encode fails.
    static void sameAudio(File expected,File decoded,AtomicBoolean stop)throws Exception{
        try(RandomAccessFile a=new RandomAccessFile(expected,"r");RandomAccessFile b=new RandomAccessFile(decoded,"r")){
            if(a.length()%4!=0||b.length()%4!=0||Math.abs(a.length()-b.length())>4096)throw fail("AAC sample length differs.");
            long shared=Math.min(a.length(),b.length());byte[] x=new byte[8192],y=new byte[8192];
            while(shared>0){check(stop);int n=(int)Math.min(x.length,shared);a.readFully(x,0,n);b.readFully(y,0,n);double ref=0,err=0;
                for(int i=0;i<n;i+=2){int expectedValue=shortAt(x,i),actual=shortAt(y,i),d=expectedValue-actual;ref+=(double)expectedValue*expectedValue;err+=(double)d*d;}
                double referenceRms=Math.sqrt(ref/(n/2)),errorRms=Math.sqrt(err/(n/2));
                if(errorRms>Math.max(220,referenceRms*.40))throw fail("AAC verification found a shifted or materially different audio window.");
                shared-=n;
            }
            RandomAccessFile tail=a.getFilePointer()<a.length()?a:b;while(tail.getFilePointer()<tail.length()){int lo=tail.readUnsignedByte(),hi=tail.readUnsignedByte();if(Math.abs((short)(lo|(hi<<8)))>1000)throw fail("Non-silent AAC priming/padding would change the selected timeline.");}
        }
    }
    static void combine(File video,File audio,File output,AtomicBoolean stop)throws Exception{
        if(output.exists())throw fail("Export destination already exists.");
        MediaExtractor v=open(video),a=open(audio);MediaMuxer mux=null;boolean started=false;
        try{
            if(v.getTrackCount()!=1||a.getTrackCount()!=1)throw fail("Unexpected encoder tracks.");
            mux=new MediaMuxer(output.getAbsolutePath(),MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4);
            int vi=mux.addTrack(v.getTrackFormat(0)),ai=mux.addTrack(a.getTrackFormat(0));v.selectTrack(0);a.selectTrack(0);mux.start();started=true;
            ByteBuffer buf=ByteBuffer.allocateDirect(8<<20);MediaCodec.BufferInfo info=new MediaCodec.BufferInfo();
            while(v.getSampleSize()>=0||a.getSampleSize()>=0){
                check(stop);boolean useVideo=a.getSampleSize()<0||(v.getSampleSize()>=0&&v.getSampleTime()<=a.getSampleTime());MediaExtractor ex=useVideo?v:a;
                long n=ex.getSampleSize();if(n<1||n>buf.capacity())throw fail("Invalid encoded sample.");buf.clear();int got=ex.readSampleData(buf,0);if(got!=n)throw fail("Truncated encoded sample.");
                info.set(0,got,ex.getSampleTime(),(ex.getSampleFlags()&MediaExtractor.SAMPLE_FLAG_SYNC)!=0?MediaCodec.BUFFER_FLAG_KEY_FRAME:0);mux.writeSampleData(useVideo?vi:ai,buf,info);ex.advance();
                if(output.length()>MAX_FILE)throw fail("Output exceeds file cap.");
            }
            mux.stop();started=false;
        }finally{v.release();a.release();if(mux!=null){if(started)try{mux.stop();}catch(Exception ignored){}mux.release();}}
    }
    static Counts export(JSONObject plan,Map<String,Original> originals,File tempDir,File output,AtomicBoolean stop,Work progress)throws Exception{
        return export(plan,originals,tempDir,output,stop,progress,null);
    }
    static Counts export(JSONObject plan,Map<String,Original> originals,File tempDir,File output,AtomicBoolean stop,Work progress,PhaseTrace trace)throws Exception{
        return export(plan,originals,tempDir,output,stop,progress,trace,null);
    }
    static Counts export(JSONObject plan,Map<String,Original> originals,File tempDir,File output,AtomicBoolean stop,Work progress,PhaseTrace trace,ExportPcmEvidence pcmEvidence)throws Exception{
        enter(trace,Phase.PLAN);
        JSONArray segments=plan.getJSONArray("segments");long frames=plan.getLong("frames"),samples=plan.getLong("samples");
        if(frames<1||frames>MAX_FRAMES||samples!=frames*1600L||segments.length()<1||segments.length()>64)throw fail("Native render plan is outside qualified bounds.");
        File v=new File(tempDir,"video.mp4"),a=new File(tempDir,"audio.mp4"),raw=new File(tempDir,"raw-mux.mp4"),expectedPCM=new File(tempDir,"expected.pcm"),decodedPCM=new File(tempDir,"decoded.pcm");
        ArrayList<byte[]> evidence=new ArrayList<>();
        for(File f:new File[]{v,a,raw,expectedPCM,decodedPCM,output})if(java.nio.file.Files.exists(f.toPath(),java.nio.file.LinkOption.NOFOLLOW_LINKS))throw fail("Export destination already exists.");
        boolean outputOwned=false;
        try{
            long scanned=0;
            enter(trace,Phase.VIDEO_ENCODER_INIT);
            try(Encoder enc=new Encoder(v,true,stop)){
                enter(trace,Phase.VIDEO_FRAMES);
                for(int si=0;si<segments.length();si++){
                    check(stop);JSONObject s=segments.getJSONObject(si);Original item=originals.get(s.getString("assetId"));if(item==null)throw fail("Missing approved original.");
                    long start=s.getLong("sourceFirstFrame"),end=s.getLong("sourceEndFrame"),first=s.getLong("outputFirstFrame"),last=s.getLong("outputEndFrame");
                    if(first!=evidence.size()||start<0||end<=start||last-first!=end-start)throw fail("Non-exact native frame mapping.");
                    scanned+=item.probe.getLong("frames");if(scanned>21600)throw fail("Too many repeated source decoding passes; shorten this native render.");
                    progress.tick("Rendering clip "+(si+1)+" / "+segments.length());
                    long decoded=video(item.file,true,stop,(idx,im)->{
                        if(idx>=start&&idx<end){long out=first+idx-start;if(out!=evidence.size())throw fail("Out-of-order selected output frame.");evidence.add(frameSignature(im));enc.frame(im,out);}
                    });
                    if(decoded!=item.probe.getLong("frames")||evidence.size()!=last)throw fail("Original frames changed or selected cut missing.");
                }
                if(evidence.size()!=frames)throw fail("Render frame count mismatch.");enter(trace,Phase.VIDEO_EOS);enc.end(us(frames,FPS));
            }
            long[] audioPlan=encodeAudio(segments,samples,originals,a,expectedPCM,stop,progress,trace,pcmEvidence);long editStart=audioPlan[0],coded=audioPlan[1];
            enter(trace,Phase.MUX);combine(v,a,raw,stop);check(stop);
            enter(trace,Phase.AAC_PRESENTATION_EDIT);AacOutputEdit.write(raw,output,frames,samples,editStart,coded);outputOwned=true;check(stop);progress.tick("Decoding the complete export for verification");
            enter(trace,Phase.OUTPUT_PROFILE);MediaFormat finalAudio;MediaExtractor ex=open(output);try{if(ex.getTrackCount()!=2)throw fail("Output must contain exactly one AVC and one AAC track.");checkVideo(ex.getTrackFormat(0));finalAudio=ex.getTrackFormat(1);checkAudio(finalAudio);if(pcmEvidence!=null)pcmEvidence.mux(finalAudio);}finally{ex.release();}
            enter(trace,Phase.VIDEO_VERIFY);long actualFrames=video(output,false,stop,(n,im)->{if(n>=evidence.size())throw fail("Unexpected extra video frame.");sameFrame(evidence.get((int)n),frameSignature(im));});
            enter(trace,Phase.AUDIO_DECODE);
            AacEditProof finalEdit=AacEditProof.read(output);
            boolean dp=finalAudio.containsKey(MediaFormat.KEY_ENCODER_DELAY),pp=finalAudio.containsKey(MediaFormat.KEY_ENCODER_PADDING);
            long finalDuration=finalAudio.containsKey(MediaFormat.KEY_DURATION)?finalAudio.getLong(MediaFormat.KEY_DURATION):-1;
            if(finalEdit.coded!=coded||finalEdit.present!=samples||finalEdit.start!=editStart||!finalEdit.admits(finalDuration,samples,0,dp,field(finalAudio,MediaFormat.KEY_ENCODER_DELAY,-1),pp,field(finalAudio,MediaFormat.KEY_ENCODER_PADDING,-1)))throw fail("Independent decoded export duration differs.");
            AacPresentationClock gate=new AacPresentationClock(finalEdit);Counts decoded;
            try{decoded=audio(output,1,decodedPCM,stop,gate);}catch(IOException failure){if(pcmEvidence!=null){pcmEvidence.clockLine=gate.failedLine;pcmEvidence.formatRecord();}throw failure;}
            enter(trace,Phase.AUDIO_CLOCK);
            if(actualFrames!=frames||decoded.samples!=samples||decoded.channels!=2||finalEdit.present!=samples||finalEdit.start!=editStart||finalEdit.coded!=coded||
                !finalEdit.admits(finalDuration,decoded.samples,decoded.audioOffset,dp,field(finalAudio,MediaFormat.KEY_ENCODER_DELAY,-1),pp,field(finalAudio,MediaFormat.KEY_ENCODER_PADDING,-1)))throw fail("Independent decoded export duration differs.");
            decoded.audioOffset=0;
            enter(trace,Phase.PCM_VERIFY);try{sameAudio(expectedPCM,decodedPCM,stop);}catch(IOException mismatch){if(pcmEvidence!=null){pcmEvidence.capture(expectedPCM,decodedPCM);pcmEvidence.formatRecord();}throw mismatch;}
            enter(trace,Phase.OUTPUT_SYNC);try(RandomAccessFile f=new RandomAccessFile(output,"rw")){f.getFD().sync();}
            decoded.frames=actualFrames;return decoded;
        }catch(Exception e){ if(outputOwned&&output.isFile())output.delete();throw e; }
        finally{v.delete();a.delete();raw.delete();expectedPCM.delete();decodedPCM.delete();}
    }
    private NativeMedia(){}
}
