package org.geminert6.cut;

import java.io.IOException;

/** Pure integer frame boundaries. Frame numbers are zero-based; end bounds are exclusive. */
final class HighProfileClock {
    static final long MAX_SECONDS = 4L * 60 * 60;
    static final long SR = 48_000;
    private static final long US = 1_000_000;
    private HighProfileClock() {}

    static IOException bad() { return new IOException("Outside the qualified high-profile clock or storage bound."); }

    static boolean nativeGeometry(int w, int h) {
        int wide = Math.max(w, h), shortSide = Math.min(w, h);
        return wide == 1280 && shortSide == 720 || wide == 1920 && shortSide == 1080
                || wide == 3840 && shortSide == 2160;
    }

    static int yuvBytes(int w, int h) throws IOException {
        if (!nativeGeometry(w, h)) throw bad();
        return (int)((long) w * h * 3 / 2);
    }

    static final class Rate {
        final long num, den;
        Rate(long numerator, long denominator) throws IOException {
            if (denominator < 1 || denominator > 1001 || numerator < denominator
                    || numerator > 240 * denominator || gcd(numerator, denominator) != 1) throw bad();
            this.num = numerator; this.den = denominator;
        }
        private static long gcd(long a, long b) {
            while (b != 0) { long r = a % b; a = b; b = r; }
            return a;
        }
        boolean integerNative() { return den == 1 && (num == 30 || num == 60 || num == 120 || num == 240); }
        long maxFrames() { return MAX_SECONDS * num / den; }
        long ticks(long ordinal) throws IOException {
            if (ordinal < 0 || ordinal > maxFrames()) throw bad();
            return ordinal * den;
        }
        /** Compute each boundary from the original index, not by summing rounded frame durations. */
        long boundaryUs(long ordinal) throws IOException {
            long t = ticks(ordinal);
            return t / num * US + t % num * US / num;
        }
        /** Nearest 48-kHz sample boundary, half up; not a claim of an audio renderer. */
        long boundarySamples(long ordinal) throws IOException {
            long t = ticks(ordinal);
            return t / num * SR + (2 * (t % num) * SR + num) / (2 * num);
        }
        long ordinal(long ptsUs) throws IOException {
            if (!integerNative() || ptsUs < 0 || ptsUs > MAX_SECONDS * US + 1) throw bad();
            long index = (ptsUs * num + US / 2) / US;
            if (Math.abs(ptsUs - boundaryUs(index)) > 1) throw bad();
            return index;
        }
    }

    /** For presentation-order decoded frames of a zero-origin stream, not encoded packet order. */
    static final class FrameProof {
        private final Rate rate;
        private final long count;
        private long next;
        private boolean failed, closed;
        FrameProof(Rate rate, long count) throws IOException {
            if (rate == null || !rate.integerNative() || count < 1 || count > rate.maxFrames()) throw bad();
            this.rate = rate; this.count = count;
        }
        void accept(long ptsUs) throws IOException {
            if (closed || failed || next >= count) { failed = true; throw bad(); }
            try { if (rate.ordinal(ptsUs) != next) throw bad(); }
            catch (IOException e) { failed = true; throw e; }
            next++;
        }
        void finish() throws IOException {
            if (closed || failed || next != count) { failed = true; throw bad(); }
            closed = true;
        }
    }
}
