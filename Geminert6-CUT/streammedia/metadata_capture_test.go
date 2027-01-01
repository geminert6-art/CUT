package streammedia

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"testing"
	"time"
)

func TestLimitedCaptureCopyContract(t *testing.T) {
	for _, lim := range []int{0, 8 << 10, 64 << 10} {
		data := bytes.Repeat([]byte{'x'}, lim)
		w := &limitedCapture{limit: lim}
		// Exercise normal reader-copy semantics regardless of bytes.Reader's WriterTo.
		reader := struct{ io.Reader }{bytes.NewReader(data)}
		n, e := io.Copy(w, reader)
		if e != nil || n != int64(lim) || w.Len() != lim || !bytes.Equal(w.Bytes(), data) || cap(w.buf) > lim {
			t.Fatalf("exact %d: wrote %d, retained %d, error %v", lim, n, w.Len(), e)
		}
		n, e = io.Copy(w, struct{ io.Reader }{bytes.NewReader([]byte{'y'})})
		if e == nil || n != 0 || w.Len() != lim || !bytes.Equal(w.Bytes(), data) || cap(w.buf) > lim {
			t.Fatalf("over %d: wrote %d, retained %d, error %v", lim, n, w.Len(), e)
		}
		w = &limitedCapture{limit: lim}
		n, e = io.Copy(w, struct{ io.Reader }{bytes.NewReader(append(data, 'y'))})
		if e == nil || n > int64(lim) || w.Len() > lim || cap(w.buf) > lim {
			t.Fatalf("oversized first transfer %d: %d, %v", lim, n, e)
		}
	}
}

// Exercise real os/exec metadata output (ordinary records from a synthetic local
// film). Accept an exact document. Refuse larger-than-budget stdout at BOTH caps.
func TestActualLimitedCaptureFFprobeStdout(t *testing.T) {
	tools := effectsTestTools(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	source := pairFixtureOriginal(t, ctx, tools)
	// Include packets from both tracks, and bounded payload digests to ensure
	// this 1.6-second fixture exceeds both 8 and 64 KiB test thresholds.

	args := []string{"-v", "error", "-show_packets", "-show_frames", "-show_data_hash", "sha256", "-show_entries", "packet=pts,dts,duration,size,pos,flags,data_hash,stream_index,pts_time,dts_time,duration_time:frame=stream_index,best_effort_timestamp,best_effort_timestamp_time,duration,duration_time,pix_fmt,width,height,nb_samples,channels,channel_layout", "-of", "json"}
	args = append(args, localMOVArgs(source, false)...)
	var complete limitedCapture
	complete.limit = 512 << 10
	e := directRun(ctx, tools.FFprobe, &complete, args)
	all := complete.Bytes()
	if e != nil || len(all) <= 64<<10 || len(all) > 512<<10 {
		t.Fatalf("ordinary fixture output: %d bytes, %v", len(all), e)
	}
	for _, lim := range []int{8192, 65536, len(all) - 1, len(all)} {
		c := exec.CommandContext(ctx, tools.FFprobe, args...)
		w := &limitedCapture{limit: lim}
		c.Stdout = w
		e := c.Run()
		if w.Len() > lim || cap(w.buf) > lim {
			t.Fatalf("captured over %d", lim)
		}
		if lim == len(all) {
			if e != nil || !bytes.Equal(all, w.Bytes()) {
				t.Fatalf("refused or altered exact %d-byte document: %v", lim, e)
			}
		} else if e == nil {
			t.Fatalf("accepted %d bytes with limit %d", len(all), lim)
		}
	}
	t.Logf("actual ffprobe stdout %d B: 8 KiB, 64 KiB and one-byte-under refused; exact document accepted", len(all))
}
