# Exact same-track video crossfades

A crossfade explicitly overlaps two adjacent video clips on one track, preserving each clip's source start/end, playback speed/ramp and all visual effects. It is a single grouped interpolation of independent graded, coverage-aware clip samples. It is not two layers alpha-composited successively, which would incorrectly darken both opaque clips during a 50/50 dissolve and leak lower layers.

## Edits

Arrange the two selected clips into an exact hard cut, with To immediately after From on the same video track. Then issue this revision-pinned command, for example for six frames at 30 fps:

```json
{
  "op":"set-transition",
  "transition":{
    "id":"10000000-0000-4000-8000-000000000080",
    "trackId":"10000000-0000-4000-8000-000000000002",
    "fromClipId":"10000000-0000-4000-8000-000000000010",
    "toClipId":"10000000-0000-4000-8000-000000000011",
    "kind":"crossfade",
    "duration":{"numerator":1,"denominator":5}
  }
}
```

The command **moves only the To clip earlier**, to From's exclusive end minus the selected duration. Other clips and project duration are unchanged; all audio tracks stay where they were. The dialog should make this explicit, including any resulting gap after To. Changing an existing crossfade uses the same transition ID and pair. It moves To back or forward to the new overlap. The minimum duration is two displayed output frames; the overlap must be shorter than either clip. All participating clip boundaries and duration must land exactly on the output frame grid, including fractional-rate grids.

```json
{"op":"remove-transition","transitionId":"10000000-0000-4000-8000-000000000080"}
```

Removing a crossfade moves only To back to From's exclusive end, restoring the exact hard cut. If it would collide with another clip, invalidate a downstream crossfade or exceed the project duration, the edit refuses instead of silently rippling. Undo and redo preserve both explicit transition data and original placement. A chain of disjoint crossfades is allowed; to author the next one, explicitly place its To clip at the current end of its From clip. Remove downstream crossfades first if their placement depends on an earlier transition. Adjust later clip placement or project duration manually as needed.

Transitions must be non-disabled, unlinked, immediately adjacent video clips on an enabled track. Locked-track editing, gapped first creation, undeclared overlap, whole-clip overlap, triple overlap, unknown kind, wrong ID or duration and off-grid edges are rejected. No automatic transition is inferred from an overlap. A clip movement, trim, split or speed edit that would invalidate an overlap or leave the declared transition unused is refused by full document validation. Existing hard cuts and legacy document bytes are unchanged. The cap is 1024 declared transitions per document.

## Renderer opt-in

- `Document.PrepareTransitionComposition()` explicitly allows crossfade groups and previous motion keyframes. Older `PrepareComposition()` and `PrepareAnimatedComposition()` refuse transition snapshots, as do the direct cut planners.
- Use `Plan.VisitTransitionCompositionRuns(ctx, maxLayers, visit)`. It validates the entire event schedule and active decoder budget **before any callback**. Each run is a contiguous range with stable bottom-to-top `Visuals`, including both source indices within a crossfade. `Crossfades` holds the groups active over that run; their two indices `FromVisual` and `ToVisual` are adjacent within the flattened stack. Multiple disjoint groups on different tracks may be active. Count both active decoders, even when one endpoint has zero weight.
- Ordinary single visuals are composited normally. For a pair, consume the two indices as one group. Keep both source cursors using the existing `FrameMap.SourceAt(frame)`; obtain per-frame layout with `AtFrame(frame)`, apply any authorized clip LUT and then `PixelPipeline.Grade(rgb)`. Sample independent source coverage, set `CrossfadePixel{RGB:graded,AlphaPermille:layerPixels.AlphaPermille()}`, or use a zero-alpha pixel outside its visible geometry. Do not invent black opaque coverage for missing samples.
- For absolute output frame `f`, `weights,err := group.WeightsAt(f)`. For N overlap frames, denominator N-1; To numerator f-first, From numerator N-1-(f-first). First overlap frame is pure From, last is pure To. At the exclusive end only To remains active. These are exact integer weights; no float clock or cumulative error.
- `weights.Over(from,to,below)` combines the group over lower-layer RGB once. Let A = FromWeight×FromAlpha, B = ToWeight×ToAlpha, D = weightDenominator×1000. Result channel = round((A×FromRGB + B×ToRGB + (D-A-B)×BelowRGB)/D). No intermediate premultiplied RGB is rounded to 8 bits. Coverage and clip opacity share this equation; a 100%-covered red/blue midpoint is (128,0,128) regardless of the lower track. One missing sample lets the lower track appear at its weighted coverage.
- This is explicit display-encoded BT.709 RGB blending, not linear-light HDR. It does not imply audio crossfade, transition preview, physical hardware support or an encoded export gate. Legacy renderer consumers must continue to refuse transitions until they handle groups and pass rendered-output verification.

Tests include independent rational color/alpha oracles (24,000 cases), 22,000 full-frame stack/group comparisons with shuffled visual input, exact source ordinals and fractional-rate timing, legacy refusal, invalid/triple/unused/forged transition plans and budget checked before callbacks, actual Linux private-journal persistence/undo/redo/remove.
