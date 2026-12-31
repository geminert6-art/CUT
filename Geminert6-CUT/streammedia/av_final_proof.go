package streammedia

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

func openAVProof(ctx context.Context, exe string, args []string) (*framePipe, error) {
	c := exec.CommandContext(ctx, exe, args...)
	c.WaitDelay = 2 * time.Second
	er := &errorCounter{}
	c.Stderr = er
	rd, e := c.StdoutPipe()
	if e != nil {
		return nil, e
	}
	if e = c.Start(); e != nil {
		rd.Close()
		return nil, e
	}
	return &framePipe{c, rd, er}, nil
}
func validDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	b, e := hex.DecodeString(s)
	return e == nil && hex.EncodeToString(b) == s
}
func videoFingerprint(ctx context.Context, t DirectTools, path string, frames int64, raw bool) (string, error) {
	if frames < 1 || frames > timeline2.MaxFrames {
		return "", audioFail("invalid frame fingerprint expectation")
	}
	a := []string{"-v", "error", "-select_streams", "v:0", "-show_streams", "-show_data_hash", "sha256", "-show_entries", "stream=extradata_hash", "-of", "json"}
	a = append(a, localMOVArgs(path, raw)...)
	out := limitedCapture{limit: 64 << 10}
	if e := directRun(ctx, t.FFprobe, &out, a); e != nil {
		return "", e
	}
	var m struct {
		Streams []struct {
			Hash string `json:"extradata_hash"`
		} `json:"streams"`
	}
	if e := json.Unmarshal(out.Bytes(), &m); e != nil || len(m.Streams) != 1 || !strings.HasPrefix(m.Streams[0].Hash, "SHA256:") || !validDigest(strings.TrimPrefix(m.Streams[0].Hash, "SHA256:")) {
		return "", audioFail("H264 extradata digest missing")
	}
	h := sha256.New()
	_, _ = io.WriteString(h, "CUT-H264-EXACT-1\n"+m.Streams[0].Hash+"\n")
	a = []string{"-v", "error", "-select_streams", "v:0", "-show_packets", "-show_data_hash", "sha256", "-show_entries", "packet=pts,dts,duration,data_hash", "-of", "compact=p=1:nk=0"}
	a = append(a, localMOVArgs(path, raw)...)
	p, e := openAVProof(ctx, t.FFprobe, a)
	if e != nil {
		return "", e
	}
	defer p.abort()
	sc := bufio.NewScanner(p.rd)
	sc.Buffer(make([]byte, 4096), 64<<10)
	var i int64
	for sc.Scan() {
		if e = ctx.Err(); e != nil {
			return "", e
		}
		prefix := fmt.Sprintf("packet|pts=%d|dts=%d|duration=1000|data_hash=SHA256:", i*1000, i*1000)
		line := sc.Text()
		if i >= frames || !strings.HasPrefix(line, prefix) || !validDigest(strings.TrimPrefix(line, prefix)) {
			return "", audioFail("H264 packet payload/clock differs")
		}
		_, _ = io.WriteString(h, line+"\n")
		i++
	}
	if e = sc.Err(); e != nil {
		return "", e
	}
	if i != frames {
		return "", audioFail("H264 packet count differs")
	}
	if e = p.finish(); e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), ctx.Err()
}
func verifyAVInventory(ctx context.Context, t DirectTools, path string, p timeline2.Plan, raw bool) error {
	a := []string{"-v", "error", "-show_entries", "stream=index,codec_type,codec_name,profile,sample_rate,channels,channel_layout,time_base,start_pts,duration_ts", "-of", "json"}
	a = append(a, localMOVArgs(path, raw)...)
	o := limitedCapture{limit: 64 << 10}
	if e := directRun(ctx, t.FFprobe, &o, a); e != nil {
		return e
	}
	var m struct {
		Streams []struct {
			Index    *int   `json:"index"`
			Type     string `json:"codec_type"`
			Codec    string `json:"codec_name"`
			Profile  string `json:"profile"`
			Rate     string `json:"sample_rate"`
			Channels int    `json:"channels"`
			Layout   string `json:"channel_layout"`
			Clock    string `json:"time_base"`
			Start    *int64 `json:"start_pts"`
			Dur      *int64 `json:"duration_ts"`
		} `json:"streams"`
	}
	if e := json.Unmarshal(o.Bytes(), &m); e != nil || len(m.Streams) != 2 {
		return audioFail("final A/V stream inventory differs")
	}
	v, s := m.Streams[0], m.Streams[1]
	n := p.Samples
	if raw {
		n += 1024
	}
	if v.Index == nil || *v.Index != 0 || v.Type != "video" || v.Codec != "h264" || v.Clock != fmt.Sprintf("1/%d", p.FrameRate.Numerator*1000) || v.Start == nil || *v.Start != 0 || v.Dur == nil || *v.Dur != p.Frames*1000 || s.Index == nil || *s.Index != 1 || s.Type != "audio" || s.Codec != "aac" || s.Profile != "LC" || s.Rate != "48000" || s.Channels != 2 || s.Layout != "stereo" || s.Clock != "1/48000" || s.Start == nil || *s.Start != 0 || s.Dur == nil || *s.Dur != n {
		return audioFail("final A/V media clock/profile differs")
	}
	return nil
}
func verifyAACPacketsFile(ctx context.Context, t DirectTools, path string, n int64, raw bool) error {
	a := []string{"-v", "error", "-select_streams", "a:0", "-show_packets", "-show_entries", "packet=pts,dts,duration:packet_side_data=side_data_type,skip_samples,discard_padding", "-of", "compact=p=1:nk=0"}
	a = append(a, localMOVArgs(path, raw)...)
	p, e := openAVProof(ctx, t.FFprobe, a)
	if e != nil {
		return e
	}
	defer p.abort()
	if e = VerifyAACPacketClock(ctx, p.rd, n, raw); e != nil {
		return e
	}
	return p.finish()
}
func openAACDecode(ctx context.Context, t DirectTools, path string, raw bool) (*framePipe, error) {
	a := append(directBase(), localMOVArgs(path, raw)...)
	a = append(a, "-map", "0:a:0", "-vn", "-sn", "-dn", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	return openAVProof(ctx, t.FFmpeg, a)
}

type DirectAVProof struct {
	PCM               PCMEvidence
	Edit              AACEditEvidence
	Audio             AACDecodedEvidence
	VideoPacketSHA256 string
}

func verifyFinalDirectAV(ctx context.Context, t DirectTools, p timeline2.Plan, video *DirectResult, pcmPath string, expected PCMEvidence, outPath string, maxOut, maxPCM int64) (DirectAVProof, string, os.FileInfo, error) {
	var z DirectAVProof
	fail := func(e error) (DirectAVProof, string, os.FileInfo, error) { return z, "", nil, e }
	if video == nil || video.Frames != p.Frames || video.Width != p.Width || video.Height != p.Height || video.Rate != p.FrameRate || expected.Samples != p.Samples || expected.Bytes != p.Samples*4 {
		return fail(audioFail("mux input receipt/plan differs"))
	}
	vh, vi, e := digestOrdinary(ctx, video.Path, maxOut)
	if e != nil || vh != video.SHA256 || vi.Size() != video.Bytes {
		return fail(audioFail("intermediate video receipt differs"))
	}
	ph, pi, e := digestOrdinary(ctx, pcmPath, maxPCM)
	if e != nil || ph != expected.SHA256 || pi.Size() != expected.Bytes {
		return fail(audioFail("mixed PCM receipt differs"))
	}
	h, prior, e := digestOrdinary(ctx, outPath, maxOut)
	if e != nil {
		return fail(e)
	}
	f, e := os.Open(outPath)
	if e != nil {
		return fail(e)
	}
	defer f.Close()
	fi, e := f.Stat()
	if e != nil || !sameFile(prior, fi) {
		return fail(audioFail("candidate identity differs"))
	}
	edit, e := VerifyAACEditList(f, fi.Size(), p.Samples)
	if e != nil {
		return fail(e)
	}
	sel := SelectedVideo{Stream: 0, Width: p.Width, Height: p.Height, Clock: Clock{Rate: p.FrameRate, TimeBase: timeline2.Time{Numerator: 1, Denominator: p.FrameRate.Numerator * 1000}, ExpectedFrames: p.Frames}}
	var videoFP string
	for _, raw := range []bool{false, true} {
		if e = verifyAVInventory(ctx, t, outPath, p, raw); e != nil {
			return fail(e)
		}
		if _, e = VerifySelectedFileCFRMode(ctx, t.FFprobe, outPath, sel, raw); e != nil {
			return fail(e)
		}
		before, e := videoFingerprint(ctx, t, video.Path, p.Frames, raw)
		if e != nil {
			return fail(e)
		}
		after, e := videoFingerprint(ctx, t, outPath, p.Frames, raw)
		if e != nil {
			return fail(e)
		}
		if before != after || (videoFP != "" && before != videoFP) {
			return fail(audioFail("A/V mux changed verified video payload/clock"))
		}
		videoFP = before
		if e = verifyAACPacketsFile(ctx, t, outPath, p.Samples, raw); e != nil {
			return fail(e)
		}
	}
	ref, e := os.Open(pcmPath)
	if e != nil {
		return fail(e)
	}
	defer ref.Close()
	ri, e := ref.Stat()
	if e != nil || !sameFile(ri, pi) {
		return fail(audioFail("reference PCM identity changed"))
	}
	n, e := openAACDecode(ctx, t, outPath, false)
	if e != nil {
		return fail(e)
	}
	defer n.abort()
	r, e := openAACDecode(ctx, t, outPath, true)
	if e != nil {
		return fail(e)
	}
	defer r.abort()
	proof, e := VerifyAACDecoded(ctx, ref, n.rd, r.rd, p.Samples)
	if e != nil {
		return fail(e)
	}
	if e = n.finish(); e != nil {
		return fail(e)
	}
	if e = r.finish(); e != nil {
		return fail(e)
	}
	if proof.SourcePCMSHA256 != expected.SHA256 || proof.PrimingSamples != edit.PrimingSamples || proof.PresentedSamples != edit.PresentedSamples || proof.TerminalPaddingSamples != edit.TerminalPaddingSamples {
		return fail(audioFail("independent AAC proofs disagree"))
	}
	for _, x := range []struct {
		path, hash string
		limit      int64
		info       os.FileInfo
	}{{video.Path, vh, maxOut, vi}, {pcmPath, ph, maxPCM, pi}, {outPath, h, maxOut, prior}} {
		s, i, e := digestOrdinary(ctx, x.path, x.limit)
		if e != nil || s != x.hash || !sameFile(i, x.info) {
			return fail(audioFail("mux proof file changed"))
		}
	}
	if e = ctx.Err(); e != nil {
		return fail(e)
	}
	return DirectAVProof{expected, edit, proof, videoFP}, h, prior, nil
}
