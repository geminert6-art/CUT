# CUT caption companion

An optional companion handoff for the existing plain CUT caption lane. **It is a separate file, not captions embedded in the present .g6project format.** The current v1 schema does not support a second caption document or additional non-A/V asset. See FORMAT-MIGRATION.md for the deliberate future versioned proposal.

## Ordinary workflow

From this submodule (Go 1.25+; existing CUT and reviewed G6 format source in sibling directories):

    go build -buildvcs=false -o captionbundle ./cmd/captionbundle
    ./captionbundle inspect ../../Geminert6-Suite-Format-Demo/cut-12s.g6project
    ./captionbundle bind ../../Geminert6-Suite-Format-Demo/cut-12s.g6project srt fixtures/lantern.srt ./lantern.g6caption.json
    ./captionbundle inspect ../../Geminert6-Suite-Format-Demo/cut-12s.g6project ./lantern.g6caption.json
    ./captionbundle export ../../Geminert6-Suite-Format-Demo/cut-12s.g6project ./lantern.g6caption.json vtt ./lantern.vtt

Choose both project and caption source explicitly. Bind accepts the existing plain JSON lane, SRT or WebVTT; export accepts the same three format names. Output always uses a new selected path. Do not overwrite an old editable lane. A failed disk write may leave an incomplete newly selected file; it must not be treated as a verified output. Standard project archive is never modified.

The exact verified project/revision/logical and timeline digests bind the companion; original media missing/restore variants of the same logical revision remain compatible. An edited timeline belongs to a different revision, even if its title is unchanged; opening the old companion on that revision must visibly fail. An editor can explicitly BindTrack to the selected edited package after the user reviews timings. Cues outside new duration reject, not silently disappear. Empty, absent or missing are different states.

Host surface: Inspect(ctx,project,selectedCompanion) returns explicit State and an optional matching Track; Bind and BindTrack return an inert Companion, WriteCompanion writes a new chosen file, Export converts a matching chosen lane. No ambient sibling search or project-file insertion. The host controls selected input/output paths. The package's media original integrity is verified through the existing G6 reader; actual render/playback and subtitle mux qualification remain a separate host responsibility.

This is private development source. No native UI/installer/physical-platform claim or public release. Text is original synthetic fixture content. The base package does not contain captions, and old apps can still read it without knowing this separate format.

Reproduce actual synthetic demo evidence:

    python3 tools/demo.py ./captionbundle ../../Geminert6-Suite-Format-Demo/cut-12s.g6project ../../Geminert6-Suite-Format-Demo/cut-12s-missing-c.g6project ./new-evidence
