package streammedia

import (
	"bufio"
	"context"
	"fmt"
	"strconv"
	"strings"
)

func verifyPCMFrames(ctx context.Context, t DirectTools, path string, samples int64, raw bool) error {
	a := []string{"-v", "error", "-select_streams", "a:0", "-show_frames", "-show_entries", "frame=stream_index,best_effort_timestamp,duration,nb_samples,sample_fmt,channels,channel_layout", "-of", "compact=p=1:nk=0"}
	input, wav, e := pcmInput(path, raw)
	if e != nil {
		return e
	}
	a = append(a, input...)
	p, e := openAVProof(ctx, t.FFprobe, a)
	if e != nil {
		return e
	}
	defer p.abort()
	sc := bufio.NewScanner(p.rd)
	sc.Buffer(make([]byte, 4096), 64<<10)
	var cursor int64
	for sc.Scan() {
		if e = ctx.Err(); e != nil {
			return e
		}
		line := strings.Split(sc.Text(), "|")
		if len(line) != 8 || line[0] != "frame" {
			return audioFail("PCM frame record differs")
		}
		m := map[string]string{}
		for _, part := range line[1:] {
			k, v, ok := strings.Cut(part, "=")
			if !ok || m[k] != "" {
				return audioFail("invalid PCM frame field")
			}
			m[k] = v
		}
		n, e := strconv.ParseInt(m["nb_samples"], 10, 64)
		if e != nil || n < 1 || n > samples-cursor || m["stream_index"] != "0" || m["best_effort_timestamp"] != fmt.Sprint(cursor) || m["duration"] != fmt.Sprint(n) || m["sample_fmt"] != "s16" || m["channels"] != "2" || (m["channel_layout"] != "stereo" && !(wav && m["channel_layout"] == "unknown")) {
			return audioFail("selected PCM frame clock or layout differs")
		}
		cursor += n
	}
	if e = sc.Err(); e != nil {
		return e
	}
	if cursor != samples {
		return audioFail("selected PCM frame coverage differs")
	}
	return p.finish()
}
