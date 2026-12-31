# CUT high-profile engineering qualification

This is a development candidate, distinct from the published standard editor.
A test is evidence only for its actual fixture, platform, settings and duration.
It is not a claim of real-time 4K playback, every codec, an installed Windows
release, or physical Android qualification.

## Currently demonstrated

- Exact integer CFR sources and editable frame clocks; larger timeline arithmetic
  up to four hours at 240 FPS. Actual direct software 4K240 landscape and portrait
  input/output on short synthetic clips, plus a real six-frame styled A/V gate.
- Software streamed compositing: 720p/1080p/UHD landscape and portrait at qualified
  integer output rates 30/60/120/240. Actual 16 short wide profiles, 30-second
  synthetic 720p30, and actual browser 12-frame UHD240 clips with motion, LUT,
  open spatial stereo, and four visible styled caption frames in both orientations.
  Full stored/presented pixel evidence and exact audio presentation, without
  duration-sized RGB temporary files. Current composition work is bounded by
  canvas/layer/decode/caption budgets, not a promise of long-duration 4K240 effects.
- Real software unstyled direct A/V synthetic 1-, 5-, 10- and 15-minute 720p30
  render qualification. Fifteen minutes: 27,000 independently decoded frames,
  43,200,000 presented stereo pairs, exact terminal AAC padding, source hashes
  unchanged. Canonical WAV source ranges avoid a duplicate PCM spool. The
  separate streamed mix/replay candidate passed an actual six-minute export
  and byte-identical short layered spatial-audio mux; the editor uses it only
  for explicitly qualified canonical sources within the verified work limit.
- Accurate still program review at the selected playhead, not realtime playback.
  Actual UHD240 source PNG stills in both orientations matched independent decoded
  RGB bytes. Program frame review is bounded by source/decode work and can refuse
  very large originals; source monitor proxies are separately verified.
- Typed static crop, scale, fit, quarter-turn, color, opacity, multi-layer editing,
  exact motion keys and speed ramps, same-track crossfades with explicit overlap.
  Actual red/blue dissolve midpoint RGB (127,0,127), program preview and final
  output. No silent ripple or optical-flow claim.
- Original-preserving PNG/JPEG still/sticker import, with verified actual 8-bit
  straight alpha, logical hold and motion/grade/layer support. Browser proof
  verified opaque base, transparent sticker pixels and exact 50% colored alpha
  blend. No automatic EXIF orientation, HDR/ICC reinterpretation or APNG.
- Custom styled per-cue text, cue timing, size, position, color/opacity, outline,
  shadow, background and animation. Styled JSON, SRT/VTT (plain text timing
  and explicit formatting loss). The font/glyph/outline budget is qualified
  independently; unsupported glyphs or styles are explicit refusals.
- .cube 1D/3D and supported .3dl LUT interpretation, intensity and exact receipt.
  LUT is applied in display-encoded RGB before the clip color/opacity operation,
  and export is pinned to both source bytes and interpretation SHA. No HDR
  working-space or arbitrary external plug-in claim.
- Original-preserving separate audio normalization: selected PCM and MP3,
  AAC/M4A, FLAC, OGG or WAV to exact verified stereo PCM 48kHz derivative.
  Gain, balance, fades, overlap mixing and explicit clipping refusal.
  Open analytic headphone spatial placement/distance/movement is a mono-emitter
  approximation; not Dolby Atmos, measured HRTF, or surround bitstream support.
  Local beat/onset suggestions are not a guaranteed musical beat grid.
- Original-preserving video-only normalization from qualified H264/HEVC/VP9,
  MPEG4/AV1 sources in MOV/MP4, Matroska/WebM or AVI. Actual UHD240 VP9
  normalization both orientations, exact clock and independently decoded frame
  evidence. Untagged footage requires explicit limited-range BT.709 SDR
  confirmation; VFR, HDR, unsupported rotation, additional audio or other
  streams refuse rather than silently discard or alter the timeline.

## Platform gates

The ordinary Windows high-profile launcher remains disabled. The isolated
Windows internal protected storage/authorized original-import candidate has
Windows x64 and arm64 cross-builds and Linux regression results, but must
execute its NTFS storage and native software-fixture gates before claiming
native Windows support. Windows protected derivative/output transactions and
installed editor launch remain separate gates.

The Android experimental V2 video lab and instrumentation APK have built for
ARM64/x86-64. Independent synthetic fixture proof includes 720p30 and UHD240
motion+frame markers. The native emulator workflow is explicit owner-only
public standard CI; unsupported/skip cannot count as a pass. APK compilation
and fixture verification are not installed app, MediaCodec execution, 4K240
hardware, or physical phone certification.

## Tests and retention

Use the opt-in actual test fixtures and explicit local FFmpeg/FFprobe executables.
All test media is synthetic. No imported user media, personal files, credentials
or third-party media is needed for these gates. The source and review logs are
checkpointed separately from release artifacts. Published R0 remains unchanged
until a reviewed branch and explicit merge approval.

## Remaining boundary

Hour-scale actual video export, long complex wide compositions, full native
Windows/Android high-profile editing and installed-device acceptance are
separate from the current green cloud fixtures. Test real capabilities and
resource ceilings; do not raise a constant or accept a skipped test as proof.
