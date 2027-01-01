# Short paired A/V stereo-position qualification candidate

Private shared renderer experiment only. No new public route, native storage,
UI, installer, decoder admission, default audio path or Android integration.
The previously verified neutral linked pair remains unchanged.

## Audio model

The existing open `spatialaudio` point-emitter model intentionally folds stereo
to a mono emitter; using it on linked stereo without explicit agreement can
cancel opposite-phase material. This separate model instead preserves each
original stereo channel and applies sample-clocked horizontal balance and
attenuation. This is useful for animated left/right stereo positioning; it is
not measured binaural HRTF, elevation/distance localization, surround audio,
Dolby Atmos, or a new claim about speakers/headphones.

An explicitly selected, canonical `cut-stereo-position-balance-v1` path has
1–8 keys, starting at selected sample 0, strictly increasing on the exact
48 kHz selected interval. Pan is -750..750 permille and gain is 250..1000
permille. No hard mute, boost, arbitrary plugins, unqualified audio speed or
fold-down. A completely neutral path refuses and leaves the neutral path
separate. The saved neutral document still must satisfy the existing bounded
720p30 one-original H.264 plus stereo AAC profile (at most 120 input frames,
4 MiB original). No visual effect authored in the source timeline is ignored.

At each key, independent left/right coefficients are the product of gain and
balance, each in [62500, 1000000] with integer denominator 1000000.
Positive pan attenuates only L, negative pan only R. Between consecutive
keys, interpolate the two channel coefficients linearly in selected sample
time; hold the final key. Round signed sample products to nearest, ties away
from zero. No crossfeed, delay, swap or cross-channel addition. Original zero
samples remain zero; coefficient never intentionally mutes a channel. Extremely quiet individual
values can still quantize to zero, but any originally nonzero channel that
vanishes for the whole selection is explicitly rejected (dry DSP and AAC). Full-scale PCM cannot exceed its original peak or clip in the integer DSP.
Before AAC encoding, reject positioned peaks above 30,000 PCM16 units rather
than normalizing or limiting them; require actual final presented AAC decode
to avoid either saturation endpoint and retain meaningful channel content.
This is a digital bound, not an analog or codec-overload guarantee. Preserve exact selected sample count/time; no authored
tail. Track source and position-path SHA256 separately, and preserve exact
dry and positioned PCM SHA256, nonzero counts, per-channel peak and coefficient
bounds.

## Evidence pipeline and integration boundary

1. Caller supplies the same independently admitted immutable original
   path/handle and exact 720p30 linked plan as the neutral renderer. The
   source AAC edit list, track inventory, frame clocks, raw/presented stereo
   count and priming relationship are checked by the existing paired core.
2. Write dry canonical PCM WAV through a bounded writer; transform into
   a separately bounded canonical WAV. Verify header, exact dry digest,
   half-open selected sample count, EOF and no clipping/meaningful lost
   channel. Path is cloned and digest-pinned before work; failed/partial
   writes are never qualified.
3. The existing short paired renderer accepts the positioned WAV through
   stdin. Encodes and finalizes MP4 through bounded forward-only stdout/Go
   writer, not a mutable encoder output pathname.
4. Rehash the exact bounded immutable original and output read handles before
   and after media verification, re-decode the actual original selection, replay the positional transform,
   and verify exact dry/positioned digests. Existing final paired proof checks
   stored/presented RGB equality and source pixel fidelity plus independently
   decoded stereo and AAC edit lists, packet/sample clocks and
   expected priming/padding. Compare AAC to the positioned reference, not the
   unmodified dry reference. A separate independent fixture oracle compares
   every wet PCM16 value against direct source-decoded sample offsets and
   continuous coefficient interpolation, both channels' actual AAC
   per-picture-frame timing/correlation/gain and actual selected video markers.
5. A future native adapter must use two pinned private WAV stages and one
   protected output stage, reserve both PCM sizes plus output/metadata
   allowance, independently rehash source/receipt and path/document scope
   before atomic non-replace publication. On all failures/cancellation discard
   unfinished stages only; never modify source or prior export. Only then can
   exact typed path storage, current authenticated revision, preview/editor
   controls or installed qualification be considered. This shared test is
   not that adapter.

## Tests

Use Go 1.27.5 and the same absolute local FFmpeg/FFprobe executables qualified
for existing paired tests:

    go test -race -count=1 -v -run '^TestPairedStereoPosition' ./streammedia

Unit cases reject ambiguous/neutral/boost/hard mute path, meaningful entire
channel loss (including quantization-to-zero), changed authored
video/audio state, mutable path, malformed/short/extra or wrong-digest PCM,
failed bounded writes and cancellation. Full-scale opposite-phase dry signals
stay distinguishable as separate positioned channels rather than summing to
silence. The actual tests exercise synthetic frame markers and two unrelated
chirps, 40 output frames / 64,000 stereo pairs and 16 / 25,600 with the same
exact 1024 AAC priming and respective 512/0 terminal padding. Independent
comparison maximum error: 1 PCM16 unit; worst per-frame
actual AAC correlation 0.984281 and 0.971615 respectively. Actual decoded
peaks: 14,024/6,012 and 12,834/5,869; no presented saturation endpoint.
Full stored/presented RGB comparisons: 221,184,000 and 88,473,600.
These are synthetic actual media qualification on the shared Linux path only.
No multi-hour runs or UHD material; native/device qualification is outstanding.
