# Bounded static software composition

The high-profile timeline's exact visual edit plan has an encoded-output
adapter, separate from the direct cut and direct A/V adapters.
`streammedia.AdmitCompositeVideo` and `RenderCompositeVideo` currently
qualify a **silent** 1280×720 or 720×1280, 30 fps BT.709 SDR H.264 MP4.

## Scope and limits

- Exact output frame-grid project duration, up to 900 frames (30 seconds),
  up to 64 admitted placements, at most four simultaneous video layers.
- Up to 1080p (2,073,600 pixels, longest side ≤1920), already verified single
  H.264 video sources with progressive square-pixel 8-bit SDR BT.709
  YUV420, zero initial PTS, no metadata rotation, and a qualified integer
  constant frame rate. Source retiming and mixed source frame rates use the
  exact CFR ordinal mapping instead of a proxy. The user can rotate layers
  by quarter-turns even though rotated source metadata itself isn't admitted.
- Crop, contain/cover sizing, bounded translation and scale, static
  brightness/contrast/saturation, opacity and bottom-to-top layers; absent
  layers yield black. The current scaler uses nearest-neighbour reference
  sampling. No motion keyframes, transitions, audio mix or styled captions.
- Existing strict A/V adapter and captioned direct adapter remain separate.
  Audio clips (even muted), audio in the catalog, unqualified source
  geometry/profile, and a styled caption export request are rejected before
  processing. Future adapters must not silently strip these edits.
- Bounded by the caller's original-byte, decode-work, output-byte, clip and
  spool budgets, plus 1.2 billion visible layer pixels and 4 active layers.
  The lossless RGB reference uses 2,764,800 bytes per frame (about 2.49 GB
  at the maximum 30 seconds). The configured spool cap also covers the H.264
  intermediate. Low storage may limit rendering to substantially fewer frames.
  The entire job reserves its declared disk ceiling before opening originals.

## Evidence and publication

1. Match the original's receipt, byte count, SHA-256 and ordinary file
   identity. Verify its selected CFR clock and SDR stream metadata under
   both raw-storage and presented-frame interpretations.
2. Read trimmed source ordinals monotonically using original decoders; reuse
   the latest decoded frame when retiming repeats a source ordinal. Require
   the exact selected interval and decoder EOF. Maintain at most four
   active source frames and their geometry lookups, plus one output canvas.
3. Materialize the intended RGB reference in a fresh, owner-private job
   directory; encode bounded H.264 intermediates and mux without clobbering
   prior output. Intermediate and final file writes are exclusively owned.
4. Decode the final media independently in raw/presented modes. Check exact
   CFR stream evidence and compare **every sample of every frame** against
   a separately converted BT.709 YUV420 reference. The lossy
   H.264 gate allows at most 4 mean absolute code values per Y/U/V plane
   and 12 per-plane 16×16 tile. This is an encoding fidelity gate, not a
   claim of lossless RGB preservation.
5. Recheck the untouched originals, reference and final file identities and
   digests; delete intermediates; return an owner-cleaned verified result.
   Missing or changed source, cancelled, over-budget, or mismatching output
   fails without a result.

Synthetic regressions check actual decoded media against independent
fixture colors across all frames, including two source rates, retiming,
geometry/quarter-turn, grade/opacity, layer ordering and black gaps.
Portrait cover with textured media and additional transparent/offscreen
layers is verified against independently rendered two-layer decoded output.
Physical Windows/Android media compatibility and hardware acceleration
are separate qualification steps.
