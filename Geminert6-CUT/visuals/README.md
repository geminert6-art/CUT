# CUT timeline observations

This is a tested development module for displaying **actual selected-media content** in CUT, not a standalone editor, new media engine, recording tool, or shipping codec adapter. It invokes the separately installed FFmpeg and ffprobe executables as local processes; none are included, and no paid tools, browser uploads, telemetry, or remote service are involved.

## Host boundary

The host resolves a current-project asset to its private immutable staged original and previously verified SHA-256 receipt. Never pass a path, protocol, argument, or executable selected through a browser request directly into this module.

```go
r, err := visuals.Generate(ctx, visuals.Tools{
    FFmpeg: configuredFFmpegAbsolutePath,
    FFprobe: configuredFFprobeAbsolutePath,
}, visuals.Request{
    Path:    privateOriginalAbsolutePath,
    SHA256:  verifiedOriginalDigest,
    // Optional nonzero bounded detail levels; omission selects defaults.
    Thumbnails: 24,
    WaveformBins: 512,
})
```

Encode `r` as JSON for the authenticated asset metadata route. Serve `r.JPEG` separately as `image/jpeg` from a fixed, authenticated asset sprite route. The JPEG is intentionally omitted from JSON.

- `frames`: exact admitted source frame count; `fps`: 30 (numeric). Source frame `i` has the exact presentation time i/30 seconds.
- `sprite`: actual JPEG width/height and `cells`, each with `frame,x,y,width,height` (pixel rect). Every tile is 120×68, with aspect-preserving letterboxing. Up to 48 evenly distributed source frames; max 8 columns × 6 rows. First/last frames are included when two or more cells are requested.
- `waveform`, when selected audio exists: `sampleRate` 48000, presentation `samples` per channel, actual `decodedSamples`, `channels` 1 or 2, `bins`, and `min[channel][bin]` / `max[channel][bin]` signed PCM16 extrema. Channel envelopes are separate; no phase cancellation caused by downmixing. Bin j covers sample indices [floor(j*samples/bins), floor((j+1)*samples/bins)). Both audio and video source origins are zero.
- The waveform reflects decoded PCM. For AAC only, the admitted ≤1024-sample terminal difference is aligned to the declared presentation span by trimming surplus decoder padding or zero-padding a short terminal span. The actual decoded count remains explicit. No-audio sources omit waveform entirely, not a fabricated set of peaks.

The host should cap aggregate concurrency/caches, verify current receipt availability before serving a cached result, scope cache by project+asset+digest, cancel obsolete requests, and never treat generated imagery or waveform as export-admission proof. This package writes no cache or persistent media files itself; all returned data is in memory. A failure returns no partial result.

## Limits and accuracy

The input is the application's already verified direct-import profile: one progressive, unrotated, square-pixel 8-bit H.264 Rec.709 30 fps CFR video, exact zero origin, up to 1920×1920 within 1080p area, with optional zero-origin 48kHz mono/stereo PCM16 or AAC. MOV/MP4 demuxing is forced regardless of staged filename; external QuickTime references are disabled and the protocol allowlist is local file/pipe only. No other media types or arbitrary user scripts/filters are admitted.

Receipt SHA-256, regular-file identity, size, and modification time are checked before and after tool work. The host must use immutable private staging; this is not an OS-level filesystem sandbox. Thumbnail decode selects exact presentation ticks after seeking just before the desired frame, groups adjacent targets, and refuses missing frames. Audio extrema are streaming rather than retaining a decoded PCM file. Max staged input 256 MiB; 18,000 video frames; 28,848,000 audio samples/channel; 48 tile cells; 2,048 bins; 1 MiB JPEG; independent 45-second deadline per generation. Relative media tool paths, malformed metadata, wrong receipts, excessive decoder output, cancellation and unsupported profiles fail without a fabricated picture. No claim of a hard subprocess RSS cap: individual FFmpeg allocations, dimensions, threads, output, and runtime are bounded, but FFmpeg itself remains a separately installed tool.

Browser-level actual UI, codecs and media permissions depend on the integrating host/platform. The test proof below is Linux development evidence only; Windows and macOS compile checks are not runtime support certification. Android/iOS adapters are not claimed.

## Reproduce

Go 1.23+; optional separately installed FFmpeg+ffprobe with development libx264/AAC encoders for actual generated fixture tests. Sources are generated locally by test code: five simple original color slates and non-musical asymmetric alignment pulses. No copyrighted asset or recording is needed.

```sh
go vet ./visuals
CUT_REQUIRE_VISUAL_TOOLS=1 CUT_VISUAL_LONG=1 go test -count=1 -v ./visuals
CUT_REQUIRE_VISUAL_TOOLS=1 go test -count=1 -race ./visuals
go test -run '^$' -bench BenchmarkStreamingPeaks120Seconds -benchmem -benchtime=3x ./visuals
```

The normal tests also run deterministic pure PCM/bin partition/bounds checks without the optional FFmpeg tools. Set `CUT_REQUIRE_VISUAL_TOOLS=1` to fail rather than skip actual-media tests if tools are missing. The explicit `CUT_VISUAL_LONG=1` includes the 120-second 720p fixture.

### Verified engineering checkpoint

Linux amd64, Go 1.27.5, FFmpeg/ffprobe 7.1.6 (local installed executables):

- Actual 150-frame local PCM source: grouped and distant seek thumbnails, every selected frame's independent expected slate color checked, JPEG geometry checked, 97 bin extrema compared against original PCM values for both channels, untouched source digest and no generator writes.
- Silent 60-frame input omits waveform. Actual AAC MP4 with video timebase 1/15360 matches sprite geometry and independently decoded PCM extrema. AAC presentation samples 240,000 vs actual 240,640, terminal padding trimmed.
- Invalid receipt, invalid content, relative path, symlink leaf and out-of-budget visual levels refused; canceled generation returns no data; a running FFmpeg process canceled with a 150 ms context deadline.
- Actual 120-second 1280×720 3,600-frame source at max detail (48 thumbnails, 2,048 bins): generation **1.790 s**, Go total allocations **4,540,936 bytes**, JPEG **14,427 bytes** in one measured cloud run. All actual image colors and independent PCM peaks passed.
- Pure streaming peak reduction benchmark over 120 s stereo PCM: **37.50 ms/op**, **82,122 B/op**, **9 allocations/op** (three iterations; Go only, not full FFmpeg subprocess performance/RSS).
- Uncached actual-media tests, race checks, vet passed. Windows amd64 and Darwin amd64/arm64 test binaries cross-compiled; not executed natively.

These are measurements from synthetic fixtures, not performance guarantees for worst-case footage or physical devices.
