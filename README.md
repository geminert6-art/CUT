# CUT

**A local-first editing workspace from the Geminert6 creative ecosystem.**

CUT aims to make precise, non-destructive video editing approachable without requiring an account, subscription, cloud media upload or paid API. It combines an exact portable timeline, original-file preservation, a responsive graphite-and-amber editing desk, real local media decoding/rendering, and an editable project interchange format shared with other Geminert6 projects.

> Development source and qualification previews only. This is not a production release or certified physical-device build. The application never silently fabricates media or replaces missing originals. An individual successful build is not native runtime evidence.

## Current qualification evidence (qualification branch)

- Hosted Windows protected native core and restricted Styled Linked Room passed the caption, LUT, paired-audio/stereo and regression gates at [run 53163664194](https://github.com/geminert6-art/CUT/actions/runs/53163664194). This is not an installed standard-user or physical-hardware test.
- The separate Android **Color Pilot** passed real system Files selection/save, original and verified-output review, and independent 1D/3D LUT exports at 50%/100% at [run 53173046612](https://github.com/geminert6-art/CUT/actions/runs/53173046612). The branch-only automatic [run 53177876714](https://github.com/geminert6-art/CUT/actions/runs/53177876714) repeated those exact mandatory gates successfully. The profile is bounded paired 720p30 on a disposable API 34 x86_64 software emulator; this does not certify the ordinary Android app, a physical phone, hardware acceleration, UHD or long exports. See [Color Pilot qualification](Geminert6-CUT/qa/android/COLOR-PILOT.md).
- Automatic free qualification uses explicit reviewed per-lane request markers on the dedicated qualification branch only; the main branch and existing manual choices are unchanged. See [reviewed auto CI](Geminert6-CUT/qa/ci/REVIEWED-AUTO.md).

## Current development scope

- Desktop local editor: real selected-media preview, ripple-ordered clips, trim, split, reorder, insert/remove, original audio gain/mute, local revision journal, undo/redo and export. The supported development export profile is 1280×720, 30 fps Rec.709 SDR H.264/AAC MP4. Explicit preparation can convert supported local media, preserving original bytes. The reference desktop host bounds originals to ten minutes/256 MiB, rendered sequences to five minutes/64 clips; broader codec/profiles are not claimed.
- Real source thumbnails, filmstrips and PCM waveforms, keyboard-focused controls, responsive desktop/mobile browser layout and accessible feedback. Actual browser tests verified baseline, editable package and captions flows. Final integrated results are tracked in tests, not inferred from source alone.
- Plain-text captions: precise millisecond intervals, persistent edit history, SRT/WebVTT, optional selectable MP4 subtitle track. A separate revision-bound `.g6caption.json` companion preserves captions during transfer; v1 `.g6project` remains compatible and does not embed captions.
- One optional audio-only voiceover layer: independently verified PCM import and sample placement, gain/mute, real mixed output; browser preview sync is approximate and final exports are checked against the exact sample plan.
- Portable `.g6project` packages preserve original identity, editable revisions and declared missing media; incomplete packages cannot render unavailable used originals. Explicit review is required to include untrimmed originals and transfer plaintext editing material. Transfer with [OfflineBridge](https://github.com/geminert6-art/OfflineBridge); organize project references with [NEXUS](https://github.com/geminert6-art/NEXUS).
- Windows and macOS desktop development packaging and native Android engineering implementation. Native Android compile/signing/alignment and host contracts are verified; real emulator and physical-device results must be reported separately. iOS SwiftUI/AVFoundation is development source only until Xcode/simulator/device qualification. Local development tests may run on Linux, which is not a supported consumer platform.

## Repository layout

- `Geminert6-CUT/` editor, timeline, native platform code, project handoff, captions, audio, tests and packaging.
- `Geminert6-Suite-Format/` shared G6 portable format implementation, independent reference and ordinary synthetic conformance fixtures.
- `Geminert6-Suite-Format-Demo/` two original generated synthetic editing fixtures (complete and explicitly missing an original) used for reproducible tests. No personal media or copyrighted music is included.
- `.github/workflows/` owner-triggered free standard GitHub-hosted native qualification. It builds source in a disposable runner, uses only an ephemeral QA signer and original generated test media, and retains aggregate results rather than keys, app data or raw guest logs. A compiled APK alone is not a pass.

## Developer start

Use Go 1.25 or newer (tested with Go 1.27.5), separately installed FFmpeg and FFprobe for the desktop development adapter, and Node for frontend model tests. Read the platform-specific guides before building. No codec binaries are distributed in the source tree.

```sh
cd Geminert6-CUT
go test ./timeline ./ingest ./captions/... ./audiomix ./visuals ./bundle/... ./caption-bundle/... ./uihost
node --test ui/model.test.mjs
go build -buildvcs=false -o ./cutdesk ./uihost
./cutdesk --workspace /absolute/path/to/new-private-projects --ui-dir ./ui --port 0
```

Open only the one-use localhost address printed by the development host on the same computer. Keep your original media and important work separately backed up. See `Geminert6-CUT/uihost/README.md`, `Geminert6-CUT/platform/android/README.md`, `Geminert6-CUT/platform/ios/README.md` and `Geminert6-CUT/packaging/README.md` for exact limits and build recipes. Complete independent native, real-device and distribution checks remain release gates.

## License

Apache License 2.0. See [LICENSE](LICENSE) and relevant local LICENSE/NOTICE files for component attribution. FFmpeg, mobile SDKs, platform codecs and tools are separately installed dependencies subject to their own licenses; no source license implies codec patent or platform distribution clearance.

Part of the [Geminert6 creative ecosystem](https://geminert6-art.github.io/).
