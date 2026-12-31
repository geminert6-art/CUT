# Local styled subtitle rasterizer

An editing/export primitive, not a stand-alone encoder or device certification. Prepare a cue at the actual output resolution, retain only the current tile, and blend that tile onto origin-zero premultiplied RGBA frames. On a seek or revision change, obtain the applicable cue from the validated, pinned track; do not silently skip a caption whose preparation fails.

```go
face := raster.Face{ID: raster.DejaVuID, Bytes: installedFont,
    Receipt: stylev2.FontReceipt{SHA256: raster.DejaVuSHA,
        License: raster.DejaVuLicense, Qualified: true}}
layer, err := raster.Prepare(ctx, selectedFFmpegPath, face, cue, width, height)
// Handle err before retaining the tile. The frame is owned by the compositor.
if err == nil { _, err = layer.PaintFrame(frame, frameIndex, projectFPS) }
```

**Runtime requirements.** Explicit authorized FFmpeg executable with local drawtext, FreeType and the `y_align=baseline` option; qualified here on FFmpeg 7.1.6. An explicitly installed DejaVu Sans TTF (`dejavu-sans`), 759,720 bytes, SHA-256 `57f73e11f51999432bf7ab22ce55b6f945d5eca1bf824404cfa9ec2e3718c84e`. This checkout contains no font or FFmpeg binary. The DLL/library/backend version affects glyph rasterization; repeatability is qualified only on the same toolchain, not assumed across different devices. Bitstream Vera license, with DejaVu changes in the public domain: see the font distribution's license and notices (`/usr/share/doc/fonts-dejavu-core/copyright` on Debian). Supplying a receipt does not grant installation or redistribution rights. No font search or fallback.

**Qualified styling.** Plain Latin-1 left-to-right visible text (printable ASCII plus U+00A1–U+00FF excluding soft hyphen), up to six explicit lines. Internal spaces and exact literal `%{…}` syntax are safe, subject to the character set. Blank/padded lines, tabs, bidi/RTL scripts, unsupported glyphs and lines too wide for the track are rejected. Individual lines share baselines and support left/center/right ink alignment. Nine anchors position the logical text bounds. Fill, antialiased outline, shifted box-blurred shadow, and rounded background use independently supplied RGBA. Opacity, x/y, and scale interpolate from relative cue keyframes; the starting key's hold/linear/ease-in/ease-out/ease-in-out determines its segment. Activity is rational-time `[start,end)`; static pixels use source-over, animated scaling uses bilinear premultiplied RGBA. Out-of-canvas tiles clip rather than reposition.

**Bounds.** Max canvas dimension 4,096 and 9,437,184 pixels; font ≤384 px; radius ≤8 px for stroke and ≤24 px for shadow blur; ≤3 Mi pixels per transient glyph probe; ≤2 Mi pixels for the prepared tile. Effects may expand bounds, so not every otherwise valid style fits every canvas. Each Prepare has a 15-second timeout, private temporary directory, fixed filenames and bounded pipe; there is no subprocess per video frame. No network or form data is involved. Host should bound parallel requests and retain one active cue, not eagerly prepare the whole track. An untrusted executable must not be accepted from the project.

**Verification.** `CUT_REQUIRE_CAPTION_RASTER=1 go test -count=1 -v ./captions/raster` from the CUT module. Set `CUT_RASTER_FONT` for a different location of the exact face, `CUT_RASTER_FFMPEG` and `CUT_RASTER_FFPROBE` for qualified tools. Standard tests can skip external integration on a machine without these dependencies; strict mode fails. Real local H.264 encode and independent FFprobe/decode exercise eight original synthetic 320×180 frames at 240 fps, checking timing and actual pixel contrast. Another test paints near the four-hour boundary on a 3840×2160 frame: it proves a bounded late seek, not a four-hour 4K/240 export. All fixture text is original; no music or external media.
