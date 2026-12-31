package org.geminert6.cut;

import java.io.IOException;

/** Host-only arithmetic and admission tests. These do not run a codec or certify a handset. */
public final class HighProfileClockTest {
    interface Attempt { void run() throws IOException; }
    private static void rejected(Attempt a) throws IOException {
        try { a.run(); } catch (IOException expected) { return; }
        throw new AssertionError("Accepted invalid input");
    }
    private static void check(boolean b) { if (!b) throw new AssertionError(); }

    public static void main(String[] ignored) throws Exception {
        long checked = 0;
        for (int fps : new int[]{30, 60, 120, 240}) {
            HighProfileClock.Rate rate = new HighProfileClock.Rate(fps, 1);
            long n = HighProfileClock.MAX_SECONDS * fps;
            HighProfileClock.FrameProof proof = new HighProfileClock.FrameProof(rate, n);
            for (long i = 0; i < n; i++) {
                long exactFloor = (i * 1_000_000L) / fps;
                check(rate.boundaryUs(i) == exactFloor);
                check(rate.boundarySamples(i) == i * (48_000 / fps));
                proof.accept((i * 1_000_000L + fps / 2) / fps);  // rounded rather than floored extractor
                checked++;
            }
            proof.finish();
            check(rate.maxFrames() == n && rate.boundaryUs(n) == 14_400_000_000L);
            check(rate.boundarySamples(n) == 691_200_000L);
            rejected(() -> rate.boundaryUs(n + 1));
            rejected(() -> rate.ordinal(rate.boundaryUs(1) + 2));
            rejected(() -> rate.ordinal(Long.MAX_VALUE));
            for (int[] wh : new int[][]{{1280,720},{1920,1080},{3840,2160},{720,1280},{1080,1920},{2160,3840}}) {
                HighProfileCodecs.validateRequest(wh[0], wh[1], rate, true, 8_000_000);
                check(HighProfileClock.yuvBytes(wh[0], wh[1]) == wh[0] * wh[1] * 3 / 2);
            }
        }
        HighProfileClock.Rate r = new HighProfileClock.Rate(30, 1);
        HighProfileClock.FrameProof missing = new HighProfileClock.FrameProof(r, 3);
        missing.accept(0); rejected(() -> missing.accept(r.boundaryUs(2))); rejected(missing::finish);
        HighProfileClock.FrameProof dup = new HighProfileClock.FrameProof(r, 2);
        dup.accept(0); rejected(() -> dup.accept(0)); rejected(() -> dup.accept(r.boundaryUs(1)));
        HighProfileClock.FrameProof extra = new HighProfileClock.FrameProof(r, 1);
        extra.accept(0); rejected(() -> extra.accept(r.boundaryUs(1))); rejected(extra::finish);
        HighProfileClock.FrameProof truncated = new HighProfileClock.FrameProof(r, 2);
        truncated.accept(0); rejected(truncated::finish);
        rejected(() -> new HighProfileClock.FrameProof(null, 1));
        rejected(() -> new HighProfileClock.FrameProof(r, 0));
        rejected(() -> new HighProfileClock.Rate(30000, 0));
        rejected(() -> new HighProfileClock.Rate(60, 2));
        rejected(() -> new HighProfileClock.Rate(Long.MAX_VALUE, Long.MAX_VALUE));
        rejected(() -> HighProfileCodecs.validateRequest(3840, 2160, r, true, 0));
        rejected(() -> HighProfileCodecs.validateRequest(4096, 2160, r, true, 20_000_000));
        rejected(() -> HighProfileCodecs.validateRequest(1920, 1080, new HighProfileClock.Rate(24,1), false, 0));
        HighProfileClock.Rate ntsc = new HighProfileClock.Rate(30000, 1001);
        check(ntsc.boundaryUs(3) == 100_100 && ntsc.boundarySamples(1) == 1602);
        check(ntsc.boundaryUs(ntsc.maxFrames()) <= 14_400_000_000L);
        rejected(() -> HighProfileCodecs.validateRequest(1920, 1080, ntsc, false, 0));
        check(HighProfileCodecs.usableIdentity(true,true,false,true,false));
        check(!HighProfileCodecs.usableIdentity(false,true,false,true,false));
        check(!HighProfileCodecs.usableIdentity(true,true,true,true,false));
        check(!HighProfileCodecs.usableIdentity(true,true,false,false,false));
        check(!HighProfileCodecs.usableIdentity(true,true,false,true,true));
        check(HighProfileCodecs.supportedSoftwareProfile(1280,720,r));
        check(!HighProfileCodecs.supportedSoftwareProfile(720,1280,r));
        check(!HighProfileCodecs.supportedSoftwareProfile(3840,2160,r));
        check(!HighProfileCodecs.supportedSoftwareProfile(1280,720,new HighProfileClock.Rate(60,1)));
        check(HighProfileCodecs.usableSoftwareIdentity("c2.android.avc.encoder",true,true,false,false,true));
        check(HighProfileCodecs.usableSoftwareIdentity("OMX.google.h264.decoder",false,false,false,false,true));
        check(!HighProfileCodecs.usableSoftwareIdentity("c2.android.avc.encoder",true,true,true,false,true));
        check(!HighProfileCodecs.usableSoftwareIdentity("c2.android.avc.encoder",true,true,false,true,true));
        check(!HighProfileCodecs.usableSoftwareIdentity("c2.android.avc.encoder",true,true,false,false,false));
        check(!HighProfileCodecs.usableSoftwareIdentity("c2.android.avc.decoder",true,true,false,false,true));
        check(!HighProfileCodecs.usableSoftwareIdentity("unreviewed.codec",true,true,false,false,true));
        System.out.println("PASS host: " + checked + " presentation timestamps, end bounds, admission refusals.");
    }
}
