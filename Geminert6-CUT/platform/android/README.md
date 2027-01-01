# CUT / Android native qualification preview

This is a separate native Android implementation of CUT's shared portable timeline and G6 project format, not a WebView or a hosted service. **Engineering preview, not device-qualified.** The ordinary app's installed-device acceptance is separate from the qualified **Color Pilot** (`org.geminert6.cut.colorpilot`). The pilot passed actual system Files, playback and independently checked 1D/3D LUT exports using a disposable API 34 x86_64 software emulator at [run 53173046612](https://github.com/geminert6-art/CUT/actions/runs/53173046612) and [automatic run 53177876714](https://github.com/geminert6-art/CUT/actions/runs/53177876714). Those results do not certify the ordinary multi-clip app, ARM64 physical devices, hardware-codec acceleration or UHD. Ordinary app launch, data recovery and native-device acceptance remain separate gates.

## Native desk

- Android 9+ (API 28), ARM64 and x86_64 builds. Native Java Activity, no internet, camera, microphone, broad-storage, location or account permission.
- New projects, explicit Android Files picker, app-private original copy, native MediaExtractor + MediaCodec decoder probe. MediaPlayer preview uses original footage with selected range and approximate seeking, not frame-exact full-timeline playback.
- Clip strip and inspector: frame trim, split, reorder, remove, original audio mute / gain, undo / redo, shared Go immutable journal and local restart.
- Portable .g6project open/save uses the same verified G6 envelope, exact timeline, original receipts and parent revisions. Imported original declarations are immutable; create a separate project to add local footage. Missing originals are visible and block affected playback/render.
- New private MP4 render: independently qualify each original, run the shared plan, decode input frames and encode chosen frame ranges with MediaCodec (including non-keyframe cuts), render selected audio slices and gain/mute into stereo 48 kHz PCM, encode AAC, and mux via MediaMuxer. Re-decode the full output, check clocks, track profile, frame count, coarse Y/U/V frame signatures, aligned PCM window difference, sample count and quiet padding before offering a save. Lossy-codec tolerances do not prove exact pixel equality. No compressed original packets are included in output.
- User-selected Save Document destination copies from a verified private output, compares destination readback SHA-256 and length, and retains the verified private copy on failure. Pending saves can survive restart, be saved, or explicitly discarded.

## Capability boundary

Admitted by strict policy (not actual device evidence yet): local MP4, 1280×720 at exactly 30 fps, zero-origin frame timestamps, unrotated progressive SDR Rec.709 limited-range 8-bit AVC, optionally one mono/stereo 48 kHz AAC audio track with independently continuous decoded sample clock. Import rejects uncertain duration, color, geometry or timing; many ordinary phone camera files will require conversion.

Per original: 120 seconds / 256 MiB. Native render: 120 seconds, 64 clips, bounded repeated decoding and temporary storage. New private projects: 500 MiB original capacity, 24 project directories. Portable input: 512 MiB. Some valid portable projects can only be preserved/repacked, not rendered by this adapter. Native voiceovers, multi-layer effects, 1080p, VFR, HDR, transitions, rotated footage, other codecs and full native gallery/SAF device integration remain follow-up work. Unverified output fails instead of silently reducing an edit.

AAC verification refuses unaccounted priming/delay or audible tail padding. Real devices may therefore reject render until ordinary native encoder paths are specifically qualified. Do not present codec availability alone as a successful renderer.

## Build from source

Requires the sibling Geminert6-Suite-Format checkout and CUT bundle/core, JDK 17+, Android SDK platform 36 and build-tools 36.0.0, NDK r28c (28.2.13676358 used for compile), Go 1.26+ and pinned gomobile module/tool, Python 3, unzip. No paid dependency. Native code contains no FFmpeg runtime; optional development fixture generation separately invokes a local FFmpeg executable. Set JAVA_HOME, ANDROID_HOME, ANDROID_NDK_HOME, and PATH to installed tools. Set CUT_ANDROID_OUT to a new directory and run:

    CUT_ANDROID_WITH_TESTS=1 ./platform/android/build.sh

The script outputs an **unsigned** app and optional unsigned native qualification APK. No installation, account or signing is performed by that script. For internal testing sign both with a fresh, disposable local QA identity; keep all private key material private.

## Evidence actually obtained

- Go broker: ten repeated unit tests, race detector and vet. Actual host private filesystem and portable envelope/journal via synthetic receipts; not native media execution.
- Host-only Java checks: frame clock tolerance, saturating PCM gain, Y/U/V discrepancy, aligned PCM vs shifted/muted/extra audible padding, cancellation.
- Gomobile AAR and actual generated Java signatures, Java API36 compilation, D8 bytecode, AAPT2 manifest/resources, ARM64 and x86_64 JNI libraries, APK ZIP alignment. Native ELF segments aligned to 16 KiB. No declared app permissions.
- Original generated synthetic silent and verification-tone fixture source and actual native instrumentation APK compiled. **The native runner was not executed.** Cloud lacks /dev/kvm, an installed emulator/system image, and an attached Android device. Actual launch, hardware codecs, filesystem behavior, lifecycle, SAF and UI screenshots are pending.
- The internal QA pair may be provided with a disposable signing certificate. This is not a production identity or verified installation. Further preview signing keys may differ; back up/repack projects before uninstalling any preview. Do not distribute a key.

## Native runtime gate

1. On a disposable Android emulator/device, sign both unsigned packages with the same temporary local QA signer, or use the internally signed matched pair supplied for this exact build. Do not remove an installation with valuable work. Use a fresh target or export its projects first.
2. Install the matched APKs and execute:

    adb shell am instrument -w org.geminert6.cut.qualification/org.geminert6.cut.NativeQualification

The runner creates isolated private synthetic fixtures, proves actual journal init, native decode (including selected audio timing), trim/split/reorder/gain/restart, real MediaCodec + MediaMuxer render, independent output checks, portable bundle reopen, and the Activity launch. It reports explicit failure on filesystem publication, codec or color metadata restrictions instead of trying a platform security workaround. It never alters user media or external documents. Test media is original moving color patterns and a simple verification tone/silence.

3. Manually exercise File picker permission denied, changed source, unsupported format, cancellation, background/foreground and rotation, pending save/discard/relaunch, provider readback failure, accessibility text scale, portrait/landscape touch targets, preview seek, audio gain/mute, and native rendered output playback. Check 16 KiB page-size devices and at least one modern ARM64 hardware device plus x86_64 reference emulator.
4. Retain device logs/screenshots, independently decode output and compare selected video/audio, and fix any failure before public release. If normal private hardlink publication is denied on Android, use only an authorized, narrow app-private atomic compatibility backend in shared core after reproducing the failure. Never relax platform security.
