# Authenticated protected paired trim host candidate

**Internal test host, not a shipping editor/installer/launcher capability.** This internal test constructor is not enabled by a production flag, environment setting, ordinary host, effects host or Android lane. The later separately marked, explicitly opted-in [Linked Edit Room candidate](WINDOWS-LINKED-ROOM.md) uses this paired service through restricted room routes; it is not installed-app certification. There is no fallback to silent rendering or general FFmpeg file-path operations.

## Scope

- Separate protected `paired-profile` collection and format marker, reusing the existing NTFS private directory/asset transaction, bounded upload, journal and authenticated local HTTP lifecycle.
- One user-selected original MP4, at most 4 MiB and 1–120 input frames: progressive H.264 1280×720, 30 fps, SDR BT.709, AAC-LC 48 kHz stereo. Exact qualified H.264/AAC edit lists and clocks are required; many other valid MP4s are refused.
- In the isolated host, ordinary generic editing is disabled. Typed `paired-av` upload independently validates the two tracks and complete presentation PCM under the pinned original handle. One durable receipt binds the original digest and typed stream descriptors; opening the project re-verifies exact two-member original/receipt identity.
- A typed linked trim command with distinct fixed asset/track/clip/group identities and exact start/inclusive, end/exclusive frame ordinals atomically updates both lanes and the program duration. Unknown, incomplete, duplicate or ambiguous numeric request members, stale revisions, disjoint clocks, effects and out-of-range intervals are rejected. History replay, undo and redo preserve the link.
- Rendering requires the exact saved workspace, media and caption revision, empty caption scope, all current source evidence, protected storage/quota and one active reservation. The prior approved silent and effects paths keep their independent admission. Paired export additionally records audio present and exact stereo sample-pair count. Neither effect/LUT nor caption content is silently dropped.
- Commit rereads both source and receipt, and the current exact saved timeline/caption scope under the job lock. The normal no-replacement atomic publish and download-handle checks still apply. Paired download tokens are current-scope only. The exact authority and immutable output are reverified before opening each read stream, not continuously during a transfer. A changed source/receipt or a different saved revision/caption denies the ticket while that scope differs. Restoring the same independently verified source/receipt may permit the same current ticket again. Switching workspaces or restarting retires the ticket without deleting committed files.
- User-visible media cannot be returned by a previous token, alternate encoded path, query or multi-range request. A single bounded byte range and authenticated GET/HEAD use the same independently verified committed output/receipt.

## Evidence and gates

Portable actual ingress test checks all 76,800 original presented stereo pairs against a separately decoded source, including silence rejection. Portable journal tests check exact frame/sample alignment, atomic failure, stale revision, undo/redo/reopen. The paired receipt and nested request tests refuse unrelated/invalid receipt types and duplicate, fractional or null frame requests. The core two actual synthetic outputs are documented in `streammedia/WINDOWS-PROTECTED-PAIRED.md`.

With Go 1.27.5, `GOWORK` set to the module workspace and explicit qualified FFmpeg/FFprobe executable paths:

- `go test -count=1 -race -run '^Test(ProtectedPairedOriginalDiscoveryActual|NativePaired|LimitedCapture|ActualLimitedCapture)' ./streammedia`.
- `go test -count=1 -race -run '^TestPairedPilot' ./timeline2`.
- `go test -count=1 -race -run '^Test(PairedReceipt|PairedTrimRequest)' ./uihost`.
- **Required actual Windows native host gate:** `go test -count=1 -short=false -race -timeout 8m -run '^TestWindowsNativeProtectedPairedHostHTTP720p30$' ./uihost`. The checked-in owner-dispatched Windows qualification step verifies the exact commit and approved tool archive and requires the named test/package pass without skip.

The Windows HTTP test uses only independently generated picture markers and two distinct stereo channels. It checks actual authenticated uploads/download bytes, malformed input rejection, linked trim changes, two independent exact render intervals (40f/64,000 stereo pairs and 16f/25,600), actual per-frame visual markers and per-frame stereo channel correlation, AAC presentation/priming, exact HEAD/GET/range, anonymous/wrong-origin refusal, stale source/current saved timeline/caption scope, cancellation after encoding, unchanged original/previous committed result, workspace switch, reopen and host restart.

The shared Linux renderer and portable source/receipt/journal tests and Windows host cross-build are **not** actual Windows HTTP qualification. The protected Windows core's previous actual qualification does not itself prove the new ingress or HTTP host. An installed release requires separate UI, launcher, physical device and distribution tests; no 4K/240, longer-project, codec, hardware, or general compatibility claims are made.
