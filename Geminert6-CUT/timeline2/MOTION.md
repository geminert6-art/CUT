# Frame-exact motion · high-profile timeline

Use motion to add a punch zoom, an impact shake, a single flash or a fade to a video clip. These are editable keys, not opaque preset IDs in the saved project. They do not alter the original video, clip speed, source frame selection, sound or the static grade.

## Authoring

Post an ordinary revision-pinned high-profile command to the same edit endpoint as trim and move. For a 30 fps clip, this example places an animated zoom on the first 12 displayed frames (400 ms), then returns to the original framing:

```json
{"op":"set-motion-preset","clipId":"10000000-0000-4000-8000-000000000003","preset":"zoom","spanFrames":12,"strengthPermille":800}
```

- `zoom`: smooth push-in and return. `shake`: six decaying offsets with linked slight overscan to keep matching full-frame material on canvas. `flash`: one brightness pulse, not a repeating strobe. `fade-in` and `fade-out`: clip opacity; reveal the layer below, or black in a gap. A fade on just one of two overlapping clips can reveal the lower one.
- Strength is 1–1000. Span is the **number of displayed frames including both endpoints**. Fades need at least 2 frames, zoom/flash 3, shake 8. The last recorded pose is held for the rest of the clip; to fade out at the end of a long clip choose explicit keys near its end. No random state, third-party media or audio is used.
- To get the keys in Go: `BuildMotionPreset(name,spanFrames,projectFPS,strengthPermille)`. Keys are in the document at `clip.video.motion.keys`. They can be revised independently with `set-motion` or removed with `{"op":"clear-motion","clipId":"…"}`. These three motion-only ops preserve every unrelated static field. `set-video` still replaces the **entire** visual edit. Old documents remain byte-for-byte compatible.
- Custom keys use exact rational **clip-relative output seconds**. Their product with the project frame rate must be integral. The first key is exactly 0/1; the final key must be on a displayed frame, not the exclusive clip endpoint. Minimum two keys, maximum 128 per clip; at most 16,384 per document, additionally subject to the overall JSON and complexity limits. Cannot animate a locked or linked clip.
- Curves describe the segment **leaving** a key: `hold` (step), `linear`, or `smooth` (cubic smoothstep with zero endpoint velocity). The last key must say `hold`. Timeline sample interpolation is exact rational, rounding each resulting signed integer property once, nearest with ties away from zero. No floating-point animation clock accumulates drift.
- Offset X/Y are additive millionths of the output canvas. Scale and opacity multiply the static values by permille. Brightness adds permille of the RGB coding range to the static grade. After composition, limits remain +/-1,000,000 ppm position, 250–2000 permille scale, 0–1000 opacity, +/-1000 brightness. Static crop, fit, quarter-turn, saturation, contrast and LUT (if separately enabled by its adapter) are not animated. Inadmissible combinations are rejected, never silently clipped.

Example: fade in from transparent over eight frames at 30 fps:

```json
{
  "op":"set-motion",
  "clipId":"10000000-0000-4000-8000-000000000003",
  "motion":{"keys":[
    {"at":{"numerator":0,"denominator":1},"curve":"smooth","offsetXPPM":0,"offsetYPPM":0,"scalePermille":1000,"opacityPermille":0,"brightnessOffsetPermille":0},
    {"at":{"numerator":7,"denominator":30},"curve":"hold","offsetXPPM":0,"offsetYPPM":0,"scalePermille":1000,"opacityPermille":1000,"brightnessOffsetPermille":0}
  ]}
}
```

Moving a clip moves its keys with it. Changing trim, speed, or output fps validates all keys again; edits which would leave a key off-grid or outside the clip fail without changing the project. Split currently refuses keyed clips rather than duplicating an animation or unexpectedly modifying a smooth curve. Clear/re-author keys when a split is needed.

## Renderer contract and limits

`d.PrepareComposition()` is the static-only entry and refuses visible motion. `d.PrepareAnimatedComposition()` explicitly opts into frame-specific geometry and pixels. For each active layer:

1. Bind the source decoder to the ordinary `layer.FrameMap.SourceAt(f)`. Its result is identical with and without motion.
2. Evaluate `geom,pixels,err := layer.AtFrame(f)` using the **absolute output frame ordinal**. Bounds are enforced. A static layer returns its prepared constants unchanged. An animated layer uses a bounded binary search of precompiled frame keys; length does not allocate a per-frame table. `VisualInterval.PrepareMotion(fps).EditAt(f)` is the authoring-tool version; it returns a detached complete static edit for that frame.
3. Respect the frame's `geom.Visible`, `pixels.Transparent()` and `pixels.OpaqueUngraded()`; do not cache the starting geometry or alpha across frames that changed. Budget full-canvas costs for animated layers or sum frame-specific visible bounds. A proxy of the source is not motion preview.
4. Compare actual exported frames under the qualified encoder and native adapter; a timeline/model test is not an encoded-output or physical-device test.

Tests cover independent rational interpolation across linear, smooth and hold curves (short and four-hour clocks), NTSC timing of all five presets, moved and retimed clips with unchanged source selection, interpolated raster/color/alpha, malformed keys and durable Linux journal reopen/undo/redo.
