# CUT / iPhone and iPad source preview

**Development source only. No Apple native build, IPA, signing, simulator run or iPhone/iPad validation has occurred.** Linux cannot link or execute SwiftUI, AVFoundation and Xcode. The app implementation is intended for an iOS/iPadOS 17+ qualification target; this is not a promise of device compatibility or a release.

The iOS app deliberately reuses the existing native Go bridge at ../android/bridge, despite that historical directory name. That is the same CUT timeline/project core, revisions, receipts and portable .g6project format as the Android source. A separate SwiftUI/AVFoundation frontend uses a small Objective-C shim whose selectors were checked against actual generated gomobile Objective-C bindings. No WebView, browser, server, executable shell invocation, external service, paid dependency, account, Photos-library scan, microphone/Photos permission or network endpoint is included.

## What the source implements

- SwiftUI native desk for iPhone/iPad, native AVPlayer selected-original preview, clip strip, exact 30fps trim/split, reorder/mute/gain/remove, undo/redo and project reopen. Preview seek timing can be approximate. The native timeline core, not Swift UI text, validates each edit and commits autosave.
- Explicit Files selection, security-scoped access and coordinated local regular-file snapshot to a bounded app-private stage. The original is left untouched. No persistent broad folder grant. Native AVURLAsset options forbid media references outside the container, disallow alias data references and prevent cellular/constrained/expensive network access. User-selected cloud provider files may be downloaded by Files at the person's request; CUT operates on the selected private copy only.
- AVAssetReader qualification of all selected video/audio samples. AVAssetWriter recreates only selected decoded video frames (arbitrary frame trim boundaries, not merely GOP-aligned packet copy), renders approved original-audio slices and gain/mute to bounded stereo PCM, writes AAC, then muxes the newly generated video and audio with AVAssetExportSession. It checks independent full output decode, exact frame clock/count, track metadata, coarse Y/U/V frame signatures, aligned PCM windows and sample count/quiet padding. These are evidence checks of a lossy render, not exact pixel/PCM equality. A failure never publishes a misleading file.
- Portable .g6project open/repack by the existing shared verifier. The private journal, original digest receipts, pending-copy record and local paths are not placed in portable metadata. Imported declared originals are fixed; create a new workspace to add local footage.
- User-mediated system document export of a disposable, verified copy. Attempts coordinated digest readback at the selected provider destination; if it cannot be read or does not match, the private verified stage remains pending. Pending saves persist via an atomic app-private record, and the person may explicitly discard the disposable copy. No background network, signing, account, or public publishing.
- Foreground cancellation for media processing; bounded memory and local storage; no promise of finishing exports while suspended. Some synchronous shared Go journal/bundle operations may finish their safe commit before foreground cancellation is observed.

## Qualified-by-design bounds, NOT verified device support

Native import/render currently targets only ordinary local MP4 (accepted brands), unrotated zero-origin square-pixel 1280 × 720 exactly 30 fps, explicit Rec.709 SDR video-range 8-bit AVC, one optional mono/stereo AAC 48 kHz track with continuous exact decoded presentation. Strict profiles reject incompatible files rather than silently downconvert. Imported compatible portable material may preview; unsupported native output preserves project data and stops.

Each original: up to 120 seconds / 256 MiB. New workspace originals: 500 MiB and 24 private project directories (shared core limits). Native export: up to 120 seconds and 64 clips; 96 MiB retained decoded source PCM, bounded repeated source scanning and storage reserve. Render requires AVC and AAC writer capability and rejects unverified encoder delay, output color, timing, audio window or hidden-tail discrepancies. Source geometry, VFR, HDR, 1080p, non-AVC and voiceover rendering are not admitted. Full timeline playback and advanced effects remain follow-up work.

Both mobile adapters use normalized 1/30 source presentation clocks after native proof. Portable documents roundtrip in the Go core; actual cross-host playback/render admission of mobile-origin assets whose container has a different raw timebase also requires qualification. Do not confuse copied project metadata with a successful cross-platform media render.

## Reproducible future Mac simulator gate (no signing/account action)

Prerequisites: macOS with Xcode and installed iPhoneOS/iPhoneSimulator SDKs, iOS 17+ simulator runtime, Python 3, Go 1.26+ (shared core compiled with 1.27.5), and the exact gomobile/gobind version pinned in ../android/bridge/go.mod. The source project and scheme are checked in; tools/project.py regenerates them deterministically without XcodeGen or external package installation. Optional test fixtures use a separately installed local FFmpeg for original moving colors and a simple verification tone/silence, not an app runtime dependency.

From a restored CUT checkout and sibling Geminert6-Suite-Format:
    
    go install golang.org/x/mobile/cmd/gomobile@v0.0.0-20261210021432-8278c22f72ca
    go install golang.org/x/mobile/cmd/gobind@v0.0.0-20261210021432-8278c22f72ca

Only run the above explicitly on a Mac where installing the pinned free build tools is approved; the build scripts themselves install no tool. Put the installed binaries on PATH.

    cd platform/ios
    ./tools/build-binding.sh
    CUT_IOS_DERIVED=/new/derived-output ./tools/build-simulator.sh

This requests an unsigned simulator build-for-testing, not device signing or an App Store artifact. The local binding script generates a static Cutnative.xcframework from the actual shared Go bridge and combines independently built arm64/x86_64 simulator slices. The app source Xcode project references that framework and synthetic test fixture resource folder. For a real simulator test run, explicitly select an installed, disposable simulator:

    xcrun simctl list devices available
    CUT_IOS_RUN_TESTS=1 CUT_IOS_SIMULATOR_UDID=THE_DISPOSABLE_SIMULATOR_UDID CUT_IOS_DERIVED=/another/new/derived-output ./tools/build-simulator.sh

The XCTest suite requests real native journal creation/reopen and portable pack, bounded private copy behavior, exact clock/PCM signature contracts, actual synthetic native AVFoundation decode, trim/split/reorder/gain/restart, actual native render and output verification, and portable import roundtrip. It is expected to fail explicitly if the simulator or device cannot meet the strict codec/storage contract. It has **not been compiled or run** here. No production signing or provision profile is included. Before release, also run on physical iPhone/iPad, verify real Files picker flows (provider failure and destination readback), cancellation/background, pending copy reopen, orientation/Dynamic Type/VoiceOver and memory/codec behavior, and review required reason APIs with the actual linked Xcode binary.

## Evidence from this Linux checkpoint

- Actual generated Objective-C gobind header matched all 24 source shim operations.
- Actual shared Go source-only iOS arm64 and amd64 cross-builds with CGO disabled; Go native broker race test and vet passed. These are NOT a compiled Apple framework nor Apple application.
- Python plist/manifest XML, deterministic project and scheme regeneration, shell syntax and source-contract checks passed. The privacy manifest declares private file metadata, explicit picker metadata, storage capacity, uptime for codec stall deadlines and app-specific preferences; no tracked/collected data.
- Native tool scripts stop with an explicit missing macOS/Xcode error on Linux. Swift, Xcode, native Apple SDKs and Apple runtime are unavailable. There are no observed Apple native test passes, screenshots, IPA or delivered Apple binary.

API references for future Mac review: Apple's official documentation for AVURLAssetReferenceRestrictionsKey, AVURLAssetOverrideMIMETypeKey (iOS 17+), AVAssetWriterInputPixelBufferAdaptor, CMSampleBufferCreateReady, CMBlockBufferCreateWithMemoryBlock and describing use of required reason APIs. The adapter uses public operating-system APIs, not private APIs or entitlement workarounds.

- https://developer.apple.com/documentation/avfoundation/avurlassetreferencerestrictionskey
- https://developer.apple.com/documentation/avfoundation/avurlassetoverridemimetypekey
- https://developer.apple.com/documentation/avfoundation/avassetwriterinputpixelbufferadaptor
- https://developer.apple.com/documentation/coremedia/cmblockbuffercreatewithmemoryblock(allocator:memoryblock:blocklength:blockallocator:customblocksource:offsettodata:datalength:flags:blockbufferout:)
- https://developer.apple.com/documentation/coremedia/cmsamplebuffercreateready(allocator:databuffer:formatdescription:samplecount:sampletimingentrycount:sampletimingarray:samplesizeentrycount:samplesizearray:samplebufferout:)
- https://developer.apple.com/documentation/bundleresources/describing-use-of-required-reason-api
