# CUT Effects Room — separate opt-in Windows x64 pilot source candidate

**This is not a released or installed-app certification.** CUT's previously passed native protected 720p30 effects core and authenticated internal HTTP fixture are distinct from this subsequent user-facing Room. Ordinary CUT, R0, the existing opt-in Trim Room, the existing installed-trim gate, Android and Apple defaults remain unchanged.

## Explicit local entry and scope

A privately built, reviewed x64 Windows host and launcher can be exercised by the separately authorized **standard non-elevated, non-administrator** user's account:

```
CUT.exe --windows-effects-pilot
```

The separate entry uses the existing reviewed OS file-choice workflow to request the original authorized Gyan 7.1.1 full-build ZIP and its matching local ffmpeg.exe and sibling ffprobe.exe. The known-folder path, original archive/entry digests, locked ordinary files and parent directories are verified exactly. The launcher may also be invoked with the existing strict three explicit local tool arguments. Neither path downloads a dependency or searches the user's PATH; the private host sanitizes only its own process environment as the previous trim host does. It refuses a mismatched tool, non-native-x64 OS, failed token query, elevated/effective administrator, unavailable private fixed NTFS parent or existing unrecognized room. It has a distinct fixed LocalAppData folder `Geminert6-CUT-Windows-Effects-Room-v1`, distinct marker, no-share zero-byte session lease, isolated ephemeral IPv4 loopback listener and distinct readiness scope. The test-only internal effects collection constructor/marker is not the Room startup path. No default launcher setting, public listener, broad high-profile access or installer shortcut is added.

The separate embedded shell reuses the reviewed one-use bootstrap and exact origin-bound header authorization. It stores the capability only in origin-keyed sessionStorage under its own key, removes the bootstrap fragment from the visible URL and uses `credentials: omit`, no-store, no-referrer, no redirects. No ambient cookies. All project/source/LUT/saved/render/download routes require the existing exact header, local host and origin rules. Duplicate selected-LUT headers, unknown room routes, generic high/R0 editing paths, and unverified parameterized paths are refused. The Room's atomic command cannot be sent through generic high-profile editing.

## User interface

1. Create or reopen a named private project. Select one explicitly chosen silent MP4 file from the browser local file picker. The accepted profile is **1280×720, exactly 30fps, progressive H.264/AVC, limited-range SDR BT.709, square-pixel zero-rotation, original-only, ≤120 frames and ≤4 MiB**. A second source requires a separate project.
2. Select one supported 1D .cube (≤64 KiB, ≤4096 entries). The same selected raw bytes and evaluator digest are stored in one bounded immutable protected LUT receipt, separately accounted toward project storage. Identical import is idempotent; no replacing the slot. The UI shows the verified selected receipt fingerprint.
3. Choose In (inclusive) and End (exclusive) by exact frame number. Set LUT intensity 0.1–100%, crop margins per edge (0–99.9% with opposite sides totaling less than 100%), and a linear two-position move between the first and last displayed frame (x/y offsets ±100% of the canvas in 0.1% steps). Nonzero motion requires at least two frames. The geometry diagram explicitly is not a media preview. A valid Save effects commits range, duration, stable clip IDs, grade and movement as **one** journal revision using the selected receipt and exact current workspace/timeline/caption scope. The prior revision and its original media remain intact if admission or save is refused. Unsupported edits are never silently dropped.
4. A dirty draft cannot render or expose a prior download. Export saved effects runs the already established protected renderer under the exact current owner/revision/empty-caption/LUT/source receipts. Cancel uses the existing job boundary. Save verified MP4 fetches only the current opaque scoped download token, checks output profile, exact LUT digest/intensity, byte limit, content type, declared scope/caption/output SHA headers, exact length and full SHA-256 of the received bytes, then rechecks current saved look and winning ticket before a browser-local Blob download. Previously published media is never overwritten; switching projects, changing saved scope, cancellation and restart do not resurrect old tickets. Quit refuses busy work.

No audio, captions, 3D LUT/.3dl, speed ramps, arbitrary keyframes/zoom/rotation, multi-track, program playback, hardware encoding, UHD/240fps, or full native editor claims. Room rendering is a narrow short software fixture scope; it does **not** claim to replace CUT's broader cloud editor. Signing and standard-user installer/launcher/Edge/browser-picker acceptance remain distinct. Native metadata-crash orphan accounting, longer retention/endurance and broader distribution must be reviewed separately before release.

## Verification gates

* `TestEffectsRoomAtomicEditAndReplay`: portable exact one-revision journal command, stale and malformed settings refusal, preserved identity, reopen, restricted shape.
* `TestEffectsRoomNarrowRoutes`: actual loopback header-auth route restrictions, old/generic route denial, duplicated LUT header, unselected transforms and immutable selection.
* `TestEffectsRoomPortableHTTPRealRender`: real selected source and LUT through the restricted Room HTTP surface on a Linux fixture; real portable CPU-composited bytes, fixture-only adapter to the native receipt schema, exact GET/Range, two independent five-frame renders and 180 analytic RGB samples. Not native Windows storage evidence.
* `TestEffectsRoomPortableChromiumWorkflow`: real browser form/file-input and download interactions in the same explicit portable fixture; tests origin isolation, no cookies, dirty scope, invalid crop, revision re-open, two genuine portable CPU downloads/pixel checks, and forged changed-LUT receipt refusal. Requires an explicitly available local Chromium executable, Python Playwright and pinned local FFmpeg/FFprobe. In this cloud snapshot the installed Chromium binary was missing and the authorized cloud browser could not reach the temporary loopback-only static probe; browser/visual gate remains **pending**, not passed.
* `TestWindowsEffectsRoomRestrictedHostActual`: named native Windows backend acceptance gate, requires native protected NTFS fixture and pinned local media tools. It uses only the test-only collection constructor and the same Room header-only routes/state/save command, actual native protected renderer and verified download lease. Includes deterministic cancellation after actual encoding/proof and before publication, old receipt/token/scope handling, native retained output and original bytes, no leftover stage. This gate does not call the separate user-facing standard-user startup or lower any token policy. It must run and pass on exact reviewed native source; cross-compilation is not a runtime result.
* Separate standard-user **installed** acceptance is still absent for Effects Room. No change to the prior installed-trim workflow or its elevated-runner refusal. On a separately approved clean native x64 standard-user account, verify exact source/build/publisher media digests and native browser launch/dialogs, render/download, quit/reopen, signed/unsigned installation limits and R0 untouched. Do not elevate, create/change accounts, impersonate a lesser token, change existing ACLs, weaken preflight, or use an existing valuable user profile to obtain a pass.

Example local fixture commands from the CUT module (absolute trusted tool paths required):

```powershell
go test -json -count=1 -race -timeout 8m -run '^TestWindowsEffectsRoomRestrictedHostActual$' ./uihost
```

Linux, with `CUT_TEST_FFMPEG`, `CUT_TEST_FFPROBE` and optionally `CUT_TEST_EFFECTS_ROOM_CHROMIUM` set to verified local executables:

```sh
go test -count=1 -race -run '^TestEffectsRoomPortableHTTPRealRender$' ./uihost
go test -count=1 -run '^TestEffectsRoomPortableChromiumWorkflow$' ./uihost
```

Require exact named non-skipped native test events before reporting native Room backend qualification. Neither a source-level pass, synthetic fixture, PE build, failed browser launch nor previously successful protected internal HTTP gate establishes actual Windows user-facing or installer qualification.
