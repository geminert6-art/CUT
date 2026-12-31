# CUT — reviewed public Android emulator qualification recipe

**Engineering CI, not a production Android release or verified physical-device build.** This directory deliberately does not install a workflow in `.github/workflows/`, publish a repository, run a public CI job, upload an APK, or retain a key. The repository owner can review and enable `android-emulator-workflow.reviewed.yml` at repository root `.github/workflows/cut-android-emulator.yml`.

Expected reviewed repository layout:

```
geminert6-art/CUT/
  .github/workflows/cut-android-emulator.yml   # owner review/enable only
  Geminert6-CUT/
    platform/android/
    qa/android/ci/
  Geminert6-Suite-Format/
```

The workflow is **owner-only manual dispatch** against the exact checked-out public repository commit, with read-only repository permission, no retained checkout credential, and standard **ubuntu-24.04** GitHub-hosted x86_64 runner. It will not run on a private repository, external pull request, fork, user computer, existing guest, or paid/larger runner. Standard public runner configuration is intentional; no paid service or usage increase is requested. Preserve ordinary executable script modes in the reviewed Git tree (notably `platform/android/tests/device/make-fixtures.sh`, called by the existing build script), and publish only reviewed source, never private checkpoint archives, keys, logs, project media or prior APK artifacts.

## Exact reviewed dependency pins

`pins.json`: all eight official archives use exact byte size + SHA-256; all Android archives additionally use previously reviewed Google SHA-1. This lock is adapted from the same project's authorized OfflineBridge reviewed round5 KVM recipe (workflow SHA-256 `0e1ada1d05e9b608783198fce146dfad4cfc7f2f754a7b111f2ef90ddd3eefa0`). No unreviewed SDK updater or moving emulator/system-image version is used.

| Dependency | Pin |
|---|---|
| Go | 1.27.5 Linux amd64 |
| Temurin JDK | 21.0.13.1+2 Linux x64 |
| golang.org/x/mobile (gomobile/gobind) | v0.0.0-20261210021432-8278c22f72ca |
| Android compile SDK | platform 36 revision 2 |
| Android SDK build tools | 36.0.0 |
| Android platform-tools | 37.0.4 |
| Android NDK r28c | 28.2.13676358 |
| Android emulator | 37.4.5.0 build 17302827 |
| AOSP guest | API 34 default x86_64, pinned archive `x86_64-34_r04.zip`; embedded package revision 2 |
| GitHub checkout | actions/checkout @ 3d3c42e5aac5ba805825da76410c181273ba90b1 |
| GitHub upload artifact | actions/upload-artifact @ cf430e030ddbb5b0abf93d22962f4752f3646cd9 |

The exact pinned Google AOSP image archive was re-downloaded and verified as 720,747,116 bytes with the unchanged SHA-256 and Google SHA-1 in the lock. Its 319-byte `x86_64/source.properties` has SHA-256 `6190262d3fc559151f9bb28977c4e69166e60ad6f10935b03d7296fc36af5d65` and reports package revision 2, API 34, extension 7, base SDK, x86_64 ABI and default tag. Provisioning requires this exact embedded metadata and identity; the archive name is not used to invent a metadata revision. Actual guest boot/KVM/API/ABI and all instrumentation requirements remain unchanged.

Go dependencies use the public HTTPS module proxy and checksum database with reviewed module sums, no toolchain upgrade, private module or direct insecure fallback. Verify actual installed tool versions and x/mobile binary module metadata. Download/verify/extract/remove each compressed archive sequentially in a fresh private runner directory; require sufficient disk space and do not remove runner-installed tools.

FFmpeg/ffprobe are separate **Ubuntu system package synthetic fixture tools**, not present in the CUT product. The standard Ubuntu 24.04 runner inventory does not list FFmpeg. When the two system executables are absent, install only the literal Ubuntu `ffmpeg` package from the official Noble base, updates and security repositories, explicitly requiring the standard Ubuntu archive signing keyring and authenticated repositories. No alternate binary downloads or package names derived from tool output. Require the actual executable package ownership, matching FFmpeg/ffprobe versions, and libx264/AAC encoders; use the exact validated binaries in later fixture commands. As before, this standard OS package and runner OS contents are not byte-pinned; the actual FFmpeg version is recorded and strict actual fixture verification is unchanged. If installation or verification fails, fail without switching binaries or altering the fixture specification. Any normal Ubuntu loader repair is narrowly confined to the fixed allowlisted missing-library mappings previously reviewed, triggered only when the official emulator/ADB loader actually reports exit 127; no repair for guest/KVM/codec/test failure.

## Strict sequence

1. Refuse any environment other than the approved public owner-dispatched standard hosted x86_64 Ubuntu 24.04 job. Verify Git HEAD against the event SHA and a clean checkout. Reject source symlinks/gitlinks; archive only the two explicit tracked sibling source trees, then fingerprint every extracted file path, byte digest, size and actual mode. The source tree must match exactly again after the test.
2. Require an actual KVM device and prove usable hardware acceleration using the exact pinned emulator. There is no software-emulation fallback. Fresh private HOME, AVD, local adb port 5038 and emulator serial emulator-5584; verify loopback/unused ports and that the private daemon has no existing device, then verify precisely one owned API34 x86_64 guest. No physical device or other adb server is addressed.
3. Verify parser/host bridge tests and build the actual CUT Android source using its existing `platform/android/build.sh` with `CUT_ANDROID_WITH_TESTS=1`, exact arm64 and x86_64 native bridge ABIs and reviewed sibling modules. The resulting app and qualification APKs are unsigned until the private CI step.
4. Generate one fresh disposable PKCS12 QA signer, same for app and instrumented target, using password files and protected temporary directory. Verify both actual v2 and v3 signatures and identical signer, APK package/SDK profile, runner target, no declared permissions, native ELF 16 KiB-compatible LOAD alignment and 16 KiB ZIP alignment. The v2 check uses verifier API range 24–27; this is a signature crypto check, not CUT support below API 28. No key, password, signed APK or certificate text is uploaded.
5. Independently extract only the two named synthetic MP4 assets from the **actual signed qualification APK** into private scratch. FFprobe/decode must prove 1280×720, every one of 96 progressive H.264 Rec.709 limited-range 8-bit frames at exact zero-origin 30 fps / 1/90000 grid, no rotation, silence without audio, and exact 48kHz stereo zero-origin 153,600 AAC presentation **and decoded PCM samples** for the tone. Fail before guest testing if the actual fixture does not qualify.
6. Run the actual existing `qa/android/run-emulator-gate.sh` on only the explicitly created guest, exact matched signed APK digests, fresh app installation and the native instrumentation runner. A result must independently report all eight required PASS markers, exit status 0, instrumentation result code -1, and no explicit failure. Compile, host tests, boot or ordinary app installation alone cannot pass. Native MediaCodec/MediaMuxer, original receipt, journal, portable package and MainActivity assertions are real. The installed Android package manager must first report the exact expected instrumentation component and target package. A bounded literal step trace records preflight, both installs, runner registration, output capture, native result and final identity. Failed command/Java/framework output is classified using only a fixed reviewed vocabulary; raw strings, exception contents and device logs are never published.
7. Revalidate unchanged source and aggregate qualification/identity/signature/fixture/KVM checks. Always fail if any required phase, exact marker, identity, source or fixture evidence is absent/mismatched. Stop only owned guest/daemon. Use the verified pinned Go executable with explicit own GOMODCACHE and no network or inherited Go environment to clean read-only private module downloads; validate ownership/path before deleting only the newly created runner scratch including signing material, raw logs and APKs. Record actual cleanup status and fail both aggregate and job if cleanup fails; do not print rm path errors. Upload only `summary.json` aggregate, three-day retention; no logcat, screenshots, raw instrumentation text, guest state, fixture bytes, APK, signing key, password, account data, local user file or token.

Run-specific synthetic source, APK SHA-256 and tool versions, verified flags, marker names, phase statuses, and aggregate result are the only public evidence. A separate bounded operation trace reports exact fixed-vocabulary archive download, size, SHA-256, SHA-1, extract, layout and installed-version check stages and fixture package operations. Only validated operation names and started/passed/failed outcomes appear in CI logs. The raw development log is never published and unknown, malformed, repeated or oversized diagnostic rows are rejected.

## Local verification (2026-12-31 UTC)

- `bash -n` on wrapper/signature recipe; all Python syntax and YAML template parsed. Static archive lock SHA-256 **cdb699941751ce84499f7ad3248d70e41ff83e43a462d24845981a1fa16cf029**.
- Six CI parser/profile/source/loader/signature regression groups and both existing instrumentation summary parser test groups passed; build-only/missing marker, wrong result/API/APK identity, source mutation, unapproved loader name, permission/debug/signature violations, and malformed fixture clock/color were rejected. Local invocation outside approved hosted job refused before boot/provision/signing.
- Actual ephemeral signing/verification of prior compiled **synthetic** unsigned native app + qualification pair passed: matched single disposable signer, v2/v3 verification, APK IDs/min28/target36, actual both ABIs, 16KiB ELF/ZIP alignment, no declared permissions, expected instrumentation runner. Private signer and output were cleaned locally. This is a signature/structure test only.
- After root's fixture-generation-only correction, independent actual profile validator passed fresh silent/tone assets with both 96 exact decoded frame counts and tone exactly 153,600 stereo PCM samples. Local original synthetic SHA-256 values: silent `bde625fa967bd83da1a09a78ce00724165e10d7c3afe9ba0ec1df94a85d66f83`, tone `0e4084cd262b370a67b53b0f3b53a9216490890b9dffa4d3a47c1546d5762c24`. The previous pre-correction qualification APK was correctly rejected for missing strict color metadata. The validated source fixture script SHA-256 `d123eca3ea22bfa6d1aabbaf172186fb7f798132c9a4d0ad358df868e0b93d86`. Encoder versions may change synthetic file bytes; CI enforces actual content metadata/clock/sample requirements, not these one-host example hashes.
- Local cloud has no `/dev/kvm` and no attached permitted Android device. **The actual new public hosted CI workflow and native qualification have not been executed here.** A later real hosted job must establish emulator boot, actual AVC/AAC native execution and output assertions. If codec/timing/filesystem assertions fail, report the actual failure; do not weaken gates. Even a green emulator result is not physical ARM64, Android SAF provider, accessibility, native handset performance, signed release, or store qualification.

Reproduce static-only checks without provisioning or touching a device:

```sh
bash -n qa/android/ci/run-reviewed.sh qa/android/ci/sign-and-verify.sh
PYTHONDONTWRITEBYTECODE=1 python3 qa/android/ci/provision.py --check-lock
PYTHONDONTWRITEBYTECODE=1 python3 qa/android/ci/test_ci.py
PYTHONDONTWRITEBYTECODE=1 python3 qa/android/test_summary.py
```

## Separate high-profile mode

The primary R0 workflow remains unchanged in its required markers and invokes the original native runner by default. Its existing workflow ID and reviewed template now expose the explicit owner-dispatch input `qualification_mode` (default `r0`, alternates `high-profile`, `software-only` and `software-ui`), so reviewed branch dispatch can select the high-profile mode using the existing workflow without relying on registration of the new convenience workflow. The reviewed provisioning, source archive verification, signer, owned KVM guest, fixture checks, cleanup and aggregate-only artifact handling are shared by the new owner-dispatched public `.github/workflows/android-high-profile-qualification.yml`. The APK structure gate now requires precisely the four named instrumentation components with the same target package, not an arbitrary instrumentation count or wildcard.

With `CUT_QA_MODE=high-profile`, the runner additionally invokes `test_high_profile.py`, the candidate host clock/buffer tests, the explicit UHD fixture build and independent `verify_high_fixture.py`, the high-profile native instrumentation component, and `aggregate_high.py`. The old R0 fixture generation mode, native PASS-marker parser and R0 result contract stay in place. A missing/unsupported hardware pair is a nonpassing high-profile result; all case stages, final code, fixture motion/marker evidence, actual exact signed output pair and unchanged reviewed source must match. If the high test fails, it still attempts exact APK digest and guest identity recording before the failed native-result phase is finalized, so unsupported evidence can be attributable without pretending the gate passed. A failed private cleanup retracts both per-profile qualification flags as well as the overall high pass. No raw logs or temporary signed artifacts are published.

Run the host regression suites locally without any remote actions:

```
PYTHONDONTWRITEBYTECODE=1 python3 qa/android/test_high_profile.py
PYTHONDONTWRITEBYTECODE=1 python3 qa/android/test_summary.py
PYTHONDONTWRITEBYTECODE=1 python3 qa/android/ci/test_ci.py
```

A standard reviewed cloud CI run is still outstanding. KVM acceleration alone is not hardware AVC encoder/decoder qualification, and an emulator trial is not a physical device certificate.

## Separate software-only emulator development lane

The already registered owner-dispatch workflow accepts `qualification_mode=software-only`. It uses the same reviewed pinned standard API34 x86_64 KVM emulator, exact source, disposable signer, base fixtures, private cleanup, and aggregate-only evidence. It selects only explicitly allowlisted Android software-only AVC codec identities, verified again on actual configured codecs, and only the 1280×720 30 fps synthetic input and bounded 96-frame source / 40-frame output trial. The independent `SoftwareOnlyNativeQualification` component rejects the actual AVC/AAC media, proves the complete source decode, persists/reopens the exact journal selection, rejects cancellation, renders and independently decodes the private output, and verifies cleanup. Unsupported, missing, failed or mismatched evidence remains a nonpass. Its artifact is `CUT-Android-software-only-summary`.

This is not a fallback or relaxation of the hardware gate, and is never enabled in the ordinary production editor. Prior actual hosted hardware trial 53027768817 installed and launched the instrumentation but reported both named hardware profiles unsupported. A KVM guest is not a hardware video encoder. Even a successful explicit software-only trial is only development evidence, not physical Android hardware, UHD/240fps, high-profile audio, real user media, sustained performance, SAF, release signing, or full editor certification. Hardware qualification remains false. Local compilation and synthetic host parser tests are not actual codec execution. No additional remote run or push has been made by this local source preparation.

### Separate software-only Activity UI trial

The existing owner-only manual workflow includes `software-ui`, alongside default `r0`, `high-profile` and the independent proven `software-only` media mode. Only this new mode sets `CUT_ANDROID_SOFTWARE_UI_QA=1` with base synthetic fixtures; other modes explicitly set zero. The signed APK verifier requires exactly four instrumentation entries on the target and a single exact app-private fixture provider only in the QA UI build. It invokes `SoftwareUiEditorQualification`, strict `software_ui_summary.py` and `aggregate_software_ui.py`. The only retained artifact is `CUT-Android-software-ui-summary` with fixed stages, exact identity and no raw output. Any cleanup failure retracts qualification. Actual synthetic document-result/ContentResolver flow is separate from manual real SAF picker/device acceptance. A successful UI run is not hardware, A/V, UHD, release signing or physical Android qualification. No push or dispatch was performed by this local source preparation.
