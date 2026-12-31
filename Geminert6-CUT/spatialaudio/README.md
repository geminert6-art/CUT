# CUT headphone spatial renderer

`cut-headphone-analytic-v1` renders the selected source as a moving point in
a **normal two-channel headphone mix** that can be included in an ordinary
stereo export. All DSP runs locally and offline. This is an analytical
binaural approximation, not a measured HRTF, personalized calibration, head
tracking, speaker virtualization, surround-channel encoding, or Dolby Atmos.
In particular, front/back and elevation cues are much less reliable than
left/right position. Headphones with left and right channels correctly set
are recommended; loudspeaker crosstalk can weaken the effect.

## Integration

```go
keys := []spatialaudio.Keyframe{
    {Sample: 0,     Position: spatialaudio.Position{AzimuthMilliDeg: -90000, DistanceMM: 1000}},
    {Sample: 47999, Position: spatialaudio.Position{AzimuthMilliDeg:  90000, DistanceMM: 2000}},
}
renderer, err := spatialaudio.New(48000, keys) // one-second selection
if err != nil { return err }
// Call once per contiguous block from the source. No internal system audio.
if err := renderer.ProcessStereoLE(block); err != nil { return err }
// After the *whole* selection has been processed, require renderer.Finish().
```

Signed 16-bit little-endian stereo PCM, 48 kHz. Enable this only for explicit
point emitters: `ProcessStereoLE` folds stereo to mono with a toward-zero
integer mean before generating a stereo field (anti-phase material can cancel).
Neutral stereo clips must bypass the spatial processor unchanged. Separate dry
stereo channels can be authored as separate emitters when appropriate. For
original mono, `ProcessMono(dstStereo, srcMono)` writes exactly one stereo pair
per sample, with non-overlapping buffers. Apply ordinary track gain/fades and
mix headroom checks after rendering each emitter, not by summing already
clipped output. Use the same model for export and monitored preview. The API
does not configure platform audio devices or promise native app compatibility.

Renderer state belongs to one clip and one render. A path starts at selected
sample 0 and has at most 256 strictly increasing sample indices below the clip
length, all validated before playback. Azimuth: -180°..+180° (0 front,
+90 right, +/-180 rear). Elevation: -90° below..+90° above. Distance: 1..100 m.
Angles are integer millidegrees; distance is integer millimetres.
Rendering compiles the path independently of later changes to the input slice.
Each consecutive key pair linearly interpolates *ear parameters* (not world
coordinates); the last key is held. For an orbit or a chosen trajectory, use
intermediate keys. Output length is exactly the selected clip, with zero history
before sample 0 and no automatic tail beyond the end. An editor can choose to
author explicit silence for a tail. Seeking does not need to restart a long
clip: `NewAt(samples, keys, at, preceding)` requires **exactly**
`min(at, 34)` previous raw mono samples, in chronological order. It produces
bit-identical output to sequential decoding for the same source. A control or
trim changing the source selection must rebase the keys and history explicitly.
A clip can span four hours on the sample clock; that bound is not a whole-app
four-hour export certification.

## How it sounds

For azimuth A, elevation E, define side `s=sin(A)cos(E)`, front `f=cos(A)cos(E)`,
up `u=sin(E)`. For each ear, `t=s` on the right and `t=-s` on the left;
`near=max(t,0)` and `far=max(-t,0)`.

* Delay the far ear by `32*far` samples (0 to 0.667 ms), with fractional
  interpolation. There is no whole-source propagation delay or room model.
* Relative gain is approximately `(1/sqrt(2)+0.24*near-0.35*far)/distanceMetres`.
  Thus the center is about -3 dB per ear, and the near ear never exceeds unity.
* Apply a gentle weighted average with the preceding delayed sample. Its
  weight is approximately `0.125*max(-f,0)+0.1*max(-u,0)+0.035*max(u,0)+0.25*far`.
  These deliberately mild spectral variations are not measured ear transfer functions.

All production sample math is fixed-point integer, using a pinned quarter-wave
table with millidegree interpolation. A 64-sample ring and compiled key track
are the only persistent working data; there are no block-size-dependent filters,
locks, allocations per block, network calls or third-party runtime libraries.

## Verification

Run `go test -race -v ./spatialaudio`. Tests cover independent continuous
reference comparison, left/right mirrored impulses including fractional arrival,
distance attenuation, direction color, full-scale headroom, opposite-phase
fold-down, block-split and seek equality, exact zero/terminal boundaries, bad
automation and inputs, one-minute moving synthetic signal with a pinned hash,
and fixed-size processing allocations. The four-hour test checks the exact last
two samples and tail behavior, not a full four-hour recording. These tests do
not certify headphone localization for every listener or Android/Windows
hardware. No recordings, song excerpts, proprietary sound assets or licenses
are needed.

Verified for this revision in the cloud: all nine groups passed under the Go
race detector (97.2% statement coverage), including 270,468 oracle comparisons
over 198 poses (maximum error: 2 PCM16 units). A unit test rendered **2,880,000
actual stereo sample pairs** for a one-minute moving 440 Hz synthetic probe,
SHA-256 `ad8144672b57f634bdae7196570307adfad04cad028391818cc1f0020df20a8c`.
The test binary also compiled for Windows x86-64 and Android ARM64. Those are
build checks, not evidence of native execution or headset listening tests.
