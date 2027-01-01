# CUT Linked Edit Room — separate opt-in Windows x64 pilot source candidate

**Not a released/installed-app certification.** The separately qualified native protected paired A/V core and authenticated internal paired HTTP host are earlier gates. This Room is a narrow user-facing interface to that protected host. Ordinary CUT, R0, Trim Room, Effects Room and Android remain unchanged. No automatic installation, new installer shortcut or platform-wide support claim.

## Explicit standard-user local entry

A separately reviewed, privately built native x64 launcher/host accepts the explicit opt-in:

```
CUT.exe --windows-linked-pilot
```

The startup uses the previously reviewed OS tool-file selection workflow or existing strict three local tool-file arguments. The authorized original Gyan 7.1.1 full-build ZIP, matching ffmpeg.exe, sibling ffprobe.exe, archive/entry digests and ordinary locked local files/parents must all verify. It does not fetch dependencies, modify system PATH, elevate, select arbitrary media paths, change existing permissions, or create user accounts. A failed token query, elevated token, effective administrator, non-native-x64 OS, unrecognized room or unavailable private NTFS root is refused. It uses a distinct fixed known LocalAppData folder `Geminert6-CUT-Windows-Linked-Edit-Room-v1`, distinct collection marker/readiness scope, zero-byte no-share session lease and ephemeral IPv4 loopback endpoint. No ordinary launcher setting or installer behavior is changed.

Its separate static shell uses one-use bootstrap and exact origin-bound header authorization, removes the bootstrap fragment, holds the capability only in origin-keyed sessionStorage under a distinct key, and uses credentials omitted, no-store, no-referrer and redirect refusal. Ambient cookies do not authorize anything. Generic high-profile/R0 endpoints, raw media paths and the Effects Room LUT route are excluded. Duplicate upload offset/content-type headers and unrelated upload kinds are refused. These restricted routes are not the broad internal paired API.

## User-visible workflow and exact scope

1. Create or open a named private project; select one local MP4 in the browser file picker. One original only, at most 4 MiB and 1–120 input frames; progressive H.264 1280×720 at exactly 30fps, SDR BT.709, AAC-LC stereo at 48kHz, exact qualifying paired edit lists and clocks. Some otherwise playable MP4s will be refused. The immutable original, complete typed PCM/source receipt and exact presentation duration must verify. No silent video fallback.
2. Choose In (inclusive) and End (exclusive) by exact integer frame ordinal. Both linked video and audio ranges follow one selection. The diagram describes the range, not media playback or a waveform. Every retained picture frame corresponds to 1,600 stereo sample pairs. An explicit Save linked trim atomically persists both tracks with fixed identities, duration and exact current workspace/timeline/empty-caption revision, or leaves the previous saved project intact. Reopening recovers the saved range and exact source receipt. No independent audio or picture edit is accepted.
3. A dirty or stale draft cannot export or present an older download. Export saved pair invokes the existing pinned native protected paired A/V publisher against the exact saved scope. Cancellation remains explicit, including before commit; no replacement of an earlier output. Save verified MP4 requires the paired receipt's exact current workspace/timeline/caption revision, audio presence, 720p30 scope, exact stereo sample-pair count, ≤4 MiB bounded size, declared content type/length/scope/output digest and matching audio headers. The browser streams under that cap, verifies full SHA-256 and rechecks the saved selection and winning download ticket before creating a local Blob download. A wrong sample count, silent or unmatched receipt, stale token or changed scope fails closed. Workspace change and restart retire the old ticket; committed output files and original are not overwritten. Quit refuses busy work.

No playback, waveforms, gain/pan, mute, captions, LUTs, speed ramps, independent trimming, multitrack compositing, UHD/240fps, hardware or long-project claims. This is a deliberately narrow short paired fixture; it does not replace CUT's broader editor. The previously released installers/default entrypoints are not altered.

## Evidence and qualification boundaries

- `TestLinkedRoomPortableHTTPActualStereo` exercises actual restricted loopback routes, real upload/typed original and linked journal, malformed/stale scope refusal, cancel/reopen and two rendered downloads. On a portable Linux test fixture, the real shared portable paired PCM/render/proof pipeline produces flattened exact AAC clocks. A conventional seekable FFmpeg AAC fixture did not meet the original exact paired edit-duration check; the test was changed to use the accepted shared paired publisher, not weaker clock tolerance. The adapter and bridge are compiled only into tests, use explicit synthetic originals and bounded temporary storage and never provide a product fallback. Their receipt uses the native paired profile schema for the Room's contract, not native execution evidence.
- `TestLinkedRoomPortableChromiumStereo` passed with a verified preinstalled Chromium executable and Python Playwright. Actual file chooser, linked save/reload and two exact 720p30 downloads (40 frames/64,000 stereo sample pairs and 16 frames/25,600 pairs), independent 672 visual marker checks and 112 per-frame channel correlations; dirty/forged-silent/wrong-sample/header/stale refusals, origin isolation, reopen and narrow layout. Portable screenshot reviewed at desktop proportions. This is actual browser interaction with the test-only shared portable encoder, **not** an actual native Windows browser/launcher test.
- `TestWindowsLinkedRoomRestrictedHostActual` is the separate mandatory native Windows backend gate. It uses the existing test-only native protected paired collection and actual restricted Linked Room routes, typed paired original, native protected publisher/commit/download lease, two exact rendered intervals, independent picture marker/stereo sample correlations, stale/cross-origin/header handling, deterministic cancellation after encoding but before publication, original/prior output retention and workspace reopen. It does not invoke or weaken standard-user startup. Windows cross-build is not proof it ran; require exact named unskipped test and package pass on the reviewed source.
- Native standard-user **installed** launcher, file-picker, browser and signing/distribution acceptance remain separate and unverified. The existing installed-trim preflight refusal on an elevated runner is not to be relaxed. Do not impersonate a non-administrator, elevate, modify existing user accounts or permissions, or turn this fixture into an installer certificate. Native resource/endurance and orphan metadata accounting also remain distinct qualification work.

From the CUT module, with `GOWORK` set to its workspace and explicit trusted local `CUT_TEST_FFMPEG` and `CUT_TEST_FFPROBE`:

```sh
go test -count=1 -race -run '^TestLinkedRoomPortableHTTPActualStereo$' ./uihost
# Set CUT_TEST_LINKED_ROOM_CHROMIUM to an existing trusted local browser binary.
go test -count=1 -race -run '^TestLinkedRoomPortableChromiumStereo$' ./uihost
```

On the exact qualified native Windows backend fixture (pinned tools and private NTFS root):

```powershell
go test -json -count=1 -short=false -race -timeout 8m -run '^TestWindowsLinkedRoomRestrictedHostActual$' ./uihost
```

Require actual per-test named run/pass and package pass, zero skip/fail, before claiming Windows Room backend acceptance. A native backend pass does not waive the standard-user installed UI gate.
