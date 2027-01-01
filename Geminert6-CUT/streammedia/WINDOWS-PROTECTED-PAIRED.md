# Protected Windows linked A/V trim: qualification candidate

This is a software-rendering **core**, not a released, installed or authenticated editor feature. It does not enable a launcher, change an existing rendering path, or fall back to a silent video. No Apple or Android surface is changed.

## What is admitted

One original MP4 with exactly two streams: H.264, stream 0, progressive 1280×720 at 30 fps, 8-bit SDR BT.709, square pixels, zero rotation; AAC-LC, stream 1, 48 kHz stereo. The saved document must describe **one physical asset with both streams**, two enabled clips with the same nonempty link-group, the same frame-aligned source trim, and zero timeline start. The first output frame can come from a non-keyframe. Every video frame corresponds to 1,600 stereo sample pairs. The interval is inclusive at the start and exclusive at the end.

Deliberate qualification restrictions: 1–120 source frames, 4 MiB original, fragment and output ceilings; 30,000-tick video and 240,000-tick movie clocks, one exact media edit per track and the proven 1,024-sample AAC priming convention. This rejects many otherwise valid consumer MP4s. Only neutral geometry, grade and audio settings, one linked pair, and no captions are accepted. It does not consume the separate-derivative import route, mix tracks, support LUTs or spatial audio together with this export, or claim 4K/240/Wide/HDR support.

## Data path

1. Snapshot and hash the validated saved timeline. Bind workspace, current edit/caption revision, common asset ID, authorized original and source-receipt digests. The host must hold its authenticated revision gate and re-read current values at publication.
2. Open both independently verified original and receipt with the existing protected NTFS lease. On that pinned original, verify actual track inventory, packet clocks, decoded frame clocks, AAC edit lists, stereo duration and raw-vs-presented AAC readback. Compare every stereo pair after exactly 1,024 raw decoder-priming pairs. Select the precise subrange, excluding terminal padding, into a protected canonical WAV stage; no external tool gets a writable filename.
3. Feed the sealed PCM into the encoder through stdin. FFmpeg emits a bounded encoded fragment to stdout. A narrow Go finalizer uses the fresh fragment's codec descriptions and access units, identifies their in-file offsets and clocks, and writes a conventional (nonfragmented) MP4 sequentially to the capped Windows export handle. There is no arbitrary input-atom passthrough, writable FFmpeg output pathname or public spool.
4. Before commit, independently probe the sealed export in stored and presented modes, inspect the ISO-BMFF edits and every AAC packet, compare stereo samples and per-channel fidelity with the reference, compare all RGB values against the corresponding original frame with lossy bounds, and require exact stored/presented output RGB equality. Reports distinguish decoded output identity from source fidelity.
5. Publish via the existing same-volume, non-replacing directory commit. Changes to document/revision/original/receipt or cancellation reject publication. A failure never deletes the original or an existing committed export.

## Metadata capture hardening

The shared media metadata receiver exposes only a bounded Write method and uses a private capacity-limited slice. This avoids an inherited io.Copy/ReadFrom fast path bypass without changing successful ordinary metadata. TestLimitedCaptureCopyContract tests exact, zero, and overflowing copies. TestActualLimitedCaptureFFprobeStdout uses real packet and decoded frame metadata for the synthetic source: its 99,726-byte Linux document is refused at 8 KiB, 64 KiB and one byte below its exact size; the exact size is accepted byte-for-byte. The Windows-only qualification step additionally requires both named tests and the package pass with no skips.

## Automated evidence

Synthetic frame markers and different per-channel frequency sweeps, encoded by an independent conventional FFmpeg muxer through an inherited fixture handle. An additional oracle decodes both complete presentations and checks a different picture marker and the stereo alignment for each frame, without consulting CUT's own render report.

| Source interval, frames | Output frames | Presented stereo pairs | Decoder priming | Terminal padding | RGB comparisons |
| --- | ---: | ---: | ---: | ---: | ---: |
| [5,45) | 40 | 64,000 | 1,024 | 512 | 221,184,000 |
| [16,32) | 16 | 25,600 | 1,024 | 0 | 88,473,600 |

The Linux shared test rejects a deliberately shifted visual reference, swapped stereo channels, missing audio, a truncated/malformed or over-budget mux input, a failed bounded writer and an already cancelled job. Admission tests reject hidden or detached tracks, extra catalog entries, alignment/clock mismatches, effects and omitted audio. Windows-specific tests additionally require close/abort after cancellation, stale scope and source/receipt refusals, no-replace publication, unchanged original/previous export and locked media handles.

## How to qualify

Run from `Geminert6-CUT` with Go 1.27.5, `GOWORK` pointing to its `go.work`, and `CUT_TEST_FFMPEG` / `CUT_TEST_FFPROBE` set to absolute trusted executables. Without those paths the media tests **skip**, not pass.

- Actual shared pipeline: `go test -count=1 -race -run '^TestNativePaired' ./streammedia`.
- Native Windows 64-bit, physical local NTFS or supported CI runner: `go test -short=false -count=1 -race -timeout 8m -run '^TestWindowsNativeProtectedPaired720p30$' ./streammedia`. The additional step in the existing manual Windows qualification workflow pins the dispatch commit and media archive, and requires the named test and package to pass with no skip.
- Native Windows CI is **required separately**. A successful Linux export, cross-compilation for Windows x64/ARM64, and green existing Windows silent/effects tests do not qualify this native paired path. Even a native core pass does not certify an HTTP endpoint, installer, physical device, arbitrary input files or hardware encoder.

Next integration boundary: an authenticated importer that confirms/binds the two streams from an authorized original; atomic linked edit/reopen; explicit protected endpoint; installed end-to-end acceptance. The ordinary launcher must remain unchanged until its corresponding gates pass.
