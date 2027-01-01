package org.geminert6.cut;

import java.io.IOException;
import java.nio.ByteBuffer;
import java.util.Arrays;

/** Pure Java buffer and admission tests, not execution of Android codecs. */
public final class HighProfilePlanesTest {
    interface Attempt { void run() throws IOException; }
    static void check(boolean condition) { if (!condition) throw new AssertionError("unexpected value"); }
    static void reject(Attempt fn) throws IOException {
        try { fn.run(); } catch (IOException expected) { return; }
        throw new AssertionError("unsafe input accepted");
    }

    public static void main(String[] args) throws Exception {
        try{HighProfileVideoRenderer.renderCurveFixtureForQa(null,null,null,null,new java.util.concurrent.atomic.AtomicBoolean(),b->{throw new AssertionError();});throw new AssertionError("ordinary curve unexpectedly reachable");}
        catch(IOException e){check(e.getMessage().contains("separate QA look build required"));}
        try{HighProfileVideoRenderer.readCurveFixtureSwatches(null,null,null,new java.util.concurrent.atomic.AtomicBoolean());throw new AssertionError("ordinary curve decode unexpectedly reachable");}
        catch(IOException e){check(e.getMessage().contains("separate QA look build required"));}
        for (int stride : new int[]{1,2}) {
            ByteBuffer plane = ByteBuffer.allocate(100);
            byte[] pixels = new byte[20], result = new byte[20];
            for (int i = 0; i < pixels.length; i++) pixels[i] = (byte)(10 + i);
            for (int i = 0; i < 100; i++) plane.put(i, (byte)77);
            plane.position(3); plane.limit(90);
            HighProfilePlanes.write(plane, 5, 4, 13, stride, pixels, 0);
            check(plane.position() == 3 && plane.limit() == 90);
            HighProfilePlanes.read(plane, 5, 4, 13, stride, result, 0);
            check(Arrays.equals(pixels,result));
            for (int i = 0; i < plane.limit(); i++) {
                boolean target = false;
                for (int x = 0; x < 5; x++) for (int y = 0; y < 4; y++) target |= i == 3 + y * 13 + x * stride;
                if (!target) check(plane.get(i) == 77);
            }
            reject(() -> HighProfilePlanes.validate(plane, 5, 4, 4, stride));
            reject(() -> HighProfilePlanes.validate(plane, 5, 4, Integer.MAX_VALUE, stride));
            reject(() -> HighProfilePlanes.read(plane, 5, 4, 13, stride, result, 1));
            reject(() -> HighProfilePlanes.write(plane.asReadOnlyBuffer(), 5, 4, 13, stride, pixels, 0));
            plane.limit(12);
            reject(() -> HighProfilePlanes.validate(plane, 5, 4, 13, stride));
        }
        long cases = 0;
        for (int[] wh : new int[][]{{1280,720},{1920,1080},{3840,2160},{720,1280},{1080,1920},{2160,3840}}) {
            int w = wh[0], h = wh[1];
            byte[] frame = new byte[HighProfileClock.yuvBytes(w,h)], sig = new byte[432], wrong = new byte[432];
            Arrays.fill(frame, 0, w*h, (byte)50);
            Arrays.fill(frame, w*h, w*h*5/4, (byte)100);
            Arrays.fill(frame, w*h*5/4, frame.length, (byte)150);
            HighProfilePlanes.signature(frame,w,h,sig);
            for (int i=0;i<432;i++) check((sig[i]&255) == (i/144+1)*50);
            for (int i=0;i<432;i++) wrong[i]=(byte)(sig[i]+3);
            HighProfilePlanes.verify(sig,wrong);
            Arrays.fill(wrong,144,288,(byte)200);
            reject(() -> HighProfilePlanes.verify(sig,wrong));
            cases++;
        }
        HighProfileClock.Rate rate = new HighProfileClock.Rate(240,1);
        HighProfileVideoRenderer.validateRange(rate,3_456_000,0,3_456_000,1L<<36);
        reject(() -> HighProfileVideoRenderer.validateRange(rate,3_456_001,0,1,1));
        reject(() -> HighProfileVideoRenderer.validateRange(rate,3,2,2,1));
        reject(() -> HighProfileVideoRenderer.validateRange(rate,3,1,4,1));
        reject(() -> HighProfileVideoRenderer.validateRange(rate,3,0,3,Long.MAX_VALUE));
        check(HighProfileVideoRenderer.scratchBudget(3_456_000,1L<<36) ==
                (1L<<36)+3_456_000L*432+(128L<<20));
        reject(() -> HighProfileVideoRenderer.scratchBudget(Long.MAX_VALUE,1));
        System.out.println("PASS host-only: " + cases + " orientations, packed/strided planes, content and storage refusal.");
    }
}
