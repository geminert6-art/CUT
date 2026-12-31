# Android high-profile video candidate

Nothing in this candidate changes the shipping R0 renderer. There is no new export preset, no switch to a software codec, and no device performance claim.

**What can be considered:** one H.264 video track, SDR limited-range Rec.709, square pixels, no crop or rotation metadata, 1280×720, 1920×1080 or 3840×2160 (either orientation), at exactly 30, 60, 120 or 240 constant frames per second. Extra tracks, including audio, are rejected instead of being silently discarded. The four-hour bound is a checked arithmetic ceiling, not a tested phone render duration.

**What preflight establishes:** on API 29+, search regular, non-alias, hardware-only AVC codecs for the *requested* dimensions, rate, color I/O and encoder bitrate. A performance-point flag is vendor metadata, not a speed promise. Layouts that cannot supply the requested surface or flexible YUV are not guessed. Native file or network paths are not accepted here. The runtime guard checks cancellation, severe heat and available space on Android's internal files volume.

**What still gates use:** open a user-authorized file in the existing private ingest path; check the full track list and encryption status. Configure the exact named encoder and decoder, verify actual image planes, SDR/range and consecutive presentation timestamps, handle cancellation/space pressure safely, and independently decode the finished staged file before showing or publishing any result. Exposing a UI preset requires device evidence for that configuration; a host test, an emulator, and capability enumeration alone do not qualify a phone. No audio or caption rendering is added by these components.

With `JAVA_HOME` and `ANDROID_HOME` set to a local JDK and SDK 36, run `bash platform/android/tests/run-high-profile-host.sh` from the module root. This compiles against the Android SDK and checks exact four-hour clocks at all four rates, duplicate/omitted/extra samples, range errors, and pure geometry/hardware identity rules; it never executes a hardware codec.
