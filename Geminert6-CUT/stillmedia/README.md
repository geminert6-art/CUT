# CUT still-image ingest

This package decodes a user-selected in-memory raster, not a filename, URI, network image, or video. There are no process, filesystem, or network dependencies in production. The caller owns the original file and supplies its bytes, then persists the source and exact decoded raster SHA receipts. Pixel output is immutable and tightly packed **straight (unassociated) RGBA8**, retaining original color even underneath zero alpha. This is important for stickers, layer opacity, and later effects.

```go
im, err := stillmedia.DecodeContext(ctx, selectedBytes)
if err != nil { return err }
info := im.Info()
if err := im.Verify(savedSourceSHA, savedRgbaSHA); err != nil { return err }
r, g, b, a, ok := im.RGBA8(x, y) // straight 8-bit channels, no allocation
```

`Info()` returns a copied struct; `PixelsRGBA()` returns an independent copy. `CopyRGBA(dst)` copies into an exact-length caller-owned buffer. `Pixel(x,y)` returns `color.NRGBA` and bounds status. The caller keeps the original input slice unchanged during decode; the immutable raster never retains it. Neither SHA is an authorization or signature. `Interpretation` identifies the versioned display/alpha/orientation semantics.

## Qualified profiles and deliberate boundaries

- **PNG:** nonanimated 8-bit RGBA, RGB, grayscale-alpha, grayscale, and 1/2/4/8-bit indexed color; low-bit grayscale and indexed values expand to eight-bit channels. Supports truecolor/grayscale transparency keys, palette alpha and Adam7 interlace. Signature, exact chunk lengths and CRCs, reserved bits, critical chunk ordering and palette bounds are admitted before decoder allocation. A bounded streaming pass independently validates one exact zlib stream with its real Adler checksum, expected raster length and no trailing compressed/decompressed content. Invalid palette indexes are refused, not silently mapped to black. APNG control/data chunks, 16-bit images, malformed/unknown critical chunks and trailing data are refused.
- **JPEG:** single primary complete 8-bit sequential or progressive grayscale/three-component image, standard bounded sampling (grayscale/4:4:4/4:2:2/4:2:0 and supported <=2x common factors). Independent marker/segment lengths and entropy stuffing through a real terminal EOI are required before decoder allocation. No appended JPEG, MPO index, unsupported coding, CMYK, excessive progressive scans, or truncated input. The JPEG decoder's genuine lossy RGB result is preserved.
- **Color and orientation:** stored RGB code values are treated as sRGB display values, not linear-light/HDR. Explicit unsupported color profiles are refused (ICC, incompatible gamma/chromaticity/CICP, HDR metadata), including ICC-tagged files whose profile this module cannot establish as sRGB. Convert such files to straightforward sRGB output before importing. Untagged input is interpreted as sRGB, and standard explicit sRGB metadata is accepted. Embedded EXIF orientation, thumbnails and text are never applied, interpreted or retained; raster geometry is the image's coded orientation. Use CUT's explicit manual rotation. This does not purport to implement a color management system.
- **Bounds:** input from 4 bytes up to 32 MiB, dimensions no larger than 3840×2160 in landscape or 2160×3840 in portrait, up to 8,294,400 pixels. The decoded straight RGBA raster itself is at most 33,177,600 bytes; decoder work and transient allocations are additionally bounded by these dimensions, sample precision, encoded length, and sampling/scan/chunk restrictions. Marker and chunk count capped at 65,536. Some otherwise valid but uncommon data outside this conservative current profile is rejected, not automatically resized or approximated.
- **Privacy:** source and decoded byte hashes bind actual content; the result owns only the decoded pixel raster and receipt, no EXIF, encoded payload, paths, or location metadata. The parser never follows external references or interprets metadata as commands.

## Verification

```sh
go test -count=1 -v ./stillmedia
go test -race -short ./stillmedia
go vet ./stillmedia
```

Tests exercise actually encoded PNG/JPEG bytes and independent expected channels, alpha including zero, low-depth palette/gray, Adam7, progressive JPEG, exact unchanged raster under EXIF orientation, malformed/oversized/truncated/disguised inputs and explicit profile rejection. Actual maximum landscape and portrait PNG fixtures decode and compare all 16,588,800 pixels (66,355,200 unassociated RGBA channel bytes) exactly. Tiny oversized declarations are rejected before raster allocation. This is a component qualification; it does not certify CUT's editor integration, native device rendering performance, or real-time compositing.
