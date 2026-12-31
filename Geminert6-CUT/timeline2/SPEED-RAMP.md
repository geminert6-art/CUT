# Exact variable-speed video

A speed ramp is an editable graph of selected-source position against clip-relative output time. The core uses **piecewise-linear source position** (piecewise-constant playback speed between knots); the presets divide a smooth analytic curve into up to 16 linear segments. Original CFR frame sampling remains floor-and-clamp, like constant-speed clips. No optical flow, generated in-between frames, reverse, freeze, pitch correction or audio time stretching is claimed.

## Typed editing

Use the same revision-pinned edit endpoint as motion and trim. Example for a clip with a one-second selected source duration:

```json
{"op":"set-speed-ramp-preset","clipId":"10000000-0000-4000-8000-000000000003","preset":"slow-middle","strengthPermille":750}
```

Available presets:
- `accelerate`: starts slower and finishes faster.
- `decelerate`: the inverse.
- `slow-middle`: fast start and finish, slower middle.
- `fast-middle`: slower start and finish, faster middle.

Strength: 1–1000. Presets preserve the current total clip duration and source selection; they require at least three exact displayed frames. They calculate explicit rational knots, leaving speed-limit headroom, and quantize interior source offsets once to nanoseconds before validating the saved curve. They refuse presets which would exceed the 1/8x–8x rates or cannot produce genuine variation.

Custom authoring: `set-speed-ramp` receives 3–128 `{at,sourceOffset}` keys, each coordinate an exact rational in seconds. Example: for 1 s of selected source at 30 fps, use a half-speed start and accelerated rest while preserving 1 s total duration.

```json
{
  "op":"set-speed-ramp",
  "clipId":"10000000-0000-4000-8000-000000000003",
  "ramp":{"keys":[
    {"at":{"numerator":0,"denominator":1},"sourceOffset":{"numerator":0,"denominator":1}},
    {"at":{"numerator":1,"denominator":3},"sourceOffset":{"numerator":1,"denominator":6}},
    {"at":{"numerator":1,"denominator":1},"sourceOffset":{"numerator":1,"denominator":1}}
  ]}
}
```

All knots begin at (0,0), then increase **strictly** in both dimensions. Each knot time must lie on the output frame grid. The final knot is the **exclusive clip end**, unlike the final displayed motion key, and must consume exactly `End - Start` seconds of the selected source. This is true even for trimmed clips. The command computes `Clip.Speed` as the canonical average source duration / output duration; a custom curve can also intentionally change the duration. Existing track overlap/project extent limits still apply. The clip placement must be exactly on the output frame grid, not a snapped subframe position.

The saved field is `clip.ramp.keys`; never infer “constant speed” from the average speed alone. `{"op":"clear-speed-ramp","clipId":"…"}` removes the graph while retaining its average constant speed and total clip duration. Moving the clip moves its graph; reject a move off-grid. Trim, split, and constant-speed changes require clearing the curve first. Frame-rate changes must preserve exact output-grid alignment of every existing knot. Linked or locked edits are refused. Audio-only clips are not eligible. Separate audio tracks are unaffected; audio must be manually aligned if video playback speed changes.

## Renderer integration

`Plan.Visuals[i].Ramp` is an independently copied graph, nil for legacy clips. `NewFrameMap` validates all old source clock and selected source interval requirements, plus the speed graph's endpoints/rates/grid. The existing `FrameMap.SourceAt(absoluteOutputFrame)` API remains the only way to select a frame. It binary-searches at most 127 affine source ranges; common exact integer arithmetic is allocation-free and pathological denominators fall back to `math/big`. It returns monotonically nondecreasing CFR frame indices within the selected source interval; duplicate frame indices are deliberate at slow rates. Always use this mapper rather than recomputing from average speed. The compositor's monotonic original-frame decoder can therefore consume this graph without reverse seeking.

`DirectCutPlan` and `DirectVisualCutPlan` explicitly reject visible ramps even if average speed is one. Use the qualified composition path. Motion and LUT/grade settings remain independent visual operations on each resulting frame. Document/parsing complexity limits remain in force; an additional 16,384 ramp-key total bound also protects direct in-process callers of the planner. Native launch, real encoder output, long-media throughput and audio processing remain separate qualification gates.

Tests exercise 500 random integer/fractional rate pairs with more than 18,000 independently computed exact output ordinals, 4-hour / 240 fps sparse random access, arbitrary-precision fallback, motion combined with a moved/trimmed speed-ramped clip, malformed/admission refusals and real Linux private-journal undo/redo/clear roundtrips.
