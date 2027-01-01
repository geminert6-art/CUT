# CUT Paired Lab — Android software-only editor pilot

**Where this runs:** the normal CUT editor and its existing experimental video-only Activity are unchanged. An additional **CUT Paired Lab (QA)** launcher is compiled only into an explicitly enabled *disposable* test APK. There is no link, class, alias or fixture provider in an ordinary app build. Do not install this QA app over someone's CUT installation. **The gated target is the API 34 x86_64 ranchu/goldfish emulator**, not an Android phone. No newer platform support, hardware, UHD/240, hour-length import/export or production release is claimed.

## Using the test app

1. From the fresh emulator's launcher choose **CUT Paired Lab (QA)**, then **Enter paired software lab**. Launching it alone never picks, scans, imports, plays or exports media.
2. Choose **Open a local MP4…** through Android Files. Only explicitly selected, currently available seekable local files are read. The descriptor is opened read-only, must have a bounded size, and is rechecked after copying. A provider may not support this restricted mode. CUT takes no persistent URI grant and never opens a source for writing. The laboratory accepts one strict layout: limited-range progressive Rec.709 AVC 1280×720 CFR 30, then AAC-LC stereo 48 kHz with a supported presentation edit, up to 96 frames / 96 MiB. Both roles must qualify; a silent video, unsupported edit, extra track or codec is refused. Require free private working space. See [paired engine admission](PAIRED-AV-V2.md).
3. Enter the first frame and an **exclusive** end, for example **8** and **48**, then **Apply linked trim**. The UI shows **40 frames / 64,000 stereo sample pairs** for that range. Unapplied or invalid edits disable rendering. Last project and selection can be reopened; previous imports appear under **Reopen a saved project** (opaque private IDs, not external filenames).
4. Choose **Render and verify both tracks**. A finished job must bind the private verified output to this exact project, source digest, selection revision and frame/sample counts. It uses the prior named software AVC and AAC engine. The output limit is 16 MiB. **Cancel** requests a stop; a completed atomic commit is not undone. Once the receipt commits, bounded readback finishes despite a late cancel; an unreadable durable receipt blocks editing until it can be reopened. A lone interrupted AtomicFile .new is not a committed receipt. A closed/recreated Activity revalidates a pending receipt. A cancelled/failed import discards its own incomplete stage. Abrupt process termination mid-import can leave an abandoned private stage (four-stage cap); no automated purging of potentially useful recovery data or unseen projects is claimed. A saved and intact *stale* render can be discarded, not previewed or exported as the newer edit.
5. **Play verified picture + stereo** plays the finished local MP4 using Android's ordinary playback stack and stops when the screen is hidden. This is not pre-render editing playback, a frame-accurate monitor, an independent validation of speaker channels, a promise of a particular playback codec, or export qualification.
6. **Save verified copy as…** uses Android's local Create Document picker. This pilot requires a fresh, zero-length, seekable destination permitting reopen/read/write. The app first reads to ensure empty, opens without truncation, checks the descriptor, copies, fsyncs, reopens independently, and compares bytes/hash. It will not intentionally overwrite a source or existing file. A provider may leave a partial file on write failure: the private verified output is retained and a *new* empty destination can be chosen. No new software or storage/network permission is requested.

## Isolated runner (never run by ordinary automatic CI)

The reviewed owner-dispatched public-runner workflow has a distinct `software-pair-ui` choice (default remains R0) and artifact `CUT-Android-software-pair-ui-summary`. Publishing/dispatching is a separate authorized action. Require the exact source SHA/tree, source snapshots unchanged, pinned tools and genuine KVM guest, both fixture reference checks and exact signed APK identities with no permissions, 10 ordered host stages, 16 guest stages **with exact recovery, playback/stop and stale Keep/Discard markers**, and final private cleanup. On any failure, qualify nothing; only bounded aggregate evidence is preserved.

Build with the same local JDK/Go/SDK36/NDK dependencies as the Android source; set a fresh external output directory. New mode is mutually exclusive with high fixtures, silent software UI and headless paired QA. It never enables a device fallback, changes ordinary release presets or starts a job remotely.

```sh
export CUT_ANDROID_WITH_TESTS=1 CUT_ANDROID_PAIRED_UI_QA=1
# Set JAVA_HOME, ANDROID_HOME, ANDROID_NDK_HOME, ANDROID_BUILD_TOOLS,
# CUT_ANDROID_OUT and existing Go/gomobile PATH first. Use unsigned outputs
# only as inputs to this DISPOSABLE test signer; never production keys.
bash platform/android/build.sh
bash qa/android/ci/sign-and-verify.sh "$CUT_ANDROID_OUT" "$CUT_ANDROID_OUT/signed" "$CUT_ANDROID_OUT/signing.json"
# On a reviewed KVM host with an already-running FRESH and disposable
# API34 x86_64 Android emulator, explicit absolute adb path + emulator serial:
export CUT_QA_ADB=/absolute/path/to/adb CUT_QA_SERIAL=emulator-5554
export CUT_QA_APP="$CUT_ANDROID_OUT/signed/app.apk" CUT_QA_TEST="$CUT_ANDROID_OUT/signed/test.apk"
export CUT_QA_REPORT=/new/absolute/path/for-private-pair-editor-results
bash qa/android/run-paired-editor-local.sh
```

The driver independently checks signed APK identity, isolated components and synthetic fixtures including phase-separated audio beacons. It positively matches the exact guest, refuses existing CUT packages, requires all ten ordered installation/invocation steps, exact signed file identities before/after and all sixteen ordered native widget stages. No network is needed for this driver when the SDK, APKs and guest already exist. It never starts a hosted CI job, purges a user's device or releases artifacts. The operator owns and tears down this disposable guest after testing.

### Precisely what is and is not proved

- The instrumentation drives actual decorated Activity widgets and Android's Activity-result and ContentResolver path, including fresh-file checks, two renders, negative controls, native output read-back and private stereo-output preview. Picker selections are **synthetic ActivityMonitor results backed by a QA-private provider**; real DocumentsUI tap/navigation, provider-specific behavior, user-selected media and listening on device require separate manual validation. A scripted press of a widget is not a hardware touch test.
- To qualify, an independent reopen of the saved copy checks exactly 40 decoded AVC frames, 64,000 stereo sample pairs, duration/edit and a non-dual-mono reference. Numbers in the UI, parser fixture tests, signing and a successful build do not substitute for executing the real guest.
- Required native stage order: opt-in, cancelled picker, paired import, unsupported source preservation, exact trim, Activity reopen with an interrupted first receipt write (lone .new), precommit render cancellation, actual native render and deterministic cancellation immediately after receipt commit, verified copy preview with first-frame event or measured media-clock advance and actual Stop, pending receipt reopen, refuse writing the original, mismatched read-back retains a private result, successful saved-copy read-back, independent native decode of that actual copy, stale-revision refusal/reopen plus real Keep and confirmed Discard dialogs with intact newer selection and original, and cleanup.
- Host parser and build checks alone must be reported as **host only**. No automatic publishing or shipping exposure. The previous green headless paired engine test is different from this Activity; native editor, local OS picker, hardware/physical device and high-resolution claims remain unqualified pending their own evidence.

### Next release gates

Run this exact source APK against the disposable native widget gate, fix real failures and retain the bounded report. Then exercise Android Files with an actual local input and empty created destination (including cancel, app restart, unavailable provider and nonempty-file refusal). Audit accessibility in TalkBack, portrait/landscape and large type. Independent hardware qualification, actual representative phones with sustained A/V load, and broader input/media compatibility must precede any switch of the default Activity or advertised hardware capability. There is intentionally no production promotion switch in this checkpoint.
