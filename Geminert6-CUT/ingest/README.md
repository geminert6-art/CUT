# Explicit media preparation (development adapter)

CUT's direct-import baseline accepts exact 30 fps Rec.709 H.264 with 48 kHz mono/stereo audio. This opt-in adapter prepares a **new editing copy** of a local selected video; it never modifies the original. Conversion is not a silent fallback, and a new project asset must be admitted through the host's normal actual decoder/receipt workflow.

- Supported container families: MP4/MOV, Matroska/WebM, AVI (decoder support depends on separately installed FFmpeg).
- Chosen output: 720p/1080p, fit/letterbox to 16:9, 30 fps progressive H.264 SDR Rec.709, square pixels, optional stereo 48 kHz PCM. Fit can add black margins; frame rate conversion repeats/drops source presentation frames. No generative interpolation.
- Explicitly tagged other color spaces (including HDR), interlaced or anamorphic footage, multiple ordinary video/audio tracks, >2 channel audio and nonzero A/V origins are not supported. Unspecified color tags require explicit user confirmation that Rec.709 SDR is intended. Do not promise color-managed fidelity for untagged media. Original bytes and file remain separate.
- No network media source. No overwrite. Copies are staged, independently decoded and verified, and published only when the original digest remains unchanged and the output is qualified. On cancellation/error no successful output is returned.
- External FFmpeg/ffprobe are configured absolute executable paths, not bundled. No paid API, no copyrighted source or third-party assets. The H.264/PCM development pipeline is not native Apple or Android codec certification.

## API

`Normalize(ctx, Tools{FFmpeg:absolute, FFprobe:absolute}, sourceAbsolute, newMovAbsolute, Options{Width:1280, Height:720, AssumeUnspecifiedRec709:false}) (Report,error)`

The report contains original and normalized SHA-256, output dimensions, verified decoded frame and audio sample counts and whether unspecified-color consent was used. The host must show preparation as an explicit operation, preserve the selected original, assign its own staged destination, only add a successful verified copy to the editor and keep honest limits in the UI.

## Actual verification, 2026-12-31

Go 1.27.5; independently installed Debian FFmpeg/ffprobe 7.1.6. Five test cases passed under `go test -race -cover -v ./ingest` (78.1% statement coverage), and `go vet ./ingest` passed. Generated original nonmusical test pattern and one short timing pulse only.

- 24fps 44.1 kHz mono PCM -> 36 exact 30fps video frames, 57,600 stereo PCM samples, alignment pulse at expected sample 19,200. Original and output digests checked, repeat to existing destination rejected.
- 60fps silent undefined color -> explicit confirmation required, afterward 36 frames and no audio.
- Variable-frame-rate VP9 WebM -> 36 decoded exact 30fps frames, no audio, confirmed unspecified color.
- Explicit non-Rec.709 rejected; pre-cancel, wrong resolution and wrong output extension rejected.
- Every output video frame decoded and checked against 1/30000 timestamp grid; exact audio sample count checked by independent decoder. No physical hardware validation or UI integration claims yet.

## Optional voiceover/audio asset preparation

`NormalizeAudio(ctx, tools, selectedAudioAbsolute, newWavAbsolute)` prepares a new lossless 48 kHz mono/stereo PCM WAV; it rejects ordinary video, ambiguous multi-track/surround and invalid or oversized-duration sources rather than silently extracting or downmixing. Original file and hash unchanged. Supported common local audio containers include WAV, FLAC, MP3, Ogg, AAC, AIFF and supported multimedia containers with audio only. Explicitly user-selected media only; no music is generated, fetched, or reconstructed. It verifies decoded output sample count and publishes only a new copy. Host integration, audio track mixing and real project export remain separate.

Additional seven total ingest test cases passed under race/coverage (77.3% combined) and vet. Real generated 44.1 kHz mono FLAC timing pulse converted to 57,600 samples 48 kHz PCM, exact first pulse sample 19,200; independent raw PCM decoding, source/output digests, no overwrite, video rejection and cancellation passed. Source audio only; no music.

### Explicit host conversion resource limits

`NormalizeBounded(ctx,tools,input,newMOV,options,maxSeconds,maxOutputBytes)` and `NormalizeAudioBounded(ctx,tools,input,newWAV,maxSeconds,maxOutputBytes)` provide the host a deliberate resource profile (CUT host uses 600 seconds and 256 MiB per prepared asset). Reject declared durations outside limit, projected PCM larger than budget; the actual encoder gets an output file-size guard, and near-cap output is rejected rather than publishing a potentially truncated copy. Every prepared video stage is size-bounded, decoded frame count is bounded and compared to selected source declared duration within 1.5 frames (unknown video duration with audio is rejected), remux must preserve exact count; audio decodes all samples, caps duration and checks source duration within 0.1s compressed-delay tolerance. Default convenience wrappers use 7200 seconds/2 GiB. Original is retained unchanged. Nine actual test groups pass race/vet (77.3%); new duration and disk policy rejects oversized video/audio, real allowed copies preserve exact 36 frames/57,600 sample counts. Host integration/physical QA separate.

The final development adapter restricts FFprobe and FFmpeg input demuxers to the ordinary supported video/audio container families before media inspection/decoding. MOV external data references are explicitly disabled on the selected MOV path; non-MOV FFmpeg decoding uses only applicable options. No network input. Ten real ingest test groups passed race/vet (78.3% statement coverage), all prior supported actual conversions still pass, unsupported selected plain-text file is rejected with no output. This is a narrow local media input policy, not a universal codec safety guarantee.
