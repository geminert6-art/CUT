# Caption handoff and a future package schema

## Why G6 v1 remains unchanged

The released working envelope schema permits only a document with kind cut.timeline and document schemaMajor 1; requiredFeatures must be empty; extensions can be booleans only. CUT's bundle adapter additionally requires one timeline document and a one-to-one correspondence between its selected A/V sources and manifest assets. The plain caption lane uses a separate version-1 JSON track. A caption document, new asset disguised as an original, or JSON stored in an extension would violate one or more supported-reader contracts. An older reader could otherwise omit editable subtitles.

For this milestone a portable editable project still carries its existing verified .g6project unchanged. The user pairs it with a separate .g6caption.json companion. The two may be explicitly shared together, or the user can export standalone SRT/VTT, without any change to the original project archive. A host must not promise that captions are inside the v1 package, nor infer an empty track when the companion is not selected or unavailable.

## Companion profile 1 (separate file, not a G6 package extension)

An exported companion is a standalone bounded UTF-8 JSON object produced by the reference companion writer. It contains format "g6.cut.caption-companion", major 1, project identity, source receipt, trackSha256, and the existing captions.Track schema (version 1, sorted non-overlapping integer-millisecond cues). The exact project association includes:
- Project UUID and portable revision UUID.
- Verified logical project SHA-256 (including the original document/asset identities).
- The chosen CUT timeline document UUID and its exact stored-byte SHA-256.
- Duration in milliseconds: floor of the validated planned output frame count divided by frame rate, multiplied by 1000.

The source receipt includes json/srt/vtt, supplied source byte length and SHA-256. It is provenance metadata about an explicitly selected source at binding time, not evidence of permissions or authorship and not a locator. The canonical track SHA-256 is over Track.Encode(duration), including exact cue text, timing and ordering. JSON/SRT/VTT export uses the existing plain-lane encoder and may normalize presentation whitespace, numbering and escaping, but must preserve every supported cue's exact text and milliseconds. Source file byte-for-byte fidelity is not promised. No styling or automatic retiming.

Companion records remain outside the v1 logical project SHA; associating or editing captions does not silently manufacture a new v1 package revision. The companion itself changes digest if track/source changes. An exact project revision match is required for reopening. Rebinding a lane to an edited project requires an explicit human timing review and BindTrack against the newly selected package; out-of-duration cues reject instead of disappearing. An unchanged logical revision whose original media is restored/missing has the same caption binding. Caption file absence is not a known empty lane. An explicitly exported empty track has cue count 0.

## Proposed next, not implemented

A future approved, separately tested envelope profile could register an additive minor version (for example 1.2) with required feature cut.caption-lane.v1, updating the envelope and document schemas together. The existing cut.timeline document remains unchanged. A second cut.captions schemaMajor 1 document would carry the canonical caption Track bytes (even an intentionally empty lane), with its own persistent UUID, declared size and SHA-256. The required feature is mandatory whenever the caption document exists; old readers must decline the package rather than open-and-save one without captions. New readers continue to open ordinary v1 packages without captions. This is a proposal, not a supported current version.

A new logical manifest hashes the caption document as a document, not a media original; adding/editing/removing captions therefore requires a new portable revision. Preserve project ID, all original IDs/digests, exact timeline document bytes and the explicitly chosen parent revision. Migration takes the explicitly selected v1 package and matching companion, verifies both, writes a new versioned file without overwriting either input, and validates it with the updated reader. A missing or inconsistent required caption document in that new profile is an incomplete/invalid package, not a blank lane. Old-version export can only be deliberate (explicitly separate companion and warning), never a transparent downgrade. NEXUS and hosts must display unsupported feature status without invoking a lossy open/save.

Before accepting that profile, independent writers/readers and hosts must demonstrate old-reader decline, new-reader v1 interoperability, unchanged A/V timeline bytes, exact cue roundtrip, logical revision changes for caption edits, correct provenance/parent IDs, no silent downgrade or missing cue, and actual desktop/mobile editor import/export behavior. No core schema, frozen package implementation, existing bundle, or UI source was changed for the current standalone companion.
