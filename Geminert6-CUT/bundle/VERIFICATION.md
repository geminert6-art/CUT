# Restored CUT handoff verification

Observed on the Linux amd64 cloud host using Go 1.27.5, standard libraries and the exact previously saved CUT/format source. Unit/CLI tests, race tests and vet passed. Statement coverage 62.9% adapter, 67.3% CLI. Windows amd64 and both macOS architecture CLI cross-links passed; Android arm64 and iOS arm64 library cross-builds passed. These are build checks, not native application or physical hardware tests.

## Ordinary product checks

- Full and declared-missing generated 12-second project: verified selected import, exact unchanged output, one real trim, new portable revision with actual parent, independently verified edited archive, second receiver's working document and availability state.
- Existing local journal can create a portable package through PackNew. Asset receipt IDs, expected digests, bytes and missing declarations preserved; the missing receipt callback is not called.
- Existing workspace/output preserved; canceled import/pack before operation creates no destination. Normal differing selected source bytes fail verified publication. Unsupported envelope-only document cannot become a CUT working timeline.
- Later edit and undo preserve new immutable local/portable ancestry; missing-used original blocks output admission while decoder qualification itself remains separate.
- Import/packing do not scan unrelated folders. A partially completed private import is not registered; this stage deliberately leaves incomplete folders for explicit review instead of automatically deleting filesystem trees.

## Actual edited project receipts

- **cut-12s**: 2,936,124 bytes, portable revision 7fb02118-50a1-44e4-9775-c09401037aad with parent c57a0a72-8a2f-4725-9552-88985b221bb9; package SHA-256 e3c7677c09119f9d30e034e5f989abfea1d6a93f38733ab287f00d549c704b3b; independently verified logical SHA-256 0f6f58e30b96945559ee9223931d055d8f85f8b948696072f3dcbba79e6e4303; receiver blocked by missing used original=false.
- **cut-12s-missing-c**: 1,763,308 bytes, portable revision faad0df5-1eb7-4ee5-b2c7-91c6aad70636 with parent c57a0a72-8a2f-4725-9552-88985b221bb9; package SHA-256 20830be5447ecf376096b9e47c148182a6b840e7bf2f39c7a9310f9217abe778; independently verified logical SHA-256 a2b63fccc84c0c43ad7c315052f522f466e13887db6c593aef054c7eb1e7de98; receiver blocked by missing used original=true.

The associated evidence archive contains these two actual portable edited projects and RECEIPT.json (normalized manifests and public metadata). The source archive contains source and tests, not embedded media or working caches. No remote publication.
