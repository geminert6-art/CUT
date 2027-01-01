package org.geminert6.cut;

import android.content.Context;
import android.graphics.ImageFormat;
import android.graphics.Rect;
import android.media.Image;
import android.media.MediaCodec;
import android.media.MediaCodecInfo;
import android.media.MediaExtractor;
import android.media.MediaFormat;
import android.media.MediaMuxer;
import android.os.Build;
import android.os.Process;
import android.os.SystemClock;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructStat;

import java.io.File;
import java.io.FileDescriptor;
import java.io.IOException;
import java.io.RandomAccessFile;
import java.nio.ByteBuffer;
import java.nio.file.Files;
import java.util.BitSet;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * Experimental video-only, unchanged-dimensions CFR trim kernel. It is not wired
 * into R0's UI or export. Caller supplies its already-authorized, finalized
 * app-private original, a proven frame count, exact ordinals and named codecs.
 * A successful return owns a verified, private staged MP4. Never writes to an
 * external path, reads an external URI, or strips an audio track.
 */
final class HighProfileVideoRenderer {
    static final long MAX_BYTES = 256L << 30;
    private static final long MAX_PACKET = 64L << 20;
    private static final long SAFETY_BYTES = 128L << 20;
    private static final long STALL_MS = 30_000L;
    private static final long WAIT_US = 10_000L;

    private HighProfileVideoRenderer() {}

    static void validateRange(HighProfileClock.Rate rate, long frames, long first, long end, long limit)
            throws IOException {
        if (rate == null || !rate.integerNative() || frames < 1 || frames > rate.maxFrames()
                || first < 0 || first >= end || end > frames || limit < 1 || limit > MAX_BYTES)
            throw bad("unqualified frame range or output budget");
    }

    static long scratchBudget(long frames, long byteLimit) throws IOException {
        if (frames < 1 || frames > HighProfileClock.MAX_SECONDS * 240 || byteLimit < 1 || byteLimit > MAX_BYTES)
            throw bad("unqualified storage bound");
        return byteLimit + frames * HighProfilePlanes.SIGNATURE_BYTES + SAFETY_BYTES;
    }

    /** Metadata is a proposed profile only; never call it device qualification. */
    static final class ProposedSource {
        final int width, height;
        final HighProfileClock.Rate rate;
        final long frames;
        ProposedSource(int width, int height, HighProfileClock.Rate rate, long frames) {
            this.width=width; this.height=height; this.rate=rate; this.frames=frames;
        }
    }

    static ProposedSource inspectAuthorized(Context context, File source, AtomicBoolean stop) throws Exception {
        check(stop);
        if (Build.VERSION.SDK_INT < 29 || context == null) throw bad("unsupported platform");
        File root=context.getNoBackupFilesDir().getCanonicalFile();
        try (OwnedFd file=OwnedFd.open(root,source,false)) {
            MediaExtractor ex=open(file);
            try {
                if (ex.getTrackCount()!=1 || ex.getDrmInitData()!=null) throw bad("one unencrypted video track required; audio is never discarded");
                MediaFormat f=ex.getTrackFormat(0);
                int w=f.getInteger(MediaFormat.KEY_WIDTH), h=f.getInteger(MediaFormat.KEY_HEIGHT);
                if (!f.containsKey(MediaFormat.KEY_FRAME_RATE)) throw bad("missing declared integer rate");
                double nominal=f.getNumber(MediaFormat.KEY_FRAME_RATE).doubleValue();
                if (!(nominal==30 || nominal==60 || nominal==120 || nominal==240)) throw bad("unqualified frame rate");
                HighProfileClock.Rate rate=new HighProfileClock.Rate((long)nominal,1);
                HighProfileCodecs.requireVideoOnlyTrack(new MediaFormat[]{f},w,h,rate);
                if (!f.containsKey(MediaFormat.KEY_DURATION)) throw bad("missing declared duration");
                long frames=rate.ordinal(f.getLong(MediaFormat.KEY_DURATION));
                if (frames<1) throw bad("empty source");
                track(ex,w,h,rate,frames);
                file.unchanged(); check(stop);
                return new ProposedSource(w,h,rate,frames);
            } finally { ex.release(); }
        }
    }

    /** Actual complete app-private source decode, including every sample and
     * decoded plane/timestamp. Failure means the source is not admitted. */
    static void proveAuthorizedSource(Context context, File source, ProposedSource p,
                                      String decoderName, AtomicBoolean stop) throws Exception {
        proveSource(context,source,p,decoderName,stop,HighProfileCodecs.Lane.HARDWARE_ONLY);
    }

    static void proveSoftwareOnlySourceForQualification(Context context, File source, ProposedSource p,
            String decoderName, AtomicBoolean stop) throws Exception {
        if (p==null || !HighProfileCodecs.supportedSoftwareProfile(p.width,p.height,p.rate)
                || p.frames<1 || p.frames>96) throw bad("unqualified software-only source");
        proveSource(context,source,p,decoderName,stop,HighProfileCodecs.Lane.SOFTWARE_ONLY_EMULATOR);
    }

    private static void proveSource(Context context, File source, ProposedSource p,
            String decoderName, AtomicBoolean stop, HighProfileCodecs.Lane lane) throws Exception {
        if (p==null) throw bad("missing proposed source");
        validateRange(p.rate,p.frames,0,p.frames,1);
        File root=context.getNoBackupFilesDir().getCanonicalFile();
        choose(p.width,p.height,p.rate,false,0,decoderName,lane);
        Budget b=new Budget(context,stop,root,1,1);
        b.guard(true);
        try (OwnedFd file=OwnedFd.open(root,source,false)) {
            decode(file,p.width,p.height,p.rate,p.frames,decoderName,b,lane,(ordinal,image)->{});
            file.unchanged();
        }
        b.guard(true);
    }

    /** Only the separate paired QA kernel may prove the VIDEO member of a two-track source.
     * This method cannot admit a user project or discard its audio. The paired caller
     * must also independently verify AAC/PCM and atomically commit both logical roles. */
    static void provePairedSoftwareVideoMember(Context context, File source, long frames,
                                              String decoderName, AtomicBoolean stop) throws Exception {
        HighProfileClock.Rate rate=new HighProfileClock.Rate(30,1);
        if (frames<1||frames>96) throw bad("unqualified paired software source");
        HighProfileCodecs.requireSoftwareGuest(1280,720,rate);
        HighProfileCodecs.Lane lane=HighProfileCodecs.Lane.SOFTWARE_ONLY_EMULATOR;
        choose(1280,720,rate,false,0,decoderName,lane);
        File root=context.getNoBackupFilesDir().getCanonicalFile();
        Budget b=new Budget(context,stop,root,1,1);b.guard(true);
        try (OwnedFd fd=OwnedFd.open(root,source,false)) {
            decodeMode(fd,1280,720,rate,frames,decoderName,b,lane,(ordinal,image)->{},true);
            fd.unchanged();
        }
        b.guard(true);
    }

    /** Call off the UI thread. Source must be immutable to the caller throughout this operation. */
    static File render(Context context, File source, int w, int h, HighProfileClock.Rate rate,
                       long frames, long first, long end, int bitrate, long byteLimit,
                       String decoderName, String encoderName, AtomicBoolean cancelled) throws Exception {
        return renderLane(context,source,w,h,rate,frames,first,end,bitrate,byteLimit,decoderName,encoderName,cancelled,
                HighProfileCodecs.Lane.HARDWARE_ONLY,null);
    }

    static File renderSoftwareOnlyForQualification(Context context, File source, int w, int h, HighProfileClock.Rate rate,
            long frames, long first, long end, int bitrate, long byteLimit,
            String decoderName, String encoderName, AtomicBoolean cancelled) throws Exception {
        if (!HighProfileCodecs.supportedSoftwareProfile(w,h,rate) || frames<1 || frames>96
                || byteLimit<1 || byteLimit>(96L<<20)) throw bad("unqualified software-only render");
        return renderLane(context,source,w,h,rate,frames,first,end,bitrate,byteLimit,decoderName,encoderName,cancelled,
                HighProfileCodecs.Lane.SOFTWARE_ONLY_EMULATOR,null);
    }

    // Deliberately package-private and test-build-only. Ordinary paths always pass null.
    interface SoftwareQaFrameLook {void apply(byte[] packed) throws IOException;}

    static File renderCurveFixtureForQa(Context c,File source,String decoder,String encoder,
            AtomicBoolean stop,SoftwareQaFrameLook look)throws Exception {
        if((!HighProfileQaBuild.PAIRED_LOOK_QA&&!HighProfileQaBuild.COLOR_PILOT)||look==null)throw bad("separate QA look build required");
        HighProfileClock.Rate rate=new HighProfileClock.Rate(30,1);
        HighProfileCodecs.requireSoftwareGuest(1280,720,rate);
        return renderLane(c,source,1280,720,rate,96,8,48,8_000_000,16L<<20,decoder,encoder,stop,
                HighProfileCodecs.Lane.SOFTWARE_ONLY_EMULATOR,look);
    }

    /** Fresh named software decoder over the finished TWO-track MP4. Read Y,U,V
     * from MediaCodec Image planes, not from our graded buffer or encode signatures.
     * Fixed 8x4 test chart; the independent host generates the frame-wise oracle. */
    static byte[] readCurveFixtureSwatches(Context c,File result,String decoder,AtomicBoolean stop)throws Exception {
        if(!HighProfileQaBuild.PAIRED_LOOK_QA)throw bad("separate QA look build required");
        HighProfileClock.Rate rate=new HighProfileClock.Rate(30,1);
        HighProfileCodecs.requireSoftwareGuest(1280,720,rate);
        HighProfileCodecs.Lane lane=HighProfileCodecs.Lane.SOFTWARE_ONLY_EMULATOR;
        choose(1280,720,rate,false,0,decoder,lane);
        File root=c.getNoBackupFilesDir().getCanonicalFile();
        Budget budget=new Budget(c,stop,root,40,16L<<20);budget.guard(true);
        byte[] raw=new byte[40*32*3];
        try(OwnedFd fd=OwnedFd.open(root,result,false)){
            decodeMode(fd,1280,720,rate,40,decoder,budget,lane,(ordinal,img)->{
                Image.Plane[] plane=img.getPlanes();
                for(int k=0;k<3;k++){
                    int scale=k==0?1:2;
                    Image.Plane p=plane[k];ByteBuffer src=p.getBuffer().duplicate();
                    int stride=p.getRowStride(),pixel=p.getPixelStride(),base=src.position();
                    for(int j=0;j<4;j++)for(int i=0;i<8;i++){
                        int x=(80+160*i)/scale,y=(90+180*j)/scale, sum=0;
                        for(int dy=-2;dy<2;dy++)for(int dx=-2;dx<2;dx++)
                            sum+=src.get(base+(y+dy)*stride+(x+dx)*pixel)&255;
                        raw[((int)ordinal*32+j*8+i)*3+k]=(byte)((sum+8)/16);
                    }
                }
            },true);
            StructStat named=Os.lstat(result.getPath());
            if(named.st_dev!=fd.initial.st_dev||named.st_ino!=fd.initial.st_ino)throw bad("curve result replaced during readback");
            fd.unchanged();
        }
        budget.guard(true); return raw;
    }

    private static File renderLane(Context context, File source, int w, int h, HighProfileClock.Rate rate,
            long frames, long first, long end, int bitrate, long byteLimit,
            String decoderName, String encoderName, AtomicBoolean cancelled, HighProfileCodecs.Lane lane,
            SoftwareQaFrameLook look) throws Exception {
        if(look!=null && ((!HighProfileQaBuild.PAIRED_LOOK_QA&&!HighProfileQaBuild.COLOR_PILOT)||lane!=HighProfileCodecs.Lane.SOFTWARE_ONLY_EMULATOR
                ||w!=1280||h!=720||rate==null||rate.num!=30||rate.den!=1||frames!=96||first!=8||end!=48
                ||byteLimit!=(16L<<20)||bitrate!=8_000_000))throw bad("unqualified curve fixture");
        HighProfileCodecs.validateRequest(w, h, rate, true, bitrate);
        validateRange(rate, frames, first, end, byteLimit);
        check(cancelled);
        if (Build.VERSION.SDK_INT < 29 || context == null) throw bad("unsupported platform");
        File privateRoot = context.getNoBackupFilesDir().getCanonicalFile();
        if (!privateRoot.isDirectory()) throw bad("private workspace unavailable");
        choose(w, h, rate, false, 0, decoderName,lane);
        choose(w, h, rate, true, bitrate, encoderName,lane);

        long selected = end - first;
        Budget budget = new Budget(context, cancelled, privateRoot, selected, byteLimit);
        budget.guard(true);
        File output = null, evidence = null;
        boolean keep = false;
        try (OwnedFd original = OwnedFd.open(privateRoot, source, false)) {
            // Check every track before creating output, including optional media tracks.
            MediaExtractor pre = open(original);
            try {
                MediaFormat f = track(pre, w, h, rate, frames);
                if (f.containsKey(MediaFormat.KEY_MAX_INPUT_SIZE)
                        && (f.getInteger(MediaFormat.KEY_MAX_INPUT_SIZE) <= 0
                        || f.getInteger(MediaFormat.KEY_MAX_INPUT_SIZE) > MAX_PACKET)) throw bad("oversized decoder request");
            } finally { pre.release(); }
            original.unchanged();
            output = File.createTempFile("cut-high-video-", ".mp4", privateRoot);
            Os.chmod(output.getPath(), 0600);
            evidence = File.createTempFile("cut-high-proof-", ".tmp", privateRoot);
            Os.chmod(evidence.getPath(), 0600);
            budget.output = output;
            budget.evidence = evidence;
            byte[] packed = new byte[HighProfileClock.yuvBytes(w, h)];
            byte[] expected = new byte[HighProfilePlanes.SIGNATURE_BYTES];
            byte[] actual = new byte[HighProfilePlanes.SIGNATURE_BYTES];
            try (OwnedFd out = OwnedFd.open(privateRoot, output, true);
                 RandomAccessFile signatures = new RandomAccessFile(evidence, "rw")) {
                try (Encoder enc = new Encoder(out.fd, w, h, rate, selected, bitrate, byteLimit, encoderName, budget,lane)) {
                    decode(original, w, h, rate, frames, decoderName, budget,lane, (ordinal, image) -> {
                        if (ordinal < first || ordinal >= end) return;
                        imagePixels(image, w, h, packed, false);
                        if(look!=null)look.apply(packed);
                        HighProfilePlanes.signature(packed, w, h, expected);
                        signatures.write(expected);
                        enc.frame(ordinal - first, packed);
                    });
                    original.unchanged();
                    enc.finish();
                }
                Os.fsync(out.fd);
                long length = Os.fstat(out.fd).st_size;
                if (length < 1 || length > byteLimit || signatures.length() != selected * expected.length)
                    throw bad("staged media or proof length differs");
            }
            budget.guard(true);
            // Open the staged output as a new descriptor and configure a new hardware decoder.
            try (OwnedFd finished = OwnedFd.open(privateRoot, output, false);
                 RandomAccessFile signatures = new RandomAccessFile(evidence, "r")) {
                decode(finished, w, h, rate, selected, decoderName, budget,lane, (ordinal, image) -> {
                    imagePixels(image, w, h, packed, false);
                    HighProfilePlanes.signature(packed, w, h, actual);
                    signatures.readFully(expected);
                    HighProfilePlanes.verify(expected, actual);
                });
                if (signatures.read() != -1 || finished.initial.st_size > byteLimit)
                    throw bad("surplus proof or media beyond budget");
                finished.unchanged();
            }
            original.unchanged();
            budget.guard(true);
            Files.delete(evidence.toPath());
            evidence = null;
            // Close the source before marking success; close errors must not leak an approved output.
            original.close();
            check(cancelled);
            keep = true;
            return output;
        } finally {
            try { if (evidence != null) Files.deleteIfExists(evidence.toPath()); }
            finally { if (!keep && output != null) Files.deleteIfExists(output.toPath()); }
        }
    }

    private static IOException bad(String reason) { return new IOException("High-profile candidate: " + reason); }

    private static void check(AtomicBoolean stop) throws IOException {
        if (stop == null || stop.get() || Thread.currentThread().isInterrupted()) throw bad("cancelled");
    }
    private static void stalled(long last) throws IOException {
        if (SystemClock.elapsedRealtime() - last > STALL_MS) throw bad("codec stopped making progress");
    }

    /** No path outside the app's private no-backup tree. O_NOFOLLOW + fstat also
     * reject a final symlink, special file, foreign UID or hard-link alias. */
    static final class OwnedFd implements AutoCloseable {
        final FileDescriptor fd;
        final StructStat initial;
        private boolean closed;
        private OwnedFd(FileDescriptor fd, StructStat initial) { this.fd = fd; this.initial = initial; }

        static OwnedFd open(File root, File file, boolean writing) throws Exception {
            if (file == null || !file.isAbsolute() || !file.equals(file.getCanonicalFile())
                    || !file.toPath().startsWith(root.toPath()) || file.equals(root))
                throw bad("source or stage outside the canonical app-private tree");
            int flags = (writing ? OsConstants.O_RDWR : OsConstants.O_RDONLY)
                    | OsConstants.O_NOFOLLOW | OsConstants.O_CLOEXEC | OsConstants.O_NONBLOCK;
            FileDescriptor fd = Os.open(file.getPath(), flags, 0);
            boolean keep = false;
            try {
                StructStat s = Os.fstat(fd);
                if (!OsConstants.S_ISREG(s.st_mode) || s.st_uid != Process.myUid() || s.st_nlink != 1
                        || (s.st_mode & 0077) != 0 || s.st_size < (writing ? 0 : 1)
                        || s.st_size > MAX_BYTES || (writing && s.st_size != 0))
                    throw bad("file is not an app-owned private bounded regular file");
                OwnedFd owned = new OwnedFd(fd, s);
                keep = true;
                return owned;
            } finally { if (!keep) Os.close(fd); }
        }
        void unchanged() throws Exception {
            StructStat s = Os.fstat(fd);
            if (s.st_dev != initial.st_dev || s.st_ino != initial.st_ino || s.st_nlink != 1
                    || s.st_size != initial.st_size
                    || s.st_mtim.tv_sec != initial.st_mtim.tv_sec || s.st_mtim.tv_nsec != initial.st_mtim.tv_nsec
                    || s.st_ctim.tv_sec != initial.st_ctim.tv_sec || s.st_ctim.tv_nsec != initial.st_ctim.tv_nsec)
                throw bad("private file changed during verification");
        }
        @Override public void close() throws Exception {
            if (!closed) { closed = true; Os.close(fd); }
        }
    }

    private static final class Budget {
        final Context context;
        final AtomicBoolean stop;
        final File root;
        final long proofLimit, byteLimit, reserve;
        File evidence, output;
        long last = -1000;
        Budget(Context context, AtomicBoolean stop, File root, long frames, long byteLimit) throws IOException {
            this.context = context; this.stop = stop; this.root = root; this.byteLimit = byteLimit;
            proofLimit = frames * HighProfilePlanes.SIGNATURE_BYTES;
            reserve = scratchBudget(frames, byteLimit);
        }
        void guard(boolean force) throws IOException {
            check(stop);
            long now = SystemClock.elapsedRealtime();
            if (!force && now - last < 1000) return;
            long out = output == null ? 0 : output.length();
            long proof = evidence == null ? 0 : evidence.length();
            if (out < 0 || out > byteLimit || proof < 0 || proof > proofLimit) throw bad("private job byte limit exceeded");
            long needed = reserve - out - proof;
            HighProfileCodecs.checkJob(context, stop, needed, out, byteLimit);
            if (root.getUsableSpace() < needed) throw bad("insufficient capacity for remaining stage");
            last = now;
        }
    }

    private static HighProfileCodecs.Candidate choose(int w, int h, HighProfileClock.Rate rate, boolean encoder,
                                                        int bitrate, String name, HighProfileCodecs.Lane lane) throws IOException {
        if (name == null || name.isEmpty() || lane == null) throw bad("explicit named codec required");
        java.util.List<HighProfileCodecs.Candidate> choices = lane == HighProfileCodecs.Lane.HARDWARE_ONLY
                ? HighProfileCodecs.candidates(w,h,rate,encoder,bitrate,false)
                : HighProfileCodecs.softwareOnlyCandidates(w,h,rate,encoder,bitrate);
        for (HighProfileCodecs.Candidate c : choices) if (name.equals(c.name)) return c;
        throw bad("requested named codec does not admit this profile on selected lane");
    }

    private static MediaExtractor open(OwnedFd file) throws IOException {
        MediaExtractor result = new MediaExtractor();
        try {
            result.setDataSource(file.fd, 0, file.initial.st_size);
            return result;
        } catch (IOException | RuntimeException e) { result.release(); throw e; }
    }

    private static MediaFormat track(MediaExtractor ex, int w, int h, HighProfileClock.Rate rate,
                                     long frames) throws IOException {
        return trackMode(ex,w,h,rate,frames,false);
    }
    private static MediaFormat trackMode(MediaExtractor ex,int w,int h,HighProfileClock.Rate rate,long frames,boolean paired) throws IOException {
        if(paired) {
            if(w!=1280||h!=720||!rate.integerNative()||rate.num!=30||frames<1||frames>96
                    ||ex.getTrackCount()!=2||ex.getDrmInitData()!=null) throw bad("unqualified paired track layout");
            HighPairFormat.requireStereoLc(ex.getTrackFormat(1));
        } else if (ex.getTrackCount() != 1 || ex.getDrmInitData() != null) throw bad("requires one unencrypted video track");
        MediaFormat f = ex.getTrackFormat(0);
        HighProfileCodecs.requireVideoOnlyTrack(new MediaFormat[]{f}, w, h, rate);
        long duration = f.containsKey(MediaFormat.KEY_DURATION) ? f.getLong(MediaFormat.KEY_DURATION) : -1;
        if (duration < 0 || duration > HighProfileClock.MAX_SECONDS * 1_000_000L + 1
                || Math.abs(duration - rate.boundaryUs(frames)) > 1) throw bad("declared duration disagrees with frame grid");
        return f;
    }

    private static void verifyDecoderFormat(MediaFormat f, int w, int h) throws IOException {
        if (f.getInteger(MediaFormat.KEY_WIDTH) != w || f.getInteger(MediaFormat.KEY_HEIGHT) != h
                || f.getInteger(MediaFormat.KEY_COLOR_STANDARD) != MediaFormat.COLOR_STANDARD_BT709
                || f.getInteger(MediaFormat.KEY_COLOR_TRANSFER) != MediaFormat.COLOR_TRANSFER_SDR_VIDEO
                || f.getInteger(MediaFormat.KEY_COLOR_RANGE) != MediaFormat.COLOR_RANGE_LIMITED
                || f.containsKey(MediaFormat.KEY_HDR_STATIC_INFO) || f.containsKey(MediaFormat.KEY_HDR10_PLUS_INFO))
            throw bad("actual decoder format differs");
    }

    private static void imagePixels(Image image, int w, int h, byte[] packed, boolean write) throws IOException {
        if (image == null || image.getFormat() != ImageFormat.YUV_420_888 || image.getPlanes().length != 3
                || image.getWidth() < w || image.getHeight() < h || !new Rect(0,0,w,h).equals(image.getCropRect())
                || packed.length != HighProfileClock.yuvBytes(w,h)) throw bad("qualified flexible YUV image unavailable");
        for (int k = 0; k < 3; k++) {
            int pw = k == 0 ? w : w / 2, ph = k == 0 ? h : h / 2;
            int offset = k == 0 ? 0 : w*h + (k-1)*w*h/4;
            Image.Plane p = image.getPlanes()[k];
            if (k == 0 && p.getPixelStride() != 1) throw bad("invalid luma stride");
            if (write) HighProfilePlanes.write(p.getBuffer(), pw, ph, p.getRowStride(), p.getPixelStride(), packed, offset);
            else HighProfilePlanes.read(p.getBuffer(), pw, ph, p.getRowStride(), p.getPixelStride(), packed, offset);
        }
    }

    private interface FrameConsumer { void frame(long ordinal, Image image) throws Exception; }

    private static void decode(OwnedFd file, int w, int h, HighProfileClock.Rate rate, long frames,
                               String decoderName, Budget budget, HighProfileCodecs.Lane lane, FrameConsumer consumer) throws Exception {
        decodeMode(file,w,h,rate,frames,decoderName,budget,lane,consumer,false);
    }
    private static void decodeMode(OwnedFd file,int w,int h,HighProfileClock.Rate rate,long frames,
                                   String decoderName,Budget budget,HighProfileCodecs.Lane lane,FrameConsumer consumer,boolean paired) throws Exception {
        MediaExtractor ex = open(file);
        MediaCodec codec = null;
        boolean started = false;
        try {
            MediaFormat f = trackMode(ex, w, h, rate, frames,paired);
            f.setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Flexible);
            codec = MediaCodec.createByCodecName(decoderName);
            if (!decoderName.equals(codec.getName()) || !HighProfileCodecs.matchesIdentity(codec.getCodecInfo(), false, lane)
                    || !codec.getCodecInfo().getCapabilitiesForType(HighProfileCodecs.MIME)
                    .isFormatSupported(f)) throw bad("selected decoder cannot configure this actual source");
            ex.selectTrack(0);
            codec.configure(f, null, null, 0);
            codec.start();
            started = true;
            HighProfileClock.FrameProof proof = new HighProfileClock.FrameProof(rate, frames);
            BitSet samples = new BitSet((int)frames);
            long packets = 0, decoded = 0, last = SystemClock.elapsedRealtime();
            boolean inputDone = false, outputDone = false, formatSeen = false;
            MediaCodec.BufferInfo info = new MediaCodec.BufferInfo();
            while (!outputDone) {
                budget.guard(false);
                boolean progress = false;
                if (!inputDone) {
                    int i = codec.dequeueInputBuffer(WAIT_US);
                    if (i >= 0) {
                        long n = ex.getSampleSize();
                        if (n < 0) {
                            codec.queueInputBuffer(i, 0, 0, rate.boundaryUs(frames), MediaCodec.BUFFER_FLAG_END_OF_STREAM);
                            inputDone = true;
                        } else {
                            ByteBuffer b = codec.getInputBuffer(i);
                            long pts = ex.getSampleTime(), index = rate.ordinal(pts);
                            int flags = ex.getSampleFlags();
                            if (b == null || n < 1 || n > MAX_PACKET || n > b.capacity()
                                    || (flags & (MediaExtractor.SAMPLE_FLAG_ENCRYPTED | MediaExtractor.SAMPLE_FLAG_PARTIAL_FRAME)) != 0
                                    || index >= frames || samples.get((int)index) || packets >= frames)
                                throw bad("invalid, duplicated, oversized or encrypted input sample");
                            b.clear();
                            if (ex.readSampleData(b, 0) != n) throw bad("truncated sample");
                            codec.queueInputBuffer(i, 0, (int)n, pts, 0);
                            samples.set((int)index);
                            packets++;
                            ex.advance();
                        }
                        progress = true;
                    }
                }
                int i = codec.dequeueOutputBuffer(info, WAIT_US);
                if (i == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                    verifyDecoderFormat(codec.getOutputFormat(), w, h);
                    formatSeen = true;
                    progress = true;
                } else if (i >= 0) {
                    try {
                        if (info.size > 0 && (info.flags & MediaCodec.BUFFER_FLAG_CODEC_CONFIG) == 0) {
                            if (!formatSeen) throw bad("missing actual decoder format");
                            proof.accept(info.presentationTimeUs);
                            try (Image image = codec.getOutputImage(i)) {
                                // Check every frame, including trimmed-out pixels' layout.
                                if (image == null || image.getFormat() != ImageFormat.YUV_420_888
                                        || image.getPlanes().length != 3 || image.getWidth() < w || image.getHeight() < h
                                        || !new Rect(0,0,w,h).equals(image.getCropRect())) throw bad("decoded frame geometry");
                                for (int k = 0; k < 3; k++) {
                                    Image.Plane p = image.getPlanes()[k];
                                    if (k == 0 && p.getPixelStride() != 1) throw bad("luma stride");
                                    HighProfilePlanes.validate(p.getBuffer(), k == 0 ? w : w/2,
                                            k == 0 ? h : h/2, p.getRowStride(), p.getPixelStride());
                                }
                                consumer.frame(decoded, image);
                            }
                            decoded++;
                        }
                        outputDone = (info.flags & MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0;
                    } finally { codec.releaseOutputBuffer(i, false); }
                    progress = true;
                }
                if (progress) last = SystemClock.elapsedRealtime(); else stalled(last);
            }
            if (!inputDone || packets != frames || decoded != frames || samples.cardinality() != frames)
                throw bad("input/decoded frame count differs");
            proof.finish();
        } finally {
            try { if (codec != null) { try { if (started) codec.stop(); } finally { codec.release(); } } }
            finally { ex.release(); }
        }
    }

    private static final class Encoder implements AutoCloseable {
        final HighProfileClock.Rate rate;
        final long frames, limit;
        final int w, h;
        final Budget budget;
        final HighProfileClock.FrameProof proof;
        MediaCodec codec;
        MediaMuxer mux;
        boolean started, muxStarted, eos;
        int track = -1;
        long submitted, emitted, bytes;
        Encoder(FileDescriptor out, int w, int h, HighProfileClock.Rate rate, long frames, int bitrate,
                long limit, String name, Budget budget, HighProfileCodecs.Lane lane) throws Exception {
            this.w = w; this.h = h; this.rate = rate; this.frames = frames; this.limit = limit;
            this.budget = budget; this.proof = new HighProfileClock.FrameProof(rate, frames);
            MediaFormat f = MediaFormat.createVideoFormat(HighProfileCodecs.MIME, w, h);
            f.setInteger(MediaFormat.KEY_FRAME_RATE, (int)rate.num);
            f.setInteger(MediaFormat.KEY_BIT_RATE, bitrate);
            f.setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 2);
            f.setInteger(MediaFormat.KEY_MAX_B_FRAMES, 0);
            f.setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Flexible);
            f.setInteger(MediaFormat.KEY_COLOR_STANDARD, MediaFormat.COLOR_STANDARD_BT709);
            f.setInteger(MediaFormat.KEY_COLOR_TRANSFER, MediaFormat.COLOR_TRANSFER_SDR_VIDEO);
            f.setInteger(MediaFormat.KEY_COLOR_RANGE, MediaFormat.COLOR_RANGE_LIMITED);
            try {
                codec = MediaCodec.createByCodecName(name);
                if (!name.equals(codec.getName()) || !HighProfileCodecs.matchesIdentity(codec.getCodecInfo(), true, lane)
                        || !codec.getCodecInfo().getCapabilitiesForType(HighProfileCodecs.MIME)
                        .isFormatSupported(f)) throw bad("named encoder cannot configure");
                codec.configure(f, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE);
                codec.start();
                started = true;
                mux = new MediaMuxer(out, MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4);
            } catch (Exception | Error e) { try { close(); } catch (Exception c) { e.addSuppressed(c); } throw e; }
        }

        private boolean drain(long wait) throws Exception {
            budget.guard(false);
            MediaCodec.BufferInfo info = new MediaCodec.BufferInfo();
            int i = codec.dequeueOutputBuffer(info, wait);
            if (i == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                if (muxStarted) throw bad("encoder changed output format");
                MediaFormat f = codec.getOutputFormat();
                HighProfileCodecs.requireVideoOnlyTrack(new MediaFormat[]{f}, w, h, rate);
                track = mux.addTrack(f);
                mux.start();
                muxStarted = true;
                return true;
            }
            if (i < 0) return false;
            try {
                boolean end = (info.flags & MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0;
                if ((info.flags & MediaCodec.BUFFER_FLAG_PARTIAL_FRAME) != 0) throw bad("partial encoder packet");
                if (info.size > 0 && (info.flags & MediaCodec.BUFFER_FLAG_CODEC_CONFIG) == 0) {
                    ByteBuffer b = codec.getOutputBuffer(i);
                    if (!muxStarted || b == null || info.size > MAX_PACKET || info.offset < 0
                            || (long)info.offset + info.size > b.capacity() || info.size > limit - bytes
                            || emitted >= submitted) throw bad("encoder packet bounds or unexpected packet");
                    proof.accept(info.presentationTimeUs);
                    if (emitted == 0 && (info.flags & MediaCodec.BUFFER_FLAG_KEY_FRAME) == 0)
                        throw bad("encoded opening sample is not independently decodable");
                    info.presentationTimeUs = rate.boundaryUs(emitted);
                    info.flags &= ~MediaCodec.BUFFER_FLAG_END_OF_STREAM;
                    b.limit(info.offset + info.size);
                    b.position(info.offset);
                    mux.writeSampleData(track, b, info);
                    emitted++;
                    bytes += info.size;
                }
                eos = end;
            } finally { codec.releaseOutputBuffer(i, false); }
            return true;
        }

        private int nextInput() throws Exception {
            long last = SystemClock.elapsedRealtime();
            while (true) {
                budget.guard(false);
                if (eos) throw bad("premature encoder end");
                int i = codec.dequeueInputBuffer(WAIT_US);
                if (i >= 0) return i;
                if (drain(WAIT_US)) last = SystemClock.elapsedRealtime(); else stalled(last);
            }
        }

        void frame(long ordinal, byte[] packed) throws Exception {
            if (ordinal != submitted || ordinal >= frames) throw bad("encoder frame order differs");
            int i = nextInput();
            try (Image image = codec.getInputImage(i)) { imagePixels(image, w, h, packed, true); }
            codec.queueInputBuffer(i, 0, packed.length, rate.boundaryUs(ordinal), 0);
            submitted++;
            drain(0);
        }

        void finish() throws Exception {
            if (submitted != frames) throw bad("selected input incomplete");
            int i = nextInput();
            codec.queueInputBuffer(i, 0, 0, rate.boundaryUs(frames), MediaCodec.BUFFER_FLAG_END_OF_STREAM);
            long last = SystemClock.elapsedRealtime();
            while (!eos) {
                if (drain(WAIT_US)) last = SystemClock.elapsedRealtime(); else stalled(last);
            }
            if (!muxStarted || emitted != submitted) throw bad("encoded frame count differs");
            proof.finish();
            // Explicit final sample boundary (MP4 muxer EOS sample). The independent
            // track-duration gate rejects devices that round or ignore this boundary.
            MediaCodec.BufferInfo lastSample = new MediaCodec.BufferInfo();
            lastSample.set(0, 0, rate.boundaryUs(frames), MediaCodec.BUFFER_FLAG_END_OF_STREAM);
            mux.writeSampleData(track, ByteBuffer.allocateDirect(0), lastSample);
            mux.stop();
            muxStarted = false;
        }

        @Override public void close() throws Exception {
            try {
                if (codec != null) {
                    try { if (started) codec.stop(); } finally { codec.release(); }
                }
            } finally {
                if (mux != null) {
                    try { if (muxStarted) mux.stop(); } finally { mux.release(); }
                }
            }
        }
    }
}
