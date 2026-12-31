package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"

	"github.com/geminert6-art/cut/captions"
)

type packetDigest struct {
	PTS      string `json:"pts_time"`
	DTS      string `json:"dts_time"`
	Duration string `json:"duration_time"`
	Hash     string `json:"data_hash"`
}

func (t mediaTools) packetDigests(ctx context.Context, path, stream string) ([]packetDigest, error) {
	b, e := output(ctx, t.FFprobe, 16<<20, "-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-select_streams", stream, "-show_packets", "-show_entries", "packet=pts_time,dts_time,duration_time,data_hash", "-show_data_hash", "sha256", "-of", "json", path)
	if e != nil {
		return nil, e
	}
	var p struct {
		Packets []packetDigest `json:"packets"`
	}
	if e = json.Unmarshal(b, &p); e != nil || len(p.Packets) == 0 || len(p.Packets) > maxExportFrames*4 {
		return nil, mediaError("caption mux packet verification bound")
	}
	for _, v := range p.Packets {
		if len(v.Hash) != 71 || v.PTS == "" || v.DTS == "" || v.Duration == "" {
			return nil, mediaError("caption mux packet evidence missing")
		}
	}
	return p.Packets, nil
}
func (t mediaTools) muxCaptions(ctx context.Context, out *verifiedOutput, track captions.Track, duration int64) error {
	if !t.MovText || out == nil || len(track.Cues) == 0 {
		return mediaError("selectable caption mux unavailable")
	}
	// A plain-text local sidecar is generated from the validated immutable
	// track. No user-provided subtitle script/filter or remote path is executed.
	sidecar, e := track.Sidecar("vtt", duration)
	if e != nil {
		return e
	}
	vtt := filepath.Join(out.Dir, "selected-captions.vtt")
	if e = writeNew(vtt, sidecar); e != nil {
		return e
	}
	dest := filepath.Join(out.Dir, "captioned.mp4")
	args := ffbase()
	args = append(args, inputArgs(out.Path)...)
	args = append(args, "-protocol_whitelist", "file,pipe", "-f", "webvtt", "-i", vtt, "-map", "0:v:0", "-map", "0:a:0", "-map", "1:s:0", "-c:v", "copy", "-c:a", "copy", "-c:s", "mov_text", "-metadata:s:s:0", "language=und", "-map_metadata", "-1", "-map_chapters", "-1", "-video_track_timescale", "30000", "-movflags", "+faststart", "-fs", strconv.FormatInt(maxExportBytes, 10), dest)
	if e = run(ctx, t.FFmpeg, args...); e != nil {
		return e
	}
	// A selectable subtitle track is the only deliberate addition. Match every
	// already independently verified encoded A/V packet digest AND timestamp.
	for _, stream := range []string{"v:0", "a:0"} {
		a, e := t.packetDigests(ctx, out.Path, stream)
		if e != nil {
			return e
		}
		b, e := t.packetDigests(ctx, dest, stream)
		if e != nil || !reflect.DeepEqual(a, b) {
			return mediaError("caption mux changed verified audio/video packets or presentation timing")
		}
	}
	q, e := t.probe(ctx, dest, false)
	if e != nil || len(q.Streams) != 3 || !videoFormat(q.Streams[0]) || q.Streams[0].Width != 1280 || q.Streams[0].Height != 720 || q.Streams[0].Packets != strconv.FormatInt(out.Frames, 10) || q.Streams[1].Codec != "aac" || q.Streams[1].Channels != 2 || q.Streams[2].Type != "subtitle" || q.Streams[2].Codec != "mov_text" {
		return mediaError("caption MP4 track structure differs")
	}
	// Independently decode all captions into plain WebVTT and require exact
	// original cue text and millisecond boundaries. Unsupported style/text
	// conversion fails instead of silently deleting a cue.
	read := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	read = append(read, inputArgs(dest)...)
	read = append(read, "-map", "0:s:0", "-c:s", "webvtt", "-f", "webvtt", "pipe:1")
	b, e := output(ctx, t.FFmpeg, captions.MaxBytes, read...)
	if e != nil {
		return e
	}
	decoded, e := captions.ParseSidecar(b, "vtt", duration)
	if e != nil || !reflect.DeepEqual(decoded, track) {
		return mediaError("selectable caption text or millisecond timing did not round-trip; use sidecar or explicit omit")
	}
	// Exact original packet evidence is enough to prove no media replaced. Also
	// verify the actual subtitle file size/hash and normal audio sample length.
	pcm, e := t.pcm(ctx, dest, false, out.Samples+1024, "")
	if e != nil || int64(len(pcm)/4) != out.Samples {
		return mediaError("caption mux changed decoded audio length")
	}
	sha, info, e := hashFile(dest, maxExportBytes)
	if e != nil || info.Size() <= 0 {
		return mediaError("caption output unavailable")
	}
	if !bytes.Equal(sidecar, func() []byte { x, _ := track.Sidecar("vtt", duration); return x }()) {
		return mediaError("caption snapshot changed")
	}
	out.Path, out.SHA, out.Size, out.Info = dest, sha, info.Size(), info
	_ = os.Remove(vtt) // only our generated transient sidecar; the saved track is untouched
	return nil
}
