# Development verification

Linux amd64, Go 1.27.5. Standard-library Go tests/CLI, race tests and vet passed. Coverage 74.1% companion / 55.9% CLI. Windows amd64 and both macOS CLI architecture links passed. Android arm64 and iOS arm64 library compiles passed. These are compile checks, not physical device or native app execution.

Observed ordinary product tests:
- Real verified 12-second CUT project with original generated SRT/VTT cues; equal canonical cue SHA across formats. Companion reopened as exact matching lane; JSON, SRT, VTT re-exported and re-parsed to identical cue times and text.
- The companion also opens against the real missing-C variant of the same logical revision, while original-media missing count remains 1. Original .g6project bytes unchanged.
- No selected companion or missing selected file produces unknown/unavailable, with cueCount omitted. An explicitly bound empty lane reports cueCount=0.
- Real CUT trim creates a new portable project revision: old companion declines; explicit reviewed BindTrack creates new matching companion; a cue exceeding newly edited duration is rejected instead of clipped.
- Existing companion/export files survive no-clobber; canceled pre-write operation creates no destination.
- Exact fractional frame duration floor; dense lane of all 4,000 allowed cues round-trips.
- Independent Python evidence interpreter compared the three synthetic cue texts, timings, JSON, SRT, VTT, exact lane/companion hashes and metadata receipts.

Actual demo receipt: verified project logical SHA ca37e140c5b96cb4d038be78cf4133f405a66e4644665f2b7c2cc4fe3c850fe7; lane SHA 4a470c1f554e65234220da409281d7dadd1824b9f913e0aa31c227460c73828c; companion SHA c759ea160b08590e70bb368d6eddf1a61b6c308d9ec42e0598af4690e5fe793b. See the separate evidence archive for the actual companion, standalone exports and receipts. Reproduce with tools/demo.py then tools/verify_evidence.py.

Important limit: the current .g6project schema and existing CUT bundle have not been changed. This is a separate companion, not embedded caption storage in the package. The future versioned migration is documented but not implemented. Native UI, player integration and physical rendering remain separate; no remote publication.
