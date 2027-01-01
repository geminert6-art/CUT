# Windows protected linked stereo-position candidate

Internal Windows-only fixture wrapper on the independently qualified shared
`PAIRED-STEREO-POSITION.md` path. The ordinary direct / paired / effects /
caption renderers, host APIs, UI, launcher, installer and Android code are
untouched. There is **no new public or installed capability**. This is
horizontal channel-preserving stereo positioning and attenuation, not Dolby
Atmos, measured HRTF, stereo fold-down, true 3D emitter virtualization or
hardware certification.

## Scope, staging and exact receipts

Retain the strict existing neutral linked single immutable H.264 + stereo AAC
1280×720/30 profile, 4 MiB original and at most 120 source frames. The
positioning sidecar is an explicit, distinct position revision with model
and 1–8 ordered sample-clock keys bound by canonical path SHA256. Empty media
caption scope is required. The neutral timeline document is hashed separately;
the independent media snapshot, caption revision/digest, position revision/
digest, asset and original/receipt digests all remain distinct. The canonical
key array is copied into the output receipt (not inferred from a mode name).
An external authenticated caller would have to persist the position-path
revision in its own guarded journal or immutable sidecar and obtain its
fresh current snapshot, not merely echo a client-supplied revision or
remember the render-time scope. No such host or position-edit route exists
in this fixture.

1. Acquire current protected NTFS assets/jobs/exports and explicit single-job
   reservation: two exact 44-byte-header stereo PCM16 WAV sizes, bounded
   4 MiB MP4 output and metadata allowance, checked against free capacity.
   All cooperative render I/O and child processes use the earlier of the
   caller deadline and the private 3-minute elapsed cap.
2. Capture the manifest once before reservation callbacks and hold the same
   exact original plus receipt lease for all external read-only
   decoding, verification and commit. Verify the independent original bytes
   and AAC presentation sample clock, then select and seal the dry WAV into
   its own protected stage. Verify its full header-inclusive byte digest
   through the read handle.
3. Apply the separately pinned deterministic position path; retain both
   channels and exact sample count. Seal the positioned WAV in a different
   generated protected stage. Validate its complete file digest and the
   independently proven PCM-only SHA; conservatively refuse insufficient
   pre-AAC peak headroom. No mutable encoder output path or late implicit
   stereo processing.
4. Bound the encoder output through the existing protected forward-only
   writer, seal and reopen by proof handle. Independently replay the dry
   and positioned PCM, re-decode both source and output, verify original and
   output SHA, selected pixel/sample boundaries, raw/presented output RGB,
   AAC edit-list/packet/sample evidence and actual decoded stereo headroom.
   Exact DSP and raw/presented comparisons are distinct from lossy AAC
   comparison tolerances. Both protected WAV file digests are reverified;
   close probes and discard only unfinished private dry/wet stages.
5. Keep the sealed export and original lease until commit or abort. The
   commit re-admits the supplied current document and exact canonical path,
   verifies current position/media/caption scope and original/receipt, and
   uses the existing protected no-replace export publication and post-move
   evidence. Stale scope, invalid path, changed original/receipt or canceled
   work cannot silently publish. Prior valid output/original never replaced;
   cleanup uncertainty is an error, not successful handoff. Receipt includes
   distinct dry/positioned WAV and PCM evidence, exact path, source/output
   identity and decoded color/audio evidence.

## Verification boundary

The mandatory Windows NTFS test is
`TestWindowsNativeProtectedPairedStereoPosition720p30`. Use Go 1.27.5 and the
absolute qualified FFmpeg and FFprobe executables:

    go test -short=false -count=1 -race -timeout 8m -run '^TestWindowsNativeProtectedPairedStereoPosition720p30$' ./streammedia

It uses an ordinary generated marker/two-chirp fixture, imports through the
protected asset transaction and qualifies the actual 40-frame / 64,000 pair
positioned output, 1024 AAC priming, 512 padding. It independently computes a
reference from the separately decoded source, checks stereo/picture order,
raw/presented media, canonical persisted position keys, exact byte identities,
locked source/output, stale position/media/caption revision, changed path and
receipt (including caller-slice mutation during reservation), the bounded
render context and expired caller, cancellation with both stages sealed,
reservation cleanup, duplicate publication, a distinct second qualified
render followed by exact no-replacement refusal, and prior output/original
preservation.

The already verified shared Linux test and Windows architecture cross-builds
are not actual native NTFS execution. A separately authorized actual Windows
qualification and independently verified host journal/route, UI and installed
gates are still required. Do not expose the private wrapper by adding a
launcher shortcut, default route, or a claim of native spatial/hardware
support. No long duration or UHD work is introduced.
