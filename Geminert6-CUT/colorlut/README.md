# CUT color LUT core

This is a local SDR grading engine, not a collection of preinstalled looks. It maps full-range RGB code values through an artist-supplied lookup table. Preview and export should use the **same** evaluator, input color space, intensity, and position in the layer-processing chain. No network, filesystem reads, user-media uploads, external executable or runtime dependency in the production package.

## Using it

```go
lut, err := colorlut.Parse(".cube", selectedFileBytes)
if err != nil { return err }
metadata := lut.Info() // copied value; source and transform SHA-256
grade, err := lut.Grade(750) // 75% LUT; 0 = original, 1000 = full
if err != nil { return err }
if err := grade.ApplyRGB24(packedRGBRow); err != nil { return err }
```

A parsed table and compiled grade are immutable and safe to share among render workers. The input bytes are read during parsing and never retained. A grade can also map individual RGB bytes with `grade.RGB8(r,g,b)`. The buffer API works in place, with no per-pixel allocation. Provide packed RGB triples only; for padded frames pass one active row at a time. This is not an RGBA routine: leave alpha intact, grade straight RGB and composite separately.

Persist the original bytes, exact format, any explicit 3DL output bit depth, and both `Info.SHA256` (original bytes) and `Info.TransformSHA256` (versioned interpretation). On reopen, parse again under the same options and call `lut.Verify(sourceDigest, transformDigest)`. Raw bytes alone do not identify the look of a headerless 3DL interpreted as 10-bit versus 12-bit. Record the clip's intensity and pipeline stage separately. Digests detect changes; they are not a file signature or authorization. Titles are user-provided display text, never markup or filesystem paths.

## Supported profiles

- **CUBE 1D:** 2–65,536 RGB points, linearly interpolated per channel.
- **CUBE 3D:** 2–65 nodes per edge (up to 274,625 triplets), red coordinate fastest, trilinear interpolation. Exactly one table size per file. An optional quoted UTF-8 title and per-channel `DOMAIN_MIN`/`DOMAIN_MAX` precede the data. Single-stage Resolve `LUT_1D_INPUT_RANGE` or `LUT_3D_INPUT_RANGE` is also accepted following its matching size; mixing these input declarations is an error. Combined 1D+3D Resolve files are not supported. Format interpretations: [IRIDAS CUBE reference](https://github.com/AcademySoftwareFoundation/OpenColorIO/blob/main/src/OpenColorIO/fileformats/FileFormatIridasCube.cpp), [Resolve CUBE format notes](https://forum.blackmagicdesign.com/viewtopic.php?f=21&t=40284#p232952).
- **3DL Lustre:** `3DMESH`, `Mesh k outputBits`, one shaper row of length `2^k + 1`, then the 3D table in blue-fastest order. The output integer precision (8–16 bits) comes from the header. Optional paired `LUT8` / `gamma 1.0` footer. Other footer effects and out-of-range values are rejected rather than ignored. The shaper must increase from 0 to a full unsigned 8–16-bit endpoint; a nonuniform shaper is evaluated forward at uniformly spaced input positions before the 3D cube. The two canonical integer-rounded uniform shapers are treated as neutral. Format background: [OpenColorIO's Flame/Lustre description](https://github.com/AcademySoftwareFoundation/OpenColorIO/blob/main/src/OpenColorIO/fileformats/FileFormat3DL.cpp).
- **3DL headerless Flame subset:** one full-range shaper row followed by its cube of RGB integer triplets. The format has no reliable output depth metadata. Call `colorlut.Parse3DL(raw, explicitOutputBits)` with the asset's known precision. A plain `Parse("3dl", raw)` refuses an ambiguous unheaded table instead of guessing. A stated precision conflicting with a Mesh header also fails.
- UTF-8, optional leading BOM, LF/CRLF, blank lines, `#` comments. Both finite input domains and CUBE table values are limited to `[-16, 16]`. Decimal exponents are supported. Unknown/late directives, malformed rows, excess or missing entries, duplicate declarations, controls and invalid domains are rejected. Max 16 MiB source, 4096 bytes per line and 400,000 lines. These are **import format limits**, not video-size limits.

## Numerical contract

Evaluator `cut-sdr-rgb-lut-v1` quantizes CUBE inputs to signed Q20, precomputes Q16 per-channel cell coordinates for every 8-bit code, and uses ordered integer interpolation (red, then green, then blue for 3D). Input outside the domain clamps to its nearest table edge. Output below black or above white remains unclipped **until after** blending with the original at 0–1000 intensity. Final output is rounded to the nearest 8-bit value. Sub-Q20 domain spans are refused. The application's input transform must match the LUT's intended RGB/color space. This code does not infer camera-log, apply HDR tone mapping, support wide-gamut floating-point video export or claim display calibration. A LUT look is not a substitute for a color-managed input/output pipeline.

## Verification

```sh
go test -race -short ./colorlut
go test -count=1 ./colorlut
CUT_TEST_FFMPEG=/usr/bin/ffmpeg go test -count=1 -v ./colorlut -run TestFFmpeg
go test ./colorlut -bench=Trilinear -benchmem
```

Tests include all channel codes, seeded randomized analytic trilinear terms, input-domain clamping, overshoot and intensity, differing CUBE/3DL grid order, nonlinear shaper, receipt mismatches, concurrent rows, malformed files and a fuzz entry point. Actual maximal 65³ table graded a 3840×2160 synthetic raster (8,294,400 pixels); every RGB byte matched the independently computed transformation. The optional independent FFmpeg exercise compares six original 160×96 synthetic frames to its trilinear filter, then losslessly encodes and decodes the intended grade. This run compared 276,480 channel samples (maximum difference 1 of 255 from FFmpeg's rounding) and reproduced the intended output exactly after FFV1 encode/decode. Separate 1D CUBE and headerless 17³/12-bit Flame FFmpeg checks each compared another 73,728 channel samples across three frames, also within one code value. These are component checks, not native Windows/Android app qualification or a 4K/240 realtime performance claim.
