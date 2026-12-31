package org.geminert6.cut;

import java.io.IOException;
import java.nio.ByteBuffer;

/** Strict flexible 4:2:0 plane validation and reusable packed image operations. */
final class HighProfilePlanes {
    static final int SIGNATURE_BYTES = 16 * 9 * 3;
    private HighProfilePlanes() {}

    static void validate(ByteBuffer plane, int width, int height, int row, int pixel) throws IOException {
        if (plane == null || width < 1 || height < 1 || width > 3840 || height > 3840
                || pixel < 1 || pixel > 2 || row < 1) throw bad("plane layout");
        long span = (long)(width - 1) * pixel + 1;
        long end = plane.position() + (long)(height - 1) * row + span;
        if (span > row || end > plane.limit()) throw bad("plane bounds");
    }

    static void read(ByteBuffer plane, int width, int height, int row, int pixel, byte[] packed, int offset)
            throws IOException {
        copy(plane, width, height, row, pixel, packed, offset, false);
    }
    static void write(ByteBuffer plane, int width, int height, int row, int pixel, byte[] packed, int offset)
            throws IOException {
        copy(plane, width, height, row, pixel, packed, offset, true);
    }
    private static void copy(ByteBuffer plane, int width, int height, int row, int pixel,
                             byte[] packed, int offset, boolean write) throws IOException {
        validate(plane, width, height, row, pixel);
        if (packed == null || offset < 0 || (long)offset + (long)width * height > packed.length
                || (write && plane.isReadOnly())) throw bad("packed buffer");
        int start = plane.position();
        ByteBuffer b = plane.duplicate();
        for (int y = 0; y < height; y++) {
            int from = start + y * row, into = offset + y * width;
            if (pixel == 1) {
                b.position(from);
                if (write) b.put(packed, into, width); else b.get(packed, into, width);
            } else {
                for (int x = 0; x < width; x++) {
                    if (write) b.put(from + x * pixel, packed[into + x]);
                    else packed[into + x] = b.get(from + x * pixel);
                }
            }
        }
    }

    /** Bounded per-frame source/output content check, complementary to exact frame clocks. */
    static void signature(byte[] packed, int w, int h, byte[] sig) throws IOException {
        if (!HighProfileClock.nativeGeometry(w,h) || packed == null || packed.length != HighProfileClock.yuvBytes(w,h)
                || sig == null || sig.length != SIGNATURE_BYTES) throw bad("signature bounds");
        for (int k = 0; k < 3; k++) {
            int pw = k == 0 ? w : w / 2, ph = k == 0 ? h : h / 2;
            int offset = k == 0 ? 0 : w * h + (k - 1) * w * h / 4;
            for (int y = 0; y < 9; y++) for (int x = 0; x < 16; x++) {
                int sum = 0;
                for (int v = 0; v < 4; v++) for (int u = 0; u < 4; u++) {
                    int ix = (8*x + 2*u + 1) * pw / 128;
                    int iy = (8*y + 2*v + 1) * ph / 72;
                    sum += packed[offset + iy * pw + ix] & 255;
                }
                sig[k * 144 + y * 16 + x] = (byte)(sum / 16);
            }
        }
    }
    static void verify(byte[] expected, byte[] actual) throws IOException {
        if (expected == null || actual == null || expected.length != SIGNATURE_BYTES
                || actual.length != SIGNATURE_BYTES) throw bad("signature size");
        for (int k = 0; k < 3; k++) {
            int sum = 0, high = 0;
            for (int i = k * 144; i < (k + 1) * 144; i++) {
                int d = Math.abs((expected[i] & 255) - (actual[i] & 255));
                sum += d;
                if (d > 28) high++;
            }
            if (sum > 1440 || high > 20) throw bad("decoded frames differ from selected source");
        }
    }
    private static IOException bad(String why) { return new IOException("High-profile YUV: " + why); }
}
