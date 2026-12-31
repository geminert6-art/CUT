# CUT — your first film

**Import. Arrange. Refine. Deliver.** CUT is the video workspace in the Geminert6 creative suite. NEXUS is the project library; CUT changes the edit; OfflineBridge carries a selected copy between devices. Keep the three jobs separate, with the footage and creative decisions always under your control.

> **Engineering preview.** The local browser workspace and host are being integrated. This is not a production-certified video editor or a finished Windows, Android, macOS or iOS app. An implemented component is not necessarily an available button. The editor's capability and availability indicators, plus the release verification record, determine what you can use in the build you have.

## Make a short cut

The most useful first project is a 20–60 second scene: three or four original clips you own, with dialogue or ambient audio that you have permission to use. Use the editing-copy path only where needed.

1. **Start a project.** Open CUT's local launcher. Choose a new project or open an existing local project. Name your scene. The file bin contains source media, not copies of your cuts.
2. **Import media.** Choose one local file at a time. Start with direct import if its profile matches the supported one below. For another eligible format, choose **Prepare editing copy** when offered. This makes a separate copy, leaving the input unchanged. It may resize, letterbox and change frame timing. Confirm the Rec.709 assumption only if you know unspecified-color footage is SDR Rec.709. Unsupported sources are refused; no hidden conversion.
3. **Choose the good parts.** Preview a source from the bin. Select **Add selected source to timeline** (if import already adds a clip, select that clip). Select the clip, then set its source In and Out in the inspector, and apply the trim. Use the playhead and Split to remove a false start or choose a better ending. Remove unwanted clips, then reorder to improve the story. The primary sequence ripples to close gaps.
4. **Polish the pacing.** Play through each edit. Step a frame at a time around cuts. Avoid cutting off meaningful sounds or dialogue. Use Undo and Redo to compare choices. Each accepted edit is saved; a failed edit should leave the previous edit intact.
5. **Listen.** Select a clip and adjust its original-audio gain or mute in the inspector. Play over the cut before delivering. Do not confuse mute with deleting the original source. Use modest levels and listen for clipping. Separate voiceover and captions are not universal editor capabilities yet; see status below.
6. **Review and export.** For an eligible sequence select **Export revision → Export MP4**. Wait for the local renderer and its verification; choose the downloaded file's destination and play it from beginning to end. Review text, pacing, sound and final duration. Never mistake a decision plan or a timeline JSON download for a playable movie.
7. **Keep the work.** Reopen the saved project to continue editing. Keep the portable project package and source assets, not just an MP4, if you intend to hand the edit to another device. Use the handoff procedure below.

### Try the development launcher

For developers reviewing this source: keep the CUT, bundle and companion suite-format source folders in their documented layout. With Go 1.25+ (the combined workspace) and separately installed local FFmpeg/ffprobe available, from the CUT root:

```sh
go run ./uihost --workspace ./my-private-cut-workspace --ui-dir ./ui
```

Open the launch URL printed in that terminal **on the same computer**. Keep the terminal running; stop it normally when finished. Reuse the same workspace to reopen retained work. If the program cannot start or the media adapter is unavailable, consult the development verification and build instructions instead of guessing install commands. The browser launcher is a development surface, not a mobile installer or remotely hosted editing service.

### Supported development media envelope

The current desktop development host is deliberately narrower than the reference timeline algebra. Direct import: MP4/MOV containing one 8-bit progressive, square-pixel H.264 video stream with a zero-origin, exact 30 fps clock, Rec.709 SDR, no rotation; optional selected 48 kHz mono/stereo PCM or AAC audio. Output: **1280 × 720, 30 fps, H.264/AAC MP4**. Current host caps: 256 MiB each selected input, 10 minutes/18,000 frames per direct source, 1 GiB per project, and 5 minutes/9,000 frames or 64 clips per rendered sequence. Normalized copies consume additional space and have their own admission checks. These are development guardrails, not the intended final editor limits.

Do not market reference-model support for 1080p, 29.97 fps, explicit variable-frame timestamps or voiceover as proof of a corresponding working renderer. No guaranteed 4K, HDR, vertical exports, transitions, effects, recording, color grading or arbitrary camera codecs yet.

## One workspace, two input modes

Use the same editorial behavior on every device, rather than shrinking every desktop panel onto a phone. On a desktop: sources at left, viewer above the sequence, a focused inspector beside it, timeline across the bottom. On a small touchscreen: prioritize viewer + timeline, open source and inspector panels only when needed, use large trim/nudge controls and hide optional detail. Do not rely on hover, color alone or dragging as the only path.

| Task | Reconstructed desktop controls | Touch equivalent / design expectation |
|---|---|---|
| Find an action | Ctrl/⌘+K command deck; search labels and shortcuts | Open Commands, tap Search and the action |
| Play / pause | Space outside editable inputs | Large viewer Play/Pause |
| Precision seek | ← / → one output frame; Shift for ~one second | Back/forward buttons and timeline scrub |
| Split | S for selected eligible clip at playhead | Select clip → Split |
| Trim | Source In/Out inspector and Apply | Select clip → inspector; explicit values and Apply |
| Order | Timeline movement controls or desktop drag where available | Accessible previous/next-position controls; no mandatory drag |
| Undo / redo | Ctrl/⌘+Z; Ctrl/⌘+Shift+Z | Toolbar Undo/Redo |
| Copy the edit document | Ctrl/⌘+S; Save timeline JSON | Save from project menu |
| Render | Export revision | Export button, clear progress/cancel and result |

The command deck has independently tested search and focus behavior; verify these mappings against the actual editor release. Shortcuts must not fire during text input, composition, another modal, or a pending edit. Do not add untested gestures to the help screen. If a tool is unavailable, keep its explanation visible instead of presenting a control that pretends to work.

## Add captions after the picture edit is locked

The separate caption component can read/write one ordered, plain-text cue lane and SRT/WebVTT. Edit each cue's text and half-open timing against the finished selection; leave space for reading, use explicit language and check sentence breaks. Recheck timing after every picture edit. Host-persisted caption revisions, preview, undo/redo and an available subtitle output must be verified before this becomes a live menu instruction. Automated transcription, styled text and burned-in captions are not promised. In the meantime use a capable local caption editor if captions are required and deliver the appropriate separate sidecar.

## How the suite fits together

The planned handoff is deliberately format-based, not tied to an account or a shared storage path.

| File | What it contains | When to use it |
|---|---|---|
| `.cut.json` / timeline JSON | Edit structure, timings and source IDs; no media | Inspect or preserve the decision document; not independently playable |
| Decision plan JSON | Exact output frame/sample mapping | Engineering verification and reproducibility |
| `.g6project` | Versioned editable project manifest, timeline document and selected embedded originals or explicit missing-asset records | Move an editable project between compatible tools; inspect the included media before sharing |
| MP4 | Rendered video/audio, no edit history | Watch or share the finished film |
| SRT or VTT | Caption timing and plain text | Separate subtitles, when the qualified caption workflow supports them |

The portable format and CUT bundle's CLI/import/pack component have independent tests. Whether the editor can directly open and repack these packages depends on its integrated implementation. To move a project using qualified components:

1. In CUT, create a project package at the intended saved revision and confirm which source assets are embedded. Use the documented bundle command if the editor package control is unavailable. A missing-source package is a valid editing checkpoint but cannot render a used missing asset. Retain originals.
2. In NEXUS, add the resulting project/file as an explicit local reference, along with notes and intended deliverables. Automatic manifest indexing, "Open in CUT" and shared suite search are planned until their NEXUS integration is implemented and tested. Do not assume a catalog entry also copies media.
3. In OfflineBridge, manually select the saved package or completed MP4 and send it to a paired device. Review and approve receipt on that device. Open the received file explicitly using the receiving application's own importer. No automatic launch, background sharing, cloud login or simultaneous project editing is implied.
4. On the receiving editor, open a new editable copy of the project, check available originals and revision, then continue. Preserve divergent copies for explicit review; there is no automatic multi-device merge. A revision is a creative checkpoint, not permission to replace another editor's work.

## Feature acceptance and honest release labels

**Component verified** means evidence exists for the isolated component under the stated environment and limits. **Integration in development** means some application code exists but the full workflow needs a passing integrated test on the exact release build. **Pending** means do not present it as an available feature. Only issue “available” where the current release actually passes its gate.

| Tier | Scope and present status | Gate before promotion |
|---|---|---|
| A — a dependable edit | Exact timeline algebra, deterministic frame/sample decisions, journal, trim/split/reorder/add/remove and original-audio gain/mute: component verified. Browser workspace, real media preparation and full host integration: integration in development. Synthetic 12-second media and edited MP4 were decoded independently. | Import three new disposable clips through the visible picker; assemble, preview, trim, split, reorder/remove, mute/gain, undo/redo and restart. Reopen the exact head. Render a clear 720p30 clip and independently compare order, boundaries, frame count, audio timing and original file bytes. Cancellation/refusal must not claim success. |
| B — comfortable creative work | Optional exact PCM voiceover model, portable subtitle component, explicit media preparation, waveform/thumbnail component and command deck exist. A full live caption/voiceover/visuals workflow must be separately qualified. | UI must provide genuine source-backed visuals, quick frame scrubbing, non-drag alternatives, stable focus and actual save feedback. Caption creation/import/edit/preview/export and a timeline edit affecting caption duration must either preserve intent or explicitly ask for repair; verify final cue intervals. Voiceover must retain placement after edit and match rendered mix. |
| C — a seamless suite | G6 bundle component verified separately; cross-app workflow, direct package controls and native desktop/mobile integrations remain pending until tested end-to-end. | Open a complete portable project, edit and repack, transfer via OfflineBridge to another device, reopen and edit with assets and revision preserved. Missing used original blocks render. NEXUS references the correct project/revision without granting implicit access. Test on real Windows, Android, macOS and iOS separately before claiming those platforms. |
| D — professional expansion | Multitrack overlays/transitions, keyframes, titles and color tools, vertical/4K/HDR, broad audio support and proxies are future features, not marketing claims. | Add one coherent vertical slice at a time: import → edit → preview → save/reopen → independent export. Test on Intel integrated graphics and ordinary phone hardware. Budget decoding and memory, avoid audio underruns, keep the editing surface responsive. Publish actual measurements and supported profiles. |

A team should qualify A through C before adding flashy advanced visual tools. A beautiful timeline that loses edits, cuts the wrong frames or cannot hand the project back is not a successful editor.

## Design references and what CUT takes from them

These are workflow studies, not a copied interface, feature parity claim or code/asset source.

- [Adobe Premiere — editing video](https://helpx.adobe.com/premiere/desktop/edit-projects/intro-to-editing/edit-video-in-premiere.html): clear source-to-sequence operations and reversible ripple editing. CUT should make the changed range and resulting sequence duration obvious after each operation.
- [DaVinci Resolve — Cut page](https://www.blackmagicdesign.com/products/davinciresolve/cut/): a fast review-to-assembly surface with precise trimming. CUT should let one short film go from media selection to verified delivery without chasing separate workspaces.
- [Final Cut Pro — media roles](https://support.apple.com/guide/final-cut-pro/intro-to-roles-verb71cbcbe/12.4/mac/26.6) and [captions](https://support.apple.com/en-gb/guide/final-cut-pro/vere399dab5e/mac): organize by creative purpose; finish dialogue edits before final subtitle timing. CUT should keep original clip sound, narration and cues conceptually separate even while its baseline remains one primary sequence.
- [Kdenlive — editing](https://docs.kdenlive.org/en/cutting_and_assembling/editing.html): responsive preview media and exact original-aware rendering are distinct. CUT should always identify an editing copy or proxy and verify the actual rendered revision rather than equating preview success with export success.
- [Final Cut Pro for iPad — keyboard shortcuts](https://support.apple.com/en-sa/guide/final-cut-pro-ipad/dev2fb3e1503/3.4/ipados/26.6): consistent command vocabulary across touch and optional keyboard. CUT should maintain one command catalogue and expose equivalent touch alternatives, rather than creating divergent workflows.

For reproducible evidence and the current build's factual limits see [timeline contract](TIMELINE.md), [reference verification](VERIFICATION.md), [UI integration contract](UI-INTEGRATION.md), [media preparation](../ingest/README.md), [captions](../captions/README.md), and [project handoff](../bundle/README.md). The release's subsequently verified integration record supersedes development-status placeholders here; repeat the affected acceptance gate whenever its build changes.
