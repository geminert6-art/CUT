# CUT internal Windows V2 host fixture

**Experimental adapter, not an enabled app feature.** There is no new launcher argument, public CLI switch, environment toggle or native high-profile release. The existing Windows production constructor still rejects Windows, including when asked to start the Linux development editor. The only opt-in entry is the internal-package test constructor newWindowsHighWorkspaceForTests. It requires a new or existing explicitly private high-profile collection on local NTFS.

## Implemented candidate

The native collection pins the protected root and projects directory, verifies the FORMAT marker via a bounded native handle and creates project directories and metadata with CREATE_NEW publication. Protected project/assets handles are cached with a bounded 32-project limit and checked on access; the existing separate V2 timeline and caption journals provide their own native revision/identity checks. No migration, R0 files, ordinary launcher or existing project metadata is changed.

The native original-import route preserves the authenticated same-origin HTTP chunk job and exact workspace/revision/request pin. This gate accepts **only** the pre-existing exact video-only AVC/MOV and verified stereo 48 kHz PCM profiles. Declared byte lengths, current owner/ACL, immutable staging identity, and caller quota are checked. The native upload writer is bounded and append-only; the received SHA is independently compared with a flushed closed-handle re-read. FFprobe and read-only PCM decoder use only the qualified application-private original path. During that probe the ordinary file is pinned against write/delete sharing, the unique transaction stage has an exclusive delete lease, and a no-delete-sharing chain of ordinary local NTFS ancestor handles is held through the assets parent. An unsupported share, lexical path, reparse, directory/volume identity or ACL refuses the probe. The existing local-format and protocol restrictions in the selected-media probe continue to apply.

After probing, close the source read handle, stage the canonical receipt via the native write-through/checksum method, and verify/publish the complete asset directory with the prior no-replace transaction. Reopen the named asset, verify all original/receipt bytes and profile, and only then commit the source reference to the timeline journal. Cancellation, failure, or uncertain post-publication journal results never delete a previously published asset. Explicit cleanup of a failed private ingress is bounded, handle-relative, nonrecursive and never touches selected user files. Stages lost through process exit count toward admitted storage and can be recovered with the documented orphan API. No automatic orphan deletion is enabled. Original data is byte-preserving.

Opening/reopening a source through the native backend reads protected receipt bytes, uses the same strict canonical receipt decoder as Linux, verifies the complete supported two-member source manifest using the independent original digest, then retains checked identity evidence for state views. Native asset accounting uses bounded private directory enumeration and actual protected file sizes. Linux-only code paths retain their existing selected-media behavior.

## Intentionally disabled

- Windows normalized audio and proxy creation/delivery, LUT-file import, beat-marker decode, program-frame preview and export are not qualified by this candidate. Their capabilities and relevant routes are refused in the experimental host; no FFmpeg output path inside a native transaction is enabled.
- Native original probe paths use a held no-delete NTFS ancestry and locked original handle, but this is not a sandbox for a hostile current-account process or administrator changing mount configuration, nor proof for all third-party tool sharing modes. We do not yet have actual Windows FFprobe/PCM execution evidence.
- No actual Windows consumer installer, browser launch, hardware decode/encode, render, disk-full behavior, media output durability or physical power-cut certification is claimed. External generated derivatives require a separately qualified private writing and bounded native import path; do not bypass it by writing arbitrary paths. Streaming long media and actual installed app integration remain separate tasks.

## Native CI fixtures (not yet executed on Windows)

Configure explicit installed/pinned FFmpeg and FFprobe executables, then run the non-short tests on the native NTFS runner:

```powershell
$env:CUT_TEST_FFMPEG = (Get-Command ffmpeg).Source
$env:CUT_TEST_FFPROBE = (Get-Command ffprobe).Source
go test -count=1 -race ./timeline2 ./uihost -run 'TestWindowsJournal|TestWindowsHighStorage|TestWindowsHighAsset|TestHighAssetProof|TestHighPhysicalWindowsVolumeRoot|TestHighWindowsQuotaAccounting'
```

The new tests cover protected source ingress, exact chunk bounds and locked read, atomic publish and verified reopen, native authenticated collection/new/reopen, R0 isolation and explicitly refused unqualified routes. The original-import integration fixture generates actual 12-frame 720p240 AVC and 2400-pair exact PCM test files with the specified tools, exercises chunk ordering and incomplete completion refusal, checks exact byte receipts and confirms originals unchanged. It intentionally skips if explicit tools are unavailable; for qualification, that skip is an untested gate, not success. The Windows HTTP fixtures must run with a private current-account-owned NTFS parent; a failure to create it is a genuine qualification failure, not a reason to weaken ACLs.

Current cloud verification: Linux existing host tests and actual Linux authenticated import/render regressions, plus Windows x64/ARM64 fixture and production cross-builds/vet. This environment has no native Windows runtime. Treat the native test sources as ready for execution, not a passed Windows feature gate.
