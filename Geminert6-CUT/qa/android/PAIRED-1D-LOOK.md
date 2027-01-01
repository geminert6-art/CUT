# First native Android grading slice: 1D .cube over a linked A/V trim

**This is not shipping Android support.** It is a separate disposable test-app build, with a source checkpoint and an owner-dispatched real-guest gate. No real phone or account is required for that gate. Only a verified hosted result at the same commit can qualify the 720p30 synthetic case. A successful build, desktop test, CI run of a different mode, or parser simulation cannot.

## How the effect works

The QA app's immutable `PairedCurveRender` reads explicit curve bytes, validates them once, and binds their digest and the paired base revision to a versioned recipe ID. A tenable production design should persist that recipe and expose it in the normal editing/preview UI only after integration and acceptance testing. Neither is supplied by this test lane.

- Strict ASCII RGB 1D `.cube`: 2–256 linearly interpolated RGB triples in [0,1], a 32 KiB file limit, optional title/comments and explicit unit domains. Reject 3D cubes, alternate domains, unknown directives, out-of-range/non-finite values, and bad/duplicate/trailing rows. This is not .3dl, log or HDR support.
- After named AVC software decode, apply the RGB LUT over gamma-encoded BT.709. Read the existing flexible planar/semiplanar image through the stride-aware packing layer. Per 2×2 block, convert 8-bit limited-range YUV to RGB, map each channel, write each luma, then average the four chroma contributions before quantization. Original-identity curves bypass conversion exactly. The transform reuses each bounded decoded frame buffer without per-pixel allocations. The original is never written.
- Stage precisely [8,48) of a 96-frame 1280×720 30 fps original. Reuse the reviewed paired renderer, stereo PCM range validation and calibrated AAC-LC edit/mux. Freshly decode both tracks from the finished MP4, without admitting a different codec or silently discarding audio.
- No new permission, activity, picker, provider or receiver. The recipe and LUT kernel are included only in the dedicated QA app; the parser, original fixtures and new runner are not reachable in ordinary CUT. The existing R0/silent/hardware/paired UI routes still use their previous codec/edit functions. This checkpoint does not support arbitrary native crops/keyframes, 3D grades, 4K, 240 fps, longer content, hardware, or normal Windows/Android editor UI.

## Evidence that must agree

The input is an original 8×4 chart with static calibration colors and different randomized patches at every frame plus asymmetric time-coded nonmusical stereo signals. Host FFmpeg independently decodes the source, applies its own `lut1d` filter, then checks 32 patch centers × 3 components on each of 40 frames and exactly 64,000 stereo PCM pairs. The chart must separate any two frames and an ungraded result. Java host tests additionally reject every possible single wrong-ordinal substitution, a no-op effect and invalid LUTs; a separate floating-point test covers mixed luma values sharing one chroma.

The guest creates a fresh paired project, reopens the exact trim, verifies a stale revision and cancellation, and deliberately interrupts a grade after source decode to check partial-file cleanup. It then encodes a private result with named software AVC/AAC, reopens it with a new named decoder, samples the staged MP4's actual decoded Image planes and compares them with host color references. Bound: at most 6 code values per component and mean at most 2.5 per frame/plane over uniform swatches; we do not promise a pixel-perfect lossy codec or compare every pixel. A second fresh AAC decode must return 2 channels × 64,000 sample pairs at zero alignment and match independently decoded original audio within the existing lossy AAC tolerances. Check source digest, project revision, verified result identity, and cleanup before success.

## Run after independent review

Public repository owner only, manual workflow **CUT Android native emulator qualification**, option `software-pair-look`, from the reviewed branch containing the workflow. It cannot run automatically from a push or PR, shares no credential or APK, requires a real provisioned KVM-backed API 34 x86_64 AOSP emulator, and preserves only a fixed aggregate. Require `passed: true`, `cleanup: passed`, and `qualification.pairedOneDimensionalLookQualified: true` for that exact commit. Ordinary-device, user-facing, UHD and 3D-LUT flags must remain false. No automatic retry against a phone.

With the existing offline Android toolchain, build from this repository:
```sh
CUT_ANDROID_WITH_TESTS=1 CUT_ANDROID_PAIRED_LOOK_QA=1 CUT_ANDROID_OUT=/new/private/path bash platform/android/build.sh
# After disposable matched signing, run on that exact test APK:
bash platform/android/tests/look/run-host.sh /path/to/signed/test.apk /new/private/look-fixture.json
```
The host test is intentionally not an Android guest pass. The production-quality next step, after native qualification, is an ordinary editor apply/bypass/preview control and a persisted recipe with safe reopen and revision checks. Keep capability labels explicit.
