package streammedia

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strconv"
	"time"
)

// Private, fixed-profile writer. It receives only freshly encoded, bounded
// fragments generated below. There is no general-purpose user MP4 box passthrough.
func pairProcess(ctx context.Context, exe string, stdin io.Reader, w io.Writer, args []string) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	c := exec.CommandContext(ctx, exe, args...)
	c.WaitDelay = 2 * time.Second
	c.Stdin = stdin
	c.Stdout = w
	var er errorCounter
	c.Stderr = &er
	if e := c.Run(); e != nil || er.observed {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return directFail("paired media encoder/probe failed")
	}
	return ctx.Err()
}

// The final classic MP4 must be written without giving the encoder a mutable
// destination or introducing imprecise AAC duration/priming. FFmpeg writes
// a short intermediate to capped stdout; Go emits immutable sample payloads
// and determinate classic sample tables once, forward-only, to the private stage.
func pairRender(ctx context.Context, t DirectTools, path string, pcm io.Reader, p pairPlan, w io.Writer) error {
	args := append(directBase(), localMOVArgs(path, false)...)
	args = append(args, "-protocol_whitelist", "pipe", "-format_whitelist", "wav", "-f", "wav", "-i", "pipe:0", "-map", "0:v:0", "-map", "1:a:0", "-sn", "-dn",
		"-vf", fmt.Sprintf("trim=start_frame=%d:end_frame=%d,setpts=PTS-STARTPTS,setsar=1,format=yuv420p", p.first, p.end),
		"-fps_mode", "passthrough", "-enc_time_base:v", "1/30", "-c:v", "libx264", "-profile:v", "high", "-preset", "veryfast", "-threads:v", "2", "-crf", "16", "-bf", "0", "-g", "60", "-x264-params", "open-gop=0:scenecut=0:colorprim=bt709:transfer=bt709:colormatrix=bt709:range=tv",
		"-color_range", "tv", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-c:a", "aac", "-profile:a", "aac_low", "-b:a", "192k", "-ar", "48000", "-ac", "2",
		"-map_metadata", "-1", "-map_chapters", "-1", "-movie_timescale", "240000", "-video_track_timescale", "30000", "-movflags", "+frag_keyframe+delay_moov+default_base_moof", "-f", "mp4", "pipe:1")
	var frag bytes.Buffer
	if e := pairProcess(ctx, t.FFmpeg, pcm, &cappedWriter{w: &frag, left: nativePairStreamCap}, args); e != nil {
		return e
	}
	return pairFlatten(ctx, t, frag.Bytes(), p.plan.Frames, w)
}

func p32(n int64) []byte { return binary.BigEndian.AppendUint32(nil, uint32(n)) }
func p16(n int64) []byte { return binary.BigEndian.AppendUint16(nil, uint16(n)) }
func pcat(items ...[]byte) []byte {
	var b bytes.Buffer
	for _, v := range items {
		b.Write(v)
	}
	return b.Bytes()
}
func pbox(typ string, items ...[]byte) []byte {
	var b bytes.Buffer
	b.Write(make([]byte, 4))
	b.WriteString(typ)
	for _, v := range items {
		b.Write(v)
	}
	a := b.Bytes()
	binary.BigEndian.PutUint32(a, uint32(len(a)))
	return a
}
func pfull(typ string, flags int64, items ...[]byte) []byte {
	return pbox(typ, append([][]byte{p32(flags)}, items...)...)
}

var pairIdentityMatrix = pcat(p32(1<<16), p32(0), p32(0), p32(0), p32(1<<16), p32(0), p32(0), p32(0), p32(1<<30))

type pairPacket struct {
	Index *int   `json:"stream_index"`
	Pos   string `json:"pos"`
	Size  string `json:"size"`
	Flags string `json:"flags"`
	PTS   *int64 `json:"pts"`
	DTS   *int64 `json:"dts"`
}
type pairChunk struct {
	samples [][]byte
	keys    []uint32
	stsd    []byte
	size    int64
}

func pairTrackEntry(r *bytes.Reader, trak mpBox) (string, []byte, error) {
	md, e := mpInside(r, trak, "mdia")
	if e != nil {
		return "", nil, e
	}
	h, e := mpInside(r, md, "hdlr")
	if e != nil || h.end-h.start < 12 {
		return "", nil, directFail("fragment lacks handler")
	}
	typ, e := mpRead(r, h.start+8, 4)
	if e != nil {
		return "", nil, e
	}
	mi, e := mpInside(r, md, "minf")
	if e != nil {
		return "", nil, e
	}
	st, e := mpInside(r, mi, "stbl")
	if e != nil {
		return "", nil, e
	}
	sd, e := mpInside(r, st, "stsd")
	if e != nil {
		return "", nil, e
	}
	if sd.end-sd.start < 16 || sd.end-sd.start > 4096 {
		return "", nil, directFail("unqualified encoded sample entry length")
	}
	payload, e := mpRead(r, sd.start, int(sd.end-sd.start))
	if e != nil {
		return "", nil, e
	}
	want := "avc1"
	if string(typ) == "soun" {
		want = "mp4a"
	} else if string(typ) != "vide" {
		return "", nil, directFail("unexpected fragment track")
	}
	if binary.BigEndian.Uint32(payload) != 0 || binary.BigEndian.Uint32(payload[4:]) != 1 || int(binary.BigEndian.Uint32(payload[8:])) != len(payload)-8 || string(payload[12:16]) != want {
		return "", nil, directFail("unqualified fresh sample description")
	}
	// Even the fresh encoder's sample entry must describe local in-file data.
	// Retain codec configuration only from an ordinary known profile; never
	// promote an unrecognized child or an external sample-reference index.
	if len(payload) < 44 || !bytes.Equal(payload[16:22], make([]byte, 6)) || binary.BigEndian.Uint16(payload[22:24]) != 1 {
		return "", nil, directFail("nonlocal encoded sample reference")
	}
	at := int64(44)
	required := "esds"
	if want == "avc1" {
		at = 94
		required = "avcC"
		if int64(len(payload)) < at || binary.BigEndian.Uint16(payload[40:42]) != 1280 || binary.BigEndian.Uint16(payload[42:44]) != 720 {
			return "", nil, directFail("encoded picture entry differs")
		}
	} else if binary.BigEndian.Uint16(payload[32:34]) != 2 || binary.BigEndian.Uint32(payload[40:44]) != 48000<<16 {
		return "", nil, directFail("encoded stereo sample entry differs")
	}
	sub, e := mpChildren(bytes.NewReader(payload), at, int64(len(payload)))
	if e != nil {
		return "", nil, e
	}
	seen := map[string]bool{}
	for _, child := range sub {
		allowed := child.typ == required || child.typ == "btrt" || (want == "avc1" && (child.typ == "pasp" || child.typ == "colr" || child.typ == "fiel"))
		if !allowed || seen[child.typ] {
			return "", nil, directFail("unexpected encoded configuration")
		}
		seen[child.typ] = true
	}
	if !seen[required] {
		return "", nil, directFail("required codec configuration absent")
	}
	return string(typ), pbox("stsd", payload), nil
}
func pairFlatten(ctx context.Context, t DirectTools, frag []byte, frames int64, out io.Writer) error {
	if ctx == nil || int64(len(frag)) > nativePairStreamCap || frames < 1 || frames > nativePairMaxFrames || out == nil {
		return directFail("unqualified paired mux bounds")
	}
	samples := frames * 1600
	r := bytes.NewReader(frag)
	top, e := mpChildren(r, 0, int64(len(frag)))
	if e != nil {
		return e
	}
	mo, e := mpOne(top, "moov")
	if e != nil {
		return e
	}
	children, e := mpChildren(r, mo.start, mo.end)
	if e != nil {
		return e
	}
	tracks := [2]pairChunk{}
	for _, b := range children {
		if b.typ == "trak" {
			typ, sd, e := pairTrackEntry(r, b)
			if e != nil {
				return e
			}
			i := 0
			if typ == "soun" {
				i = 1
			}
			if tracks[i].stsd != nil {
				return directFail("duplicate encoded track")
			}
			tracks[i].stsd = sd
		}
	}
	if tracks[0].stsd == nil || tracks[1].stsd == nil {
		return directFail("encoded stream missing")
	}
	var meta struct {
		Packets []pairPacket `json:"packets"`
	}
	var m limitedCapture
	m.limit = 128 << 10
	args := []string{"-v", "error", "-show_packets", "-show_entries", "packet=stream_index,pos,size,flags,pts,dts", "-of", "json", "-protocol_whitelist", "pipe", "-format_whitelist", "mov", "-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0", "-i", "pipe:0"}
	if e = pairProcess(ctx, t.FFprobe, bytes.NewReader(frag), &cappedWriter{w: &m, left: 128 << 10}, args); e != nil {
		return e
	}
	if e = json.Unmarshal(m.Bytes(), &meta); e != nil || int64(len(meta.Packets)) != frames+1+(samples+1023)/1024 {
		return directFail("paired encoder packet count differs")
	}
	type span struct{ lo, hi int64 }
	var used []span
	var origins [2]int64
	for _, pkt := range meta.Packets {
		if pkt.Index == nil || (*pkt.Index != 0 && *pkt.Index != 1) || pkt.PTS == nil || pkt.DTS == nil || *pkt.PTS != *pkt.DTS {
			return directFail("paired packet inventory/order differs")
		}
		i := *pkt.Index
		tr := &tracks[i]
		seq := int64(len(tr.samples))
		step := int64(1000)
		if i == 1 {
			step = 1024
		}
		if seq == 0 {
			origins[i] = *pkt.PTS
		}
		if *pkt.PTS != origins[i]+seq*step {
			return directFail("fragment timestamps reordered")
		}
		pos, err := strconv.ParseInt(pkt.Pos, 10, 64)
		if err != nil {
			return err
		}
		n, err := strconv.ParseInt(pkt.Size, 10, 64)
		if err != nil || pos < 0 || pos > int64(len(frag)) || n < 1 || n > int64(len(frag))-pos {
			return directFail("fragment packet exceeds bounds")
		}
		found := false
		for _, b := range top {
			if b.typ == "mdat" && pos >= b.start && pos+n <= b.end {
				found = true
				break
			}
		}
		if !found {
			return directFail("packet outside media data")
		}
		used = append(used, span{pos, pos + n})
		tr.samples = append(tr.samples, frag[pos:pos+n])
		tr.size += n
		if i == 0 && len(pkt.Flags) > 0 && pkt.Flags[0] == 'K' {
			tr.keys = append(tr.keys, uint32(seq+1))
		}
	}
	sort.Slice(used, func(i, j int) bool { return used[i].lo < used[j].lo })
	for i := 1; i < len(used); i++ {
		if used[i].lo < used[i-1].hi {
			return directFail("overlapping encoded payloads")
		}
	}
	if int64(len(tracks[0].samples)) != frames || int64(len(tracks[1].samples)) != 1+(samples+1023)/1024 || len(tracks[0].keys) == 0 || tracks[0].keys[0] != 1 {
		return directFail("missing video keyframe or AAC access units")
	}
	ft := pbox("ftyp", []byte("isom"), p32(512), []byte("isomiso2avc1mp41"))
	videoOff := int64(len(ft)) + 8
	audioOff := videoOff + tracks[0].size
	movieTicks := samples * 5
	mv := pfull("mvhd", 0, p32(0), p32(0), p32(240000), p32(movieTicks), p32(1<<16), p16(1<<8), make([]byte, 10), pairIdentityMatrix, make([]byte, 24), p32(3))
	metaBox := pbox("moov", mv, pairTrackBox(0, &tracks[0], frames, samples, videoOff), pairTrackBox(1, &tracks[1], frames, samples, audioOff))
	size := int64(len(ft)+8+len(metaBox)) + tracks[0].size + tracks[1].size
	if size > nativePairStreamCap {
		return directFail("final paired export exceeds bound")
	}
	w := &cappedWriter{w: out, left: size}
	write := func(b []byte) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		_, e := w.Write(b)
		return e
	}
	if e = write(ft); e != nil {
		return e
	}
	if e = write(pcat(p32(8+tracks[0].size+tracks[1].size), []byte("mdat"))); e != nil {
		return e
	}
	for _, tr := range tracks {
		for _, b := range tr.samples {
			if e = write(b); e != nil {
				return e
			}
		}
	}
	if e = write(metaBox); e != nil {
		return e
	}
	if w.left != 0 {
		return io.ErrShortWrite
	}
	return ctx.Err()
}
func pairTrackBox(i int, tr *pairChunk, frames, samples, offset int64) []byte {
	t := "vide"
	hdr := pfull("vmhd", 1, make([]byte, 8))
	duration, scale, mediaStart := frames*1000, int64(30000), int64(0)
	w, h, vol := int64(1280), int64(720), int64(0)
	n := int64(len(tr.samples))
	timing := pcat(p32(1), p32(n), p32(1000))
	var sync []byte
	if i == 0 {
		var ks bytes.Buffer
		ks.Write(p32(int64(len(tr.keys))))
		for _, k := range tr.keys {
			ks.Write(p32(int64(k)))
		}
		sync = pfull("stss", 0, ks.Bytes())
	} else {
		t = "soun"
		hdr = pfull("smhd", 0, p32(0))
		duration, scale, mediaStart = samples+1024, 48000, 1024
		w, h, vol = 0, 0, 256
		last := samples % 1024
		if last == 0 {
			timing = pcat(p32(1), p32(n), p32(1024))
		} else {
			timing = pcat(p32(2), p32(n-1), p32(1024), p32(1), p32(last))
		}
	}
	mvDur := samples * 5
	tk := pfull("tkhd", 3, p32(0), p32(0), p32(int64(i+1)), p32(0), p32(mvDur), make([]byte, 12), p16(vol), p16(0), pairIdentityMatrix, p32(w<<16), p32(h<<16))
	ed := pbox("edts", pfull("elst", 0, p32(1), p32(mvDur), p32(mediaStart), p16(1), p16(0)))
	md := pfull("mdhd", 0, p32(0), p32(0), p32(scale), p32(duration), p16(0x55c4), p16(0))
	hand := pfull("hdlr", 0, p32(0), []byte(t), make([]byte, 12), append([]byte(t), 0))
	var sizes bytes.Buffer
	sizes.Write(p32(0))
	sizes.Write(p32(n))
	for _, s := range tr.samples {
		sizes.Write(p32(int64(len(s))))
	}
	table := pbox("stbl", tr.stsd, pfull("stts", 0, timing), sync, pfull("stsc", 0, p32(1), p32(1), p32(n), p32(1)), pfull("stsz", 0, sizes.Bytes()), pfull("stco", 0, p32(1), p32(offset)))
	dinf := pbox("dinf", pfull("dref", 0, p32(1), pfull("url ", 1)))
	return pbox("trak", tk, ed, pbox("mdia", md, hand, pbox("minf", hdr, dinf, table)))
}
