# CUT local development host — real selected-media editor

The host uses the frozen portable timeline and immutable journal. It provides an authenticated, loopback-only development editor with actual file import, preview, edit, revision-bound autosave, retained projects and verified H.264/AAC MP4 export. It is not yet a native OS release, general codec certification, production network server or App Store build.

## Run

From the CUT root, with Go 1.23+ and independently installed FFmpeg/ffprobe with libx264/AAC (the source does not bundle codecs):

```sh
go build -buildvcs=false -o cutdesk ./uihost
./cutdesk --workspace /tmp/new-cut-private --ui-dir ui --port 0
```

The local workspace is a private project collection with a separate immutable journal and receipt-backed assets per project. The workspace must either be nonexistent or a previously created CUT workspace. On startup the host prints one ready JSON line containing the ephemeral IPv4 loopback origin and one-use bootstrap URL. Open that exact local URL; it redirects to `/` and authenticates using a random HttpOnly SameSite=Strict cookie. No external address is listened to. Ctrl+C closes the host and cancels active processing. Completed edits remain saved. If a process was killed before releasing its exclusive local-workspace lock, inspect the workspace and confirm no host is using it before manually removing the stale lock; never delete journals/assets. No automatic overwrite or silent recovery.
 
Optional `--fixture-dir /explicit/generated-dir` initializes the exact prior synthetic alignment study only on a fresh workspace. Otherwise the first project is empty. Explicit `--ffmpeg /local/executable` and `--ffprobe /local/executable` override installed PATH; no downloads or remote processing. The UI is loaded from a fixed local asset allowlist; no external scripts or fonts.

## Source and export profile

**Direct import:** one explicitly selected local MP4 or MOV, max 256 MiB; one progressive H.264 video, 8-bit yuv420p with explicit Rec.709 primaries/transfer/matrix, square pixels, exact decoded zero-start CFR 30 fps, no rotation, even dimensions max 1920 each and no more than 1080p pixel area, ten-minute input bound. Optional second stream is mono/stereo AAC or signed PCM 48kHz, zero start. Unknown/extra streams, unsupported rate, unspecified color or rotated/VFR video reject with visible explanation. The original file is copied, hashed, decoded/probed, then a verified browser-compatible MP4 preview is created. Duplicate byte-identical direct assets reuse original bytes and insert a new clip; distinct same-name files stay separate. Unused assets remain retained for undo/reinsert.

**Explicit preparation:** the UI may request a new 720p 30fps editing copy via the separate `ingest.Normalize` adapter, with independent consent for treating unspecified color as Rec.709. The uploaded original is preserved privately with its own SHA/size receipt, and the prepared source is independently probed before becoming an editable asset. No silent fallback or overwrite. Supported codec/container/color/rotation restrictions follow the real ingest adapter. Private source/storage budget: 1 GiB original/prepared retained bytes per project, separate bounded preview caches; 256 assets max. Actual disk failure is refused, not hidden.

**Real export:** selected source-frame-aligned cuts, up to 5 minutes (9,000 frames) and 64 clips, 1280×720 30fps Rec.709 H.264/AAC MP4, square-pixel aspect-fit with black padding. Explicit original audio, gain/mute and silence. No arbitrary source track, unselected subtitle, rotation, voiceover or caption sidecar silently included. Source is rehashed and freshly probed before the encode. Independent decoder checks every output frame count and downsampled source-frame fidelity both with/without MP4 edit-list processing, sole video/audio tracks, actual timing, normal/raw audio count and clip-wise selected audio energy/explicit mute. Exact known synthetic slate source counters and alignment pulses receive a stronger fixture-specific check. General lossy fidelity checks are bounded sanity evidence, not pixel/PCM bit identity; actual codec output is not claimed on untested hardware. On cancel or validation failure, no previous valid download is replaced.

## HTTP contract

All ordinary development-editor routes except one-use bootstrap require the session cookie and exact loopback Host. The separate experimental Windows Trim Pilot uses origin-bound header authorization instead; see [its dedicated scope and qualification](WINDOWS-TRIM-PILOT.md). POST requires exact Origin, no CORS, bounded strict semantic input. No raw filepath, URL or shell command HTTP endpoint. Source and export bytes are served only from receipt-backed host-owned paths.

- GET `/api/state`: {snapshot,document,plan,sources,media,projectTitle,capabilities,canUndo,canRedo}. Source row {assetId,title,previewUrl,url,available,prepared}; empty timeline plan null.
- GET `/api/projects`: {projects:[{projectId,title,revisionId}],activeProjectId}.
- POST `/api/new`: {revisionId,title}; create retained project without replacing prior. POST `/api/open`: {revisionId,projectId}; select retained project.
- POST `/api/import`: multipart with exact first part revisionId and one file; optional explicit preparation form order revisionId, conversion=normalize, assumeRec709=true|false, file. Returns updated state after verified receipt and immutable journal commit. File may be up to 256 MiB. A concurrent visible revision change causes 409 with staged bytes discarded, never silently appended behind another edit.
- POST `/api/edit`: {revisionId,action,...fields}; trim {clipId,start,end}, split {clipId,at}, reorder {clipId,index}, audio {clipId,muted,gainMilliDb}, remove {clipId}, insert {assetId,index}, undo/redo no extra fields. Reduced rational time fields; exact source 30fps grid. Returns authoritative new state. Invalid input 400, stale/unavailable undo/redo 409.
- GET/HEAD `/api/document?revisionId=<visible UUID>` and `/api/plan?revisionId=<visible UUID>`: exact captured immutable revision attachments. Exactly one canonical visible revision mandatory. Any malformed/duplicate/extra/escaped query rejected; stale 409 with no attachment, no auto changed-byte retry. Other routes reject queries.
- GET/HEAD `/media/<assetId>`: actual verified browser MP4 Range. Only current project's selected source IDs.
- POST `/api/export`: {revisionId}. Returns {revisionId,downloadUrl,bytes,sha256,frames,samples} after actual complete independent validation; GET/HEAD opaque `/exports/<id>` downloads the current verified bytes. Client request abort cancels local processing. Prior verified download remains available on failure/cancel. One active encode at a time.

Package import/export, audio-only/voiceover, titles/captions, thumbnails/waveform, native hardware/platform qualification and signed installers are separate incremental capabilities. Do not advertise until wired and independently tested.

## Verification

```sh
go test -v ./uihost
go test -race -cover -v ./uihost
go vet ./uihost
sha256sum -c SOURCE-SHA256SUMS.txt
```

Synthetic tests create their own short moving test pattern slates, silence/nonmusical alignment impulses (no external media). See VERIFICATION.md. The actual local development host is distinct from native Windows, Android, macOS or iOS performance/store readiness.
