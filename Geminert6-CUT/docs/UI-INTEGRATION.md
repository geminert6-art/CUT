# UI integration handoff (frozen portable core)

Import `github.com/geminert6-art/cut/timeline` from the local checkout (Go 1.23+). Use the shared core directly in a host process if possible; alternatively execute the bundled-in-development CLI with fixed argument arrays and a known binary. Never build shell strings from the document or web/UI messages. No HTTP service, remote calls, permission requests or asynchronous arbitrary native paths exist in the core.

| Operation | Go API | CLI |
|---|---|---|
| Open document | `timeline.Parse(boundedBytes)` | `cutctl validate DOCUMENT` |
| New working copy | `timeline.Init(newPrivateDir, "", doc)` | `cutctl init NEW_JOURNAL DOCUMENT` |
| Reopen saved work | `timeline.Open(privateDir)` | `cutctl head JOURNAL` |
| Current editable document | `j.Document()` | `cutctl document JOURNAL` |
| Current capture IDs/parents | `j.Head()` (copy) | `cutctl head JOURNAL` |
| Trim | `j.Apply(func(d *Document) error {return d.Trim(id,start,end)})` | `cutctl trim JOURNAL CLIP START END` |
| Split | `newID,err := timeline.NewID()`, then inside Apply `d.Split(id,at,newID)` | `cutctl split JOURNAL CLIP AT NEW_CLIP_ID` |
| Reorder | inside Apply `d.Reorder(id,index)` | `cutctl reorder JOURNAL CLIP ZERO_BASED_INDEX` |
| Original audio | inside Apply `d.Audio(id,muted,gainMilliDb)` | `cutctl audio JOURNAL CLIP true/false GAIN_MILLI_DB` |
| Voiceover | inside Apply `d.SetVoiceover(v)` or nil | `cutctl voiceover JOURNAL ASSET START END AT true/false GAIN_MILLI_DB` or `cutctl clear-voiceover JOURNAL` |
| Undo/redo | `j.Undo()` / `j.Redo()` | corresponding command |
| Save | each successful Apply/Undo/Redo is one completed autosave; no mutable head or separate Save call | successful edit emits complete snapshot |
| Export *plan* | `d.Plan()` | `cutctl plan DOCUMENT` |
| Export admission | `d.RequireExport(expectedDigests, probes, hostProfile)` | Go only; requires adapter to attest actual source and encoder probes |
| Render | **not provided for general user media.** Native host requires decoder/encoder build and tests. | `tools/render_fixture.py` supports only its own generated original test sources and two local engineering edits. |
| Render validation | after real decode, `plan.CheckOutput(outputEvidence)` | fixture script performs independent Linux tests; not a user-media export command |

Time values use exact reduced seconds; CLI strings `NUM/DEN`. A timeline cursor at output frame n denotes rational `n * outputRate.den/outputRate.num`. Trim/split use source-relative timestamps from the segment; use selected source PTS/tick grid, not rounded milliseconds from JS. The schema+parser rejects bounds and unknown metadata. UI should show actual validation errors and leave old visible state untouched on failure. Gain slider value milli-decibels, mute explicit, no exposure of extra tracks. Only re-render from stored revision/plan when success; disabled or unimplemented behavior must be labeled, never simulated as actual.

File safety: select input bytes through explicit OS/user grant and bound document to 8 MiB. Never derive journal path from untrusted document fields, shared links, titles or asset UUIDs. Journal must be new/owned private local directory with hard links and synchronous directory metadata support on qualified filesystems; stale concurrent commit returns failure. The document contains only asset IDs, exact metadata and edits. Resolve a selected asset only from an explicit private verified receipt/store, SHA-256 match, then actual host decoder probe. For transferred .g6project, use suite-format's nonextracting resource reader first and explicit copying into new private files; do not mount or automatically access original paths. Keep private local journal/undo history and paths outside portable documents. Publish a generated video only after independent decode and verified new temporary file; never overwrite the user's previous export on failure/cancel. UI preview from synthetic fixture files may be real HTML/native video playback; any untested generic source seek, renderer, import or codec ability remains unqualified. A local web UI should use a fixed authenticated loopback endpoint with no remote access and fixed semantic operations only, not a raw filepath/command bridge.
