package streammedia

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/geminert6-art/cut/timeline"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

type SelectedVideo struct {
	Stream        int
	Width, Height int
	Clock         Clock
}

// Keep the backing buffer private: all stdout transfers, including io.Copy's
// optional fast paths, must go through Write. Never grow capacity beyond limit.
type limitedCapture struct {
	buf   []byte
	limit int
}

func (w *limitedCapture) Len() int      { return len(w.buf) }
func (w *limitedCapture) Bytes() []byte { return w.buf[:len(w.buf):len(w.buf)] }
func (w *limitedCapture) Write(p []byte) (int, error) {
	if w.limit < 0 || w.Len() > w.limit || len(p) > w.limit-w.Len() {
		return 0, errors.New("stream media: metadata output limit")
	}
	if len(p) == 0 {
		return 0, nil
	}
	if w.buf == nil {
		w.buf = make([]byte, 0, w.limit)
	}
	w.buf = append(w.buf, p...)
	return len(p), nil
}
func localMOVArgs(file string, raw bool) []string {
	a := []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", "mov", "-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0"}
	if raw {
		a = append(a, "-ignore_editlist", "1")
	}
	return append(a, "-i", file)
}

type selectedMetadata struct {
	Streams []struct {
		Index      *int   `json:"index"`
		Codec      string `json:"codec_name"`
		Type       string `json:"codec_type"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		Pixel      string `json:"pix_fmt"`
		SAR        string `json:"sample_aspect_ratio"`
		Range      string `json:"color_range"`
		Space      string `json:"color_space"`
		Transfer   string `json:"color_transfer"`
		Primaries  string `json:"color_primaries"`
		FieldOrder string `json:"field_order"`
		Rate       string `json:"avg_frame_rate"`
		Base       string `json:"time_base"`
		Start      *int64 `json:"start_pts"`
		Duration   *int64 `json:"duration_ts"`
		Packets    string `json:"nb_read_packets"`
		Disp       struct {
			Attached *int `json:"attached_pic"`
		} `json:"disposition"`
		Side []json.RawMessage `json:"side_data_list"`
	} `json:"streams"`
}

func checkSelectedMetadata(b []byte, v SelectedVideo) error {
	var doc selectedMetadata
	dec := json.NewDecoder(bytes.NewReader(b))
	if e := dec.Decode(&doc); e != nil {
		return e
	}
	var trailing any
	if e := dec.Decode(&trailing); e != io.EOF {
		return errors.New("stream media: trailing metadata")
	}
	if len(doc.Streams) != 1 {
		return errors.New("stream media: selected metadata missing or ambiguous")
	}
	s := doc.Streams[0]
	step, e := v.Clock.step()
	if e != nil {
		return e
	}
	r, re := timeline.ParseTime(s.Rate)
	base, be := timeline.ParseTime(s.Base)
	if s.Index == nil || *s.Index != v.Stream || s.Type != "video" || s.Codec != "h264" || s.Width != v.Width || s.Height != v.Height || s.Pixel != "yuv420p" || s.SAR != "1:1" || s.Range != "tv" || s.Space != "bt709" || s.Transfer != "bt709" || s.Primaries != "bt709" || s.FieldOrder != "progressive" || s.Disp.Attached == nil || *s.Disp.Attached != 0 || len(s.Side) != 0 || re != nil || be != nil || r != v.Clock.Rate || base != v.Clock.TimeBase || s.Start == nil || *s.Start != v.Clock.FirstPTS || s.Duration == nil || *s.Duration != step*v.Clock.ExpectedFrames || s.Packets != strconv.FormatInt(v.Clock.ExpectedFrames, 10) {
		return errors.New("stream media: selected MP4 stream does not match declared SDR709 CFR geometry and clock")
	}
	return nil
}
func VerifySelectedFileCFR(ctx context.Context, ffprobe, file string, v SelectedVideo) (ClockEvidence, error) {
	return VerifySelectedFileCFRMode(ctx, ffprobe, file, v, false)
}
func VerifySelectedFileCFRMode(ctx context.Context, ffprobe, file string, v SelectedVideo, raw bool) (ClockEvidence, error) {
	if ctx == nil || !filepath.IsAbs(ffprobe) || !filepath.IsAbs(file) || v.Stream < 0 || v.Stream > 255 || v.Width < 2 || v.Height < 2 || v.Width > 3840 || v.Height > 3840 || v.Width%2 != 0 || v.Height%2 != 0 || v.Width*v.Height > 3840*2160 {
		return ClockEvidence{}, errors.New("invalid selected source")
	}
	if e := ctx.Err(); e != nil {
		return ClockEvidence{}, e
	}
	if _, e := v.Clock.step(); e != nil {
		return ClockEvidence{}, e
	}
	before, e := os.Lstat(file)
	if e != nil || !before.Mode().IsRegular() || before.Size() < 1 {
		return ClockEvidence{}, errors.New("source must be ordinary snapshot")
	}
	args := []string{"-v", "error", "-select_streams", strconv.Itoa(v.Stream), "-count_packets", "-show_entries", "stream=index,codec_type,codec_name,width,height,pix_fmt,sample_aspect_ratio,color_range,color_space,color_transfer,color_primaries,field_order,avg_frame_rate,time_base,start_pts,duration_ts,nb_read_packets:stream_disposition=attached_pic:stream_side_data=side_data_type,rotation", "-of", "json"}
	args = append(args, localMOVArgs(file, raw)...)
	cmd := exec.CommandContext(ctx, ffprobe, args...)
	cmd.WaitDelay = 2 * time.Second
	capture := limitedCapture{limit: 64 << 10}
	var errs errorCounter
	cmd.Stdout = &capture
	cmd.Stderr = &errs
	if e = cmd.Run(); e != nil || errs.observed {
		return ClockEvidence{}, errors.New("selected metadata probe failed")
	}
	if e = checkSelectedMetadata(capture.Bytes(), v); e != nil {
		return ClockEvidence{}, e
	}
	args = []string{"-v", "error", "-select_streams", strconv.Itoa(v.Stream), "-show_frames", "-show_entries", "frame=stream_index,best_effort_timestamp,duration,interlaced_frame,width,height,pix_fmt,sample_aspect_ratio,color_range,color_space,color_primaries,color_transfer", "-of", "compact=p=1:nk=0"}
	args = append(args, localMOVArgs(file, raw)...)
	cmd = exec.CommandContext(ctx, ffprobe, args...)
	cmd.WaitDelay = 2 * time.Second
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return ClockEvidence{}, e
	}
	errs = errorCounter{}
	cmd.Stderr = &errs
	if e = cmd.Start(); e != nil {
		return ClockEvidence{}, errors.New("selected decoder unavailable")
	}
	proof, e := verifyCompact(ctx, pipe, v.Clock, v.Stream, &v)
	if e != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return ClockEvidence{}, e
	}
	if e = cmd.Wait(); e != nil || errs.observed {
		return ClockEvidence{}, errors.New("selected decoder reported an error")
	}
	after, e := os.Lstat(file)
	if e != nil || !os.SameFile(before, after) || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return ClockEvidence{}, fmt.Errorf("selected snapshot changed")
	}
	return proof, nil
}
func VerifySingleVideoStream(ctx context.Context, ffprobe, file string) error {
	if ctx == nil || !filepath.IsAbs(ffprobe) || !filepath.IsAbs(file) {
		return errors.New("invalid trusted probe or snapshot")
	}
	i, e := os.Lstat(file)
	if e != nil || !i.Mode().IsRegular() || i.Size() < 1 {
		return errors.New("invalid ordinary snapshot")
	}
	c := exec.CommandContext(ctx, ffprobe, append([]string{"-v", "error", "-show_entries", "stream=index,codec_type", "-of", "json"}, localMOVArgs(file, false)...)...)
	c.WaitDelay = 2 * time.Second
	out := limitedCapture{limit: 64 << 10}
	var errs errorCounter
	c.Stdout = &out
	c.Stderr = &errs
	if e = c.Run(); e != nil || errs.observed {
		return errors.New("stream inventory unavailable")
	}
	var doc struct {
		Streams []struct {
			Index *int   `json:"index"`
			Type  string `json:"codec_type"`
		} `json:"streams"`
	}
	if e = json.Unmarshal(out.Bytes(), &doc); e != nil || len(doc.Streams) != 1 || doc.Streams[0].Index == nil || *doc.Streams[0].Index != 0 || doc.Streams[0].Type != "video" {
		return errors.New("video-only cut cannot drop additional streams")
	}
	return nil
}
