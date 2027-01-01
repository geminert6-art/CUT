# Windows protected direct render: authenticated internal host qualification

This describes the earlier internal qualification, not the separate [opt-in Windows Trim room source candidate](WINDOWS-TRIM-PILOT.md) or an installed-app pass.

The ordinary Windows launcher, R0 and the existing original-import-only native constructor are unchanged. The additional internal constructor `newWindowsDirectHighWorkspaceForTests` enables the protected 720p30 adapter only in the explicitly started native qualification host. There is no launcher argument, environment switch, public listener, new installer or hardware claim.

**Scope:** a single verified, original-only, small (≤4 MiB) SDR H.264/AVC video, one neutral recorded trim, 1280×720 at exactly 30 fps and ≤120 source/output frames. The bounded native renderer rechecks the actual source clock/fidelity and original receipt and independently decodes stored and presented frames. No authored audio, effects, captions, normalized original, UHD or other frame rate is silently removed or downgraded. The pilot will refuse projects outside the scope.

* Start goes through the established authenticated loopback + origin restriction and requires the current workspace, media revision, caption revision and an idempotent request ID. The server captures canonical document and caption-track identity, then rechecks the active job, project, actual journal head, caption revision/digest and context under the project lock immediately before no-replace publication.
* The host opens only ordinary current-account-private NTFS project handles for fixed assets/jobs/exports. FFmpeg has bounded stdout writers, not a writable document path. One job logically reserves both bounded media streams and 1 MiB for metadata; account-available space must preserve the 128 MiB floor. Already retained output and originals count toward the 32 GiB app media budget. The pilot keeps at most 32 committed exports per project, refuses work if private staging is incomplete and does not remove it automatically. Space estimates are not a guarantee against external disk pressure.
* The active download token holds a read lock on its exact output and receipt. Each authenticated GET, HEAD or single-byte-range request checks the current saved project/revisions and token and serves only the freshly hash-verified read handle, with the exact receipt held immutable during transfer. There is no generic pathname open or recursive cleanup. A request admitted before an edit may finish its existing stream; new requests cannot use stale tokens. No inline review, multi-range, external destination or previous-revision download in this lane.
* Cancellation, refusal, token rotation and app close never remove a committed export directory or modify the selected original. Cancellation requires the current workspace and timeline revision; repeated completed cancellation acknowledgements expose a receipt only for the current caption scope and winning download ticket. A failure after atomic publication is marked **needs review**, not retried as success. Tokens do not survive a restart; automatic rediscovery or deletion of previously committed outputs is outside this pilot.

Actual native entry-point test (test runners must require the **named non-skipped pass event**, not just process exit):

```powershell
$env:CUT_TEST_FFMPEG = (Get-Command ffmpeg).Source
$env:CUT_TEST_FFPROBE = (Get-Command ffprobe).Source
go test -count=1 -json -timeout 10m ./uihost -run '^TestWindowsHighNativeDirectHostHTTP720p30$'
```

The fixture imports a generated 12-frame gray ramp over authenticated chunk upload, edits a six-frame trim [3,9), renders via the real HTTP start/status endpoints, decodes the exact downloaded MP4 bytes to six independently identified source-frame markers, checks token/idempotence and HEAD/GET/Range bytes, current cancellation receipt vs caption-only change, same-scope token rotation, inactive workspace, and superseded timeline revision, refusal of unqualified operations, retained originals/earlier output, and R0 isolation. A Linux regression or Windows cross-build alone does not prove this test passed on Windows. This is not a real hardware, desktop installer, UI automation or UHD/240 benchmark. Native core evidence is separate: [protected 720p30 renderer run](https://github.com/geminert6-art/CUT/actions/runs/53032137580).
