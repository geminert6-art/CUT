# Static visual edits (cut.high.2)

This is a **saved editing and composition-planning contract**, not a new encoded-output capability. The existing direct video and A/V adapters still reject visible edits, non-contiguous/multilayer visuals, mismatched clocks and geometry. Source proxies preview the source, not the composed result. The optional [motion contract](MOTION.md) adds frame-specific transforms, brightness and opacity through a separate renderer opt-in; no transition or HDR behavior is implied by the static contract.

## Authoring

Use the existing revision-pinned high-profile edit endpoint with a `set-video` command. It replaces the **entire** static visual edit, including the fit and opacity. Starts, trims, retiming, track placement, undo, redo and reopen remain separate existing operations. Example command:

```json
{
  "op": "set-video",
  "clipId": "10000000-0000-4000-8000-000000000310",
  "video": {
    "fit": "cover",
    "opacityPermille": 800,
    "crop": {"leftPPM": 125000, "topPPM": 0, "rightPPM": 125000, "bottomPPM": 0},
    "transform": {"scalePermille": 1250, "translateXPPM": 0, "translateYPPM": -125000, "quarterTurns": 1},
    "color": {"brightnessPermille": 30, "contrastPermille": 1100, "saturationPermille": 950}
  }
}
```

- Fit: `contain` or `cover`. Opacity: 0–1000. Zero is genuinely transparent; it does not silently delete the clip.
- Each optional object, when present, requires every listed integer member. `null`, duplicates, unrecognised members, inexact numbers, locked-track edits, and linked-clip edits are rejected.
- Crop margins are in millionths (ppm); each opposing pair must sum to less than 1,000,000 and retain at least one pixel per axis after rounding. Inputs are oriented as the viewer sees them, independent of coded orientation.
- Transform: scale 250–2000 permille, translation ±1,000,000 ppm of the **output canvas** on each axis, clockwise quarter turns 0–3.
- Brightness: −1000 to 1000, relative to 255; contrast/saturation: 0–2000, where 1000 is unity.
- To reset, use `{"fit":"contain","opacityPermille":1000}`. Authoring commands can contain explicit identity blocks, which are omitted from stored documents. Already saved legacy neutral document bytes and digests do not change.

## Renderer-facing interface

1. Call `Document.PrepareComposition()` once. This produces exact source frame maps, raster geometry and RGB/alpha operators in the same order as `Timeline.Visuals`. No full frame or timeline-sized bitmap is allocated.
2. `Timeline.VisitCompositionRuns(ctx, maxLayers, visit)` reports contiguous half-open output ranges, including black gaps, with stable bottom-to-top visual indices. The maximum allowed budget is 16. An over-budget or inconsistent schedule is rejected **before the first callback**. The number of runs depends on clip boundaries, not duration.
3. For an active layer, `FrameMap.SourceAt(outputFrame)` selects the original CFR ordinal from the trimmed source, not an ordinal from a proxy. Output placement boundaries round to the nearest frame (ties later). At the snapped first frame the source cursor starts at the trim time and advances by `speed*sourceFPS/outputFPS`; floor each ordinal and clamp to the selected interval. Common integer/fractional clocks use bounded integer evaluation; unusual numerators/denominators fall back to exact arbitrary precision.
4. `LayerGeometry.Source` is the retained rectangle in **coded** source pixels. `QuarterTurns` folds together source metadata rotation and user rotation. The operation order is display orientation → crop oriented margins → user quarter-turn → contain/cover fit × user scale → center → translation. Round each crop margin and each final scaled dimension once, nearest with half ties away from zero. Center using floor on odd canvas-minus-image differences. `Destination` may be very large or offscreen; render only its bounded `Visible` intersection.
5. `LayerGeometry.SourcePixel(x, y)` maps a visible output pixel centre to the nearest-neighbour coded pixel; it reports false outside the intersection. `PreparedLayer.Pixels.Over(sourceRGB, belowRGB)` uses BT.709 encoded luma weights 2126:7152:722, then saturation, contrast around 127.5, brightness, one round and clamp, and a separate 1000-step alpha blend. The reference canvas starts opaque black. A future media adapter must qualify its own YUV↔RGB conversion, emitted color tags, frame/sample clocks, pixel fidelity, spool bounds and cancellation before it claims these editing semantics.
