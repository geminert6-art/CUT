# G6 Project Format Toolkit

Carry an editable project between local tools as one explicitly selected file. This is the **format toolkit**, not a video editor, sync service or completed creative suite. This module is private staging, not a published dependency.

## Try it offline

Go 1.25+; Python 3.9+ only for conformance tests. No third-party runtime dependencies.

```sh
go build -buildvcs=false -o g6project ./cmd/g6project
./g6project verify fixtures/embedded.g6project
./g6project inspect fixtures/missing.g6project
go test ./...
go test -race ./...
go vet ./...
python3 interop/reference.py fixtures/duplicate-media-refs.g6project
```

Verify prints JSON summary (IDs, title, logical SHA-256, document/asset/missing counts). Inspect also returns the normalized manifest after verifying every byte. Neither command extracts or executes anything. Absent but required embedded files are rejected with a nonzero exit.

**Host API:** project.Verify(ctx, seekableReaderAt, n) expects a stable snapshot; it streams media in ≤64 KiB chunks and buffers bounded JSON. project.WriteNew(ctx, newDestination, manifestJSON, source) asks only for selected logical streams, verifies them, then publishes a new file without replacement. A shared media digest is requested once using the smallest referencing ID; missing assets are never requested. A callback must honor cancellation for blocked opens/reads and return the exact declared bytes followed by EOF. Output needs Go 1.25+ directory-root and same-filesystem hard-link support. It creates a fresh private staging directory (0700/0600 on POSIX; Windows depends on the selected parent’s ACLs) and keeps directory/file handles pinned until an independent second verification of the published link finishes. Select a private destination directory, not a location under control of another local writer. Identity changes fail closed; ambiguous substituted entries are deliberately left untouched. Never grant access based on text in the archive.

Read the [normative format](FORMAT.md), [JSON Schema](schema/project-v1.schema.json), [verification record](docs/VERIFICATION.md) and [fixture catalog](fixtures/index.json). The independent Python verifier/writer is for conformance, not an online upload service. [Apache License 2.0](LICENSE).

Use project.Open(ctx, readerAt, size) for an already verified snapshot. Its CopyResource(ctx, selectedUUID, writer) streams one explicitly chosen document or asset, checking integrity again; missing originals produce ErrMissing without touching the output stream. Keep the backing snapshot stable and discard any partial sink unless the method returns success.

## Pack explicitly selected originals

`g6project pack MANIFEST.json NEW.g6project --source DOCUMENT-UUID SELECTED-TIMELINE.json --source ASSET-UUID SELECTED-ORIGINAL.mov`

Supply each document ID and the smallest asset ID for each unique embedded digest once. Missing assets need no selection. The packer does not look for neighboring files, follow manifest-supplied paths, or accept unused IDs, symbolic-link source selections or an existing destination. Hosts can use project.PlanSources to build the explicit picker list. Its declarations are not verified until the byte checks complete.
