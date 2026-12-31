# High-profile styled captions (local development host)

This optional local editor has one independently revisioned styled track per high-profile project. It is not the R0 plain caption track, and no R0 file is migrated. On first open, the host initializes the typed companion inside the private project. Reopening verifies the retained records and refuses missing or corrupt history; it does not overwrite it with an empty track. Keep the entire app-private project directory in backups.

## Scope and persistence

The local host authenticates the request and compares **workspaceId**, the current timeline **revisionId**, and a separate **captionRevisionId** on every caption POST. Upon a 409, reload and review the saved state, not a blind retry. Each accepted change, undo or redo yields a new caption revision independent of the content digest. No-op edits keep the existing revision. A cue ID remains stable on text, timing and style edits. An explicitly confirmed plain import creates new cue IDs; the previous track is in history. Undo followed by a new edit clears redo. Timeline changes or history steps that would shorten past a cue are rejected before publication.

The saved track uses reduced rational seconds and explicit half-open intervals, exact style fields and keyframe offsets. Native storage writes bounded immutable, linked records using the existing private-directory adapter. History is limited to 512 accepted records (including the initial empty record) and 128 MiB across all records; it refuses further changes rather than silently discarding older history. The full stylev2 document is independently bounded at 8 MiB and 8,000 cues.

## JSON routes

All paths below start with `/api/high/`. The application does not accept filesystem paths in caption commands.

- GET `captions`: returns workspace/timeline/caption revisions, exact duration, track SHA-256, sequence, cue count, undo/redo flags and the full `track`.
- POST `captions/edit`: three pins plus `op`, `cueId`, and (except for delete) `value`. Add uses a complete cue. Change accepts only text, start, end, and/or a complete style; omitted cue fields retain their exact previous values. Delete takes no value.
- POST `captions/undo`, `captions/redo`: the three pins only.
- POST `captions/import`: the three pins, `replaceAll:true` and either `format:"stylev2",track` or `format:"srt"|"vtt",text,style` (an explicit full base style). Nonportable annotations, UI markup, regions and unsupported cue settings are refused; styled JSON is lossless.
- POST `captions/export`: the three pins and `format:"stylev2"` return a snapshot; save the nested track as JSON. Plain SRT/VTT export requires `allowPlain:true` (drops visual style, animation and IDs) and `timing:"exact"|"nearest-ms"`. The response reports how many boundaries were rounded. Rounding that would erase a cue is refused. Basic sidecars allow four hours of timestamp range, 4,000 cues and up to 1 MiB and retain the existing plain text restrictions.

## Verified movie output

New clients send the exact `captionRevisionId` as well as the normal timeline scope on render/start; old clients can only render projects whose caption history has never changed. Nonempty tracks use the bundled, licensed, exact DejaVu Sans file. The exporter is local; it does not consult system fallback fonts. The host refuses unsupported text profiles, missing faces, zero-frame cues and oversized workloads; final line layout and output fidelity are checked with the actual renderer. An ineligible track remains editable and available as lossless JSON. It is never silently dropped from a movie.

Each delivered movie reports the bound caption revision and track hash. A successful burn-in additionally exposes `styled` evidence: verified track and font hashes, total and active frames, visible frames, strongly changed pixels, and reference/decoded RGBA digests. Empty caption lanes have no styled proof. The current styled path is bounded to 1,024 cues and 30 billion pixel-work units across the independent encode/verification passes, in addition to existing source, renderer, duration, memory and disk bounds. These are limits, not a promise that every machine or 4K/240 combination will complete. This is not Windows or Android device certification.
