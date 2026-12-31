# Still-image and sticker sources

An independently verified local PNG or JPEG can be an edit layer on any video track. It is an image, not a time-bearing media stream. Preserve the imported original and its authenticated host receipt; do not create or trust metadata from a filename or a user's claim about the file. The timeline only validates the supplied raster descriptor and editing placement. Byte validation, decoding, original SHA and RGBA SHA evidence, immutable storage and export must be handled by the separate still-image adapter.

## Source and clip representation

```json
{
  "op":"add-source",
  "source":{
    "assetId":"10000000-0000-4000-8000-000000001001",
    "still":{"format":"png","width":359,"height":239,"hasAlpha":true}
  }
}
```

The source must have `still` and **neither `video` nor `audio`**. Use `NewStillSource(assetID, metadata)` to construct this explicit classification. Format is lowercase `png` or `jpeg`. Width/height may be odd or as little as one pixel; the long edge is ≤3840 and short edge ≤2160, in either orientation. `hasAlpha` describes actual decoded transparent or semitransparent pixels (alpha below 255), not the mere presence of an alpha channel. JPEG cannot have alpha. Image metadata must come from the qualified decoder's coded-orientation, SDR RGBA8 interpretation.

Insert an ordinary video clip selecting a positive hold interval of up to 30 seconds. Example: five seconds at project start.

```json
{
  "op":"insert-clip",
  "trackId":"10000000-0000-4000-8000-000000001002",
  "clip":{
    "id":"10000000-0000-4000-8000-000000001003",
    "assetId":"10000000-0000-4000-8000-000000001001",
    "at":{"numerator":0,"denominator":1},
    "start":{"numerator":0,"denominator":1},
    "end":{"numerator":5,"denominator":1},
    "speed":{"numerator":1,"denominator":1},
    "enabled":true,
    "video":{"fit":"contain","opacityPermille":1000}
  }
}
```

Use an upper video track for stickers, logos, meme images or compositing. The existing static transform/crop/color/LUT/opacity and frame-exact motion/retiming/transition model applies to still layers. Their visible rendering still requires explicit renderer integration and verified output. The fixed 30-second logical source can be selected in separate clips or retimed using the usual bounded edit controls; the file itself has no intrinsic duration. No accompanying audio is implied.

## Qualified virtual editing clock

`StillHoldSeconds=30`, `StillHoldRate=240`, `StillHoldFrames=7200`. Time base is 1/720000, which supports exact integer and supported fractional output-frame-grid edits. Logical source bounds select floor(start × 240) through ceil(end × 240) exclusive, with a tiny positive trim still covering at least one logical ordinal. That clock exists only to reuse rational timeline placement, split, speed/ramp and source-map algebra.

`Source.VisualDescriptor()` returns the independent immutable *description* of the qualified visual source; for stills, `Still.VirtualVideo()` returns identical metadata to this explicit virtual editing descriptor. Its codec is **`still`**, timing **`virtual-hold`**, stream **−1**, not a coded H.264 stream. Never pass it to FFmpeg's video demuxer, MediaCodec or a proxy source-video decoder. Any `Source.Video` containing that sentinel descriptor is invalid. A forged `VisualInterval` using a virtual descriptor without matching `Still` metadata is likewise invalid.

`Document.PrepareStillComposition()` opts into stills and the earlier motion/crossfade layer interface. Older PrepareComposition/PrepareAnimatedComposition/PrepareTransitionComposition and direct cut planners refuse visible stills. Existing `VisualInterval.Still != nil` explicitly distinguishes a still layer and carries an independent metadata copy; `NewFrameMap` validates a matching virtual descriptor and `SourceAt(f)` returns logical coordinates, not actual decoded image frame numbers. A still-aware renderer:
1. Verify the source bytes and decode one bounded immutable straight/unassociated RGBA8 image, preserving alpha, coded raster and metadata. Never invoke a recorded video decoder for the virtual stream.
2. Verify actual format, width, height and transparency against the authenticated source receipt and explicit saved still metadata. Fail on mismatches, unsupported files or missing originals.
3. Sample that same raster for every active logical output ordinal, in the exact `LayerGeometry` transformed/cropped visible region. For single visual layers, use `PixelPipeline.OverRGBA(rgbAfterLUT,coverage,below)`; it grades then mixes native 0..255 image alpha times authored 0..1000 opacity with denominator 255000, rounding only once. For crossfades, pass independently graded samples as `CoveredPixel{RGB:rgb,OpacityPermille:opacity,Coverage:alpha}` to `CrossfadeWeights.OverRGBA(from,to,below)`. Its denominator incorporates native alpha, opacity and the exact fade weight. Recorded video coverage is 255, outside geometry use 0. Never round coverage into permille before blending. The virtual source frame coordinates never select a different image.
4. Bound decoded image storage and decoder work separately from recorded video. No inflation of the source into 7200 synthetic media frames; no timeline-sized memory.
5. Verify the actual emitted frames, including transparent sticker coverage and motion/grade if applicable. Model acceptance or cross-compilation is not native or encoded-output evidence.

Tests cover exact logical holds at integer/NTSC output rates and the final displayed four-hour frame, cropped/odd metadata, source/motion/ramp/LUT pin independence, still-to-recorded transition clocks, malformed source and descriptor refusal, legacy direct/decoder opt-in, actual Linux private-journal source insertion/reopen/undo/redo, and 10,000 independent rational alpha/grade/transition comparisons including exact equivalence to legacy video-only blending.
