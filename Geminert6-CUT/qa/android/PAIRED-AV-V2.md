# Android V2: a private, bounded A/V trim qualification candidate

**Status:** source and host checks are not Android runtime qualification. This is a separate, hidden test-build lane. A successful hosted run qualifies **only** the exact synthetic short case below on its disposable API 34 x86_64 software emulator. It does not enable any activity, chooser, external file, device, production export preset, signing, UHD/240 fps or endurance claim.

## Why this slice

Ordinary CUT R0 already has a bounded 720p30 audio-capable editor. The experimental high-profile V2 editor previously accepted **silent video only**. This slice proves a way for the V2 journal to keep a video linked to its audio through trim, reopen and actual mux, *before* exposing the pathway to people. It does not duplicate the R0 editor or replace its timeline, calibration, native tests or preset.

- Input gate: landscape progressive AVC SDR BT.709 limited range, 1280×720 at constant integer 30 fps, zero origin, video track 0 only plus stereo 48 kHz AAC-LC at track 1. One strict supported presentation edit, AAC config 1190 or 119056e500 (SBR explicitly absent), no encrypted/extra tracks. The qualification lane **only** accepts this named software environment; at most 96 frames, 96 MiB input, 16 MiB result, private storage/thermal guards. Unsupported media is refused; source is never made silent or downgraded.
- A staged original, a verified packet-preserving AVC derivative and canonical decoded 48 kHz stereo PCM are committed as one private directory. Their sizes and SHA-256 fingerprints bind both immutable V2 assets by project-specific IDs. Only canonical, app-owned, individually linked private files are accepted; the journal and project clock must still match when reopened. A fresh, source-bound trim revision includes the exact half-open range, so an altered same-length cut cannot be rendered under a stale revision. This is local digest verification, not a claim of authentication against compromise of the entire app sandbox.
- Half-open frame trim is on a single 1600:1 sample/frame grid. Native audio uses existing calibrated AAC encoding, edit-list writer, aligned lossy-content verifier and MPEG-4 mux; V2 additionally checks the planned PCM crop byte-for-byte. Named software AVC/AAC have no fallback to hardware or a generic guessed codec. Original video/derivative/output are decoded and the resulting MP4's compressed video packet signature is compared to the verified rendered stream.
- This code is not called by ordinary UI, the silent high-profile UI or production routes. There is no SAF export or grant, hardware attempt, automatic import/resume or API-level change. Never install these disposable QA APKs over a real app.

## Native gate: run only after review

Integrate **all** reviewed sources and tests into the exact approved public CUT CI branch, not private state or unreleased app work. The new choice must be present in the version of the workflow available to GitHub for dispatch. Review the checked-in and mirrored workflow files byte-for-byte. Owner-triggered free public standard runner, pinned tools, zero checkout credentials or user media; no code here dispatches or publishes itself. The existing four modes keep their original defaults and concurrency group; the paired lane uses its own concurrency group.

From GitHub Actions select **CUT Android native emulator qualification → Run workflow → the reviewed branch → software-pair**. Equivalent after review/authorization:

```sh
gh workflow run android-native-qualification.yml -R geminert6-art/CUT \
  --ref <reviewed-branch> -f qualification_mode=software-pair
```

The host verifies a clean exact commit, builds the two QA APKs, uses a disposable matched signer, verifies APK identities, SDK/ABI/native alignment and absence of permissions/providers, and requires the original four instrumentation declarations **plus exactly** `org.geminert6.cut.qualification/org.geminert6.cut.PairedAvQualification`. New paired fixtures/runner are rejected by the other four modes. It independently decodes all 96 input frames and 153600 stereo PCM pairs with FFmpeg, compares the saved reference to samples [12800,76800), and rejects muted, swapped and one-frame-displaced references. Those are host tests, not evidence that Android ran.

The runner invokes only this instrumentation on its newly provisioned empty API 34 x86_64 emulator:

```text
adb -s <owned-disposable-emulator> shell am instrument -w -r --no-test-api-access \
  org.geminert6.cut.qualification/org.geminert6.cut.PairedAvQualification
```

Required fixed stage order and evidence:

| Stage | Required evidence |
| --- | --- |
| qa-build | Paired test switch true, software-UI false, supported API34/x86_64 emulator and 720p30 software scope. |
| fixture | Synthetic asymmetric stereo input/independent reference available; silent V2 admission explicitly rejects the same input **because** it contains audio. |
| pair-admit | Both tracks fully verified; one journal commit contains the intact source pair, recording the exact original digest and 96 input frames. |
| exact-reopen | Close logical handle, reopen from disk after trimming [8,48); revision preserved; exactly [12800,76800), 40 video frames and 64000 stereo PCM sample pairs. |
| cancel-stale | Stale revision rejected, pre-cancelled render returns cancellation, not a partially published success. |
| actual-render | Execute real native software AVC video and calibrated AAC audio paths, write edit and mux, reopen MP4, check timestamps, all video frames, every PCM pair and the private result digest. |
| independent-audio | Reopen and revalidate the finished MP4, select a verified named software AAC decoder for its actual track format, then decode afresh; exact 64000 stereo pairs and zero-relative aligned comparison against independent FFmpeg reference with distinct left/right events. AAC output is lossy, not claimed byte-identical to the source. |
| unsupported-input | Refuse a silent input on the paired path; rejected stage absent afterwards. |
| preservation | Original digest, revision and private store still intact after failure and render. |
| cleanup | Remove owned result and isolated synthetic store; leave ordinary app data untouched. |

The aggregate can pass only the exact source/runner/APK identities, positive pinned KVM/guest evidence, both host fixture checks, a complete ordered host installation/invocation trace with every step passed, all ten ordered guest stages, a successful instrumentation exit and successful private teardown. Only a bounded structured JSON survives; do not upload logs, binaries, raw media or keys. In `CUT-Android-software-pair-summary`, require top-level `passed`, `cleanup: passed`, `qualification.pairedAvSoftwareQualified: true`, initial/final snapshot agreement and `hardwareQualified`, `physicalDeviceQualified`, `ordinaryEditorQualified`, `uhd240Qualified` all false. No criteria are waived for unsupported codecs. Never represent mock-adb, host or static success as a native pass.

## Next gates (not part of this checkpoint)

Even a green run leaves user-facing paired V2 import/export/reopen on the ordinary Activity, real Files picker, device testing, arbitrary MPEG-4 edit lists / VFR / AAC variants, effects and mixed clips, Android 4K/240 admission and exact playback on real hardware, bounded long audio streaming, large-file treatment, thermal/power and hour-scale native export unresolved. If native proof fails, use the first failed fixed stage, keep it non-shipping, fix and rerun. Do not raise limits or publish a preset to hide a failed native qualification.
