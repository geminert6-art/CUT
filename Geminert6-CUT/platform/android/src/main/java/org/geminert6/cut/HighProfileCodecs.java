package org.geminert6.cut;

import android.content.Context;
import android.media.MediaCodecInfo;
import android.media.MediaCodecInfo.CodecCapabilities;
import android.media.MediaCodecInfo.VideoCapabilities;
import android.media.MediaCodecInfo.VideoCapabilities.PerformancePoint;
import android.media.MediaCodecList;
import android.media.MediaCodecInfo.CodecProfileLevel;
import android.media.MediaFormat;
import android.os.Build;
import android.os.PowerManager;
import java.io.File;
import java.io.IOException;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.concurrent.atomic.AtomicBoolean;

/** Candidate discovery only. No media is opened, no network or shared storage is used,
 * and no UI setting or R0 behavior changes. The same named codec must still be
 * configured, exercised and independently decoded on the device before qualifying it. */
final class HighProfileCodecs {
    static final String MIME = "video/avc";

    static final class Candidate {
        final String name;
        final int color;
        final boolean advertisedPerformancePoint;
        Candidate(String name, int color, boolean point) {
            this.name = name; this.color = color; this.advertisedPerformancePoint = point;
        }
    }

    static void validateRequest(int w, int h, HighProfileClock.Rate rate,
                                boolean encoder, int bitrate) throws IOException {
        if (!HighProfileClock.nativeGeometry(w, h) || rate == null || !rate.integerNative()
                || bitrate < 0 || (encoder && bitrate == 0)) throw HighProfileClock.bad();
    }

    static boolean usableIdentity(boolean wantEncoder, boolean encoder, boolean alias,
                                  boolean hardware, boolean software) {
        return wantEncoder == encoder && !alias && hardware && !software;
    }

    private static boolean contains(int[] values, int target) {
        if (values != null) for (int value : values) if (value == target) return true;
        return false;
    }

    static List<Candidate> candidates(int w, int h, HighProfileClock.Rate rate,
                                      boolean encoder, int bitrate, boolean surface) throws IOException {
        validateRequest(w, h, rate, encoder, bitrate);
        if (Build.VERSION.SDK_INT < 29) throw new IOException("Cannot identify hardware codecs before API 29.");
        int fps = (int)rate.num;
        // Byte-buffer path requires Image planes. No guessing the packing of vendor color formats.
        int color = surface ? CodecCapabilities.COLOR_FormatSurface : CodecCapabilities.COLOR_FormatYUV420Flexible;
        MediaFormat format = MediaFormat.createVideoFormat(MIME, w, h);
        format.setInteger(MediaFormat.KEY_FRAME_RATE, fps);
        format.setInteger(MediaFormat.KEY_COLOR_FORMAT, color);
        format.setInteger(MediaFormat.KEY_COLOR_STANDARD, MediaFormat.COLOR_STANDARD_BT709);
        format.setInteger(MediaFormat.KEY_COLOR_TRANSFER, MediaFormat.COLOR_TRANSFER_SDR_VIDEO);
        format.setInteger(MediaFormat.KEY_COLOR_RANGE, MediaFormat.COLOR_RANGE_LIMITED);
        if (encoder) {
            format.setInteger(MediaFormat.KEY_BIT_RATE, bitrate);
            format.setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 2);
            format.setInteger(MediaFormat.KEY_MAX_B_FRAMES, 0);
        }
        List<Candidate> result = new ArrayList<>();
        for (MediaCodecInfo codec : new MediaCodecList(MediaCodecList.REGULAR_CODECS).getCodecInfos()) {
            if (!usableIdentity(encoder, codec.isEncoder(), codec.isAlias(),
                    codec.isHardwareAccelerated(), codec.isSoftwareOnly())) continue;
            try {
                CodecCapabilities cap = codec.getCapabilitiesForType(MIME);
                VideoCapabilities video = cap.getVideoCapabilities();
                if (video == null || !video.areSizeAndRateSupported(w, h, fps)
                        || !contains(cap.colorFormats, color) || !cap.isFormatSupported(format)
                        || (encoder && !video.getBitrateRange().contains(bitrate))
                        || cap.isFeatureRequired(CodecCapabilities.FEATURE_SecurePlayback)
                        || cap.isFeatureRequired(CodecCapabilities.FEATURE_TunneledPlayback)) continue;
                boolean covered = false;
                List<PerformancePoint> points = video.getSupportedPerformancePoints();
                if (points != null) {
                    PerformancePoint requested = new PerformancePoint(w, h, fps);
                    for (PerformancePoint point : points) if (point.covers(requested)) { covered = true; break; }
                }
                result.add(new Candidate(codec.getName(), color, covered));
            } catch (IllegalArgumentException | IllegalStateException ignored) {
                // Unsupported MIME or inconsistent vendor metadata: skip this codec, not the guards.
            }
        }
        if (result.isEmpty()) throw new IOException("No hardware AVC codec advertises that exact video profile.");
        return Collections.unmodifiableList(result);
    }

    private static int optionalInt(MediaFormat f, String key, int fallback) {
        return f.containsKey(key) ? f.getInteger(key) : fallback;
    }

    /** Input descriptor gate. Caller supplies the complete track list of an already
     * opened private source. Never silently strip an audio/second-video/metadata track;
     * never infer dynamic range, rotation, cropping or timing from a filename.
     * Per-sample encryption and actual decoded frame clocks still require a separate pass. */
    static void requireVideoOnlyTrack(MediaFormat[] tracks, int w, int h, HighProfileClock.Rate rate)
            throws IOException {
        validateRequest(w, h, rate, false, 0);
        if (Build.VERSION.SDK_INT < 29 || tracks == null || tracks.length != 1 || tracks[0] == null)
            throw new IOException("High-profile candidate requires one video track only.");
        MediaFormat f = tracks[0];
        try {
            if (!MIME.equals(f.getString(MediaFormat.KEY_MIME))
                    || f.getInteger(MediaFormat.KEY_WIDTH) != w || f.getInteger(MediaFormat.KEY_HEIGHT) != h
                    || f.getInteger(MediaFormat.KEY_COLOR_STANDARD) != MediaFormat.COLOR_STANDARD_BT709
                    || f.getInteger(MediaFormat.KEY_COLOR_TRANSFER) != MediaFormat.COLOR_TRANSFER_SDR_VIDEO
                    || f.getInteger(MediaFormat.KEY_COLOR_RANGE) != MediaFormat.COLOR_RANGE_LIMITED
                    || f.containsKey(MediaFormat.KEY_HDR_STATIC_INFO) || f.containsKey(MediaFormat.KEY_HDR10_PLUS_INFO)
                    || optionalInt(f, MediaFormat.KEY_ROTATION, 0) != 0
                    || optionalInt(f, "crop-left", 0) != 0 || optionalInt(f, "crop-top", 0) != 0
                    || optionalInt(f, "crop-right", w - 1) != w - 1 || optionalInt(f, "crop-bottom", h - 1) != h - 1)
                throw new IOException("Requires unrotated, uncropped, limited-range Rec.709 SDR AVC video.");
            int sw = optionalInt(f, "sar-width", 1), sh = optionalInt(f, "sar-height", 1);
            if (sw <= 0 || sw != sh || f.containsKey("sar-width") != f.containsKey("sar-height"))
                throw new IOException("Non-square or incomplete pixel aspect ratio.");
            if (f.containsKey(MediaFormat.KEY_FRAME_RATE) && f.getNumber(MediaFormat.KEY_FRAME_RATE).doubleValue() != rate.num)
                throw new IOException("Declared frame rate differs from the selected native clock.");
            if (f.containsKey(MediaFormat.KEY_PROFILE)) {
                int p = f.getInteger(MediaFormat.KEY_PROFILE);
                if (p != CodecProfileLevel.AVCProfileBaseline && p != CodecProfileLevel.AVCProfileConstrainedBaseline
                        && p != CodecProfileLevel.AVCProfileMain && p != CodecProfileLevel.AVCProfileHigh
                        && p != CodecProfileLevel.AVCProfileConstrainedHigh)
                    throw new IOException("Source AVC profile is not admitted.");
            }
        } catch (ClassCastException | NullPointerException e) {
            throw new IOException("Missing or invalid source media metadata.", e);
        }
    }

    /** Check before staging, periodically between samples, and again before publishing.
     * The filesystem is chosen by Android, not from a caller-supplied path or URI. */
    static void checkJob(Context context, AtomicBoolean stop, long reserve, long written, long limit)
            throws IOException {
        if (stop == null || stop.get() || Thread.currentThread().isInterrupted()) throw new IOException("Cancelled");
        if (Build.VERSION.SDK_INT < 29 || context == null) throw new IOException("Unsupported platform");
        PowerManager power = (PowerManager)context.getSystemService(Context.POWER_SERVICE);
        if (power == null || power.getCurrentThermalStatus() >= PowerManager.THERMAL_STATUS_SEVERE)
            throw new IOException("High-profile rendering paused: thermal limit.");
        File dir = context.getFilesDir();
        if (reserve <= 0 || written < 0 || limit <= 0 || written > limit || dir == null
                || !dir.isDirectory() || dir.getUsableSpace() < reserve)
            throw new IOException("High-profile rendering stopped: private storage budget.");
    }

    private HighProfileCodecs() {}
}
