package streammedia

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestActualNormalizeSelectedAudio(t *testing.T) {
	if testing.Short() {
		t.Skip("actual local codecs")
	}
	ff, fp := os.Getenv("CUT_TEST_FFMPEG"), os.Getenv("CUT_TEST_FFPROBE")
	if ff == "" || fp == "" {
		t.Skip("explicit local tools")
	}
	for _, x := range []struct{ codec, format, ext string }{{"libmp3lame", "mp3", "mp3"}, {"flac", "flac", "flac"}, {"aac", "ipod", "m4a"}, {"aac", "adts", "aac"}, {"libvorbis", "ogg", "ogg"}, {"pcm_s24le", "wav", "wav"}} {
		t.Run(x.ext, func(t *testing.T) {
			d := t.TempDir()
			if e := os.Chmod(d, 0700); e != nil {
				t.Fatal(e)
			}
			src := filepath.Join(d, "source."+x.ext)
			c := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=997:sample_rate=44100:duration=0.1", "-ac", "1", "-c:a", x.codec, "-f", x.format, src)
			if b, e := c.CombinedOutput(); e != nil {
				t.Fatal(e, string(b))
			}
			ctx := context.Background()
			h, i, e := digestOrdinary(ctx, src, 8<<20)
			if e != nil {
				t.Fatal(e)
			}
			a := DirectAsset{Path: src, SHA256: h, Bytes: i.Size()}
			opts := AudioNormalizeOptions{MaxOriginalBytes: 8 << 20, MaxNormalizedBytes: 2 << 20, MaxSamples: 48000}
			dest := filepath.Join(d, "normalized.wav")
			out, e := NormalizeSelectedAudio(ctx, DirectTools{ff, fp}, a, dest, opts)
			if e != nil {
				t.Fatal(e)
			}
			if out.OriginalSHA256 != h || out.Audio.SampleRate != 48000 || out.Audio.Channels != 2 || out.Audio.DurationSamples < 4000 || out.Audio.DurationSamples > 7000 || out.PCM.Bytes != out.Audio.DurationSamples*4 || !validDigest(out.NormalizedSHA256) || !validDigest(out.PCM.SHA256) {
				t.Fatal(out)
			}
			t.Logf("%s normalized exactly to %d stereo pairs; original=%s", x.ext, out.Audio.DurationSamples, out.OriginalCodec)
			if _, e = NormalizeSelectedAudio(ctx, DirectTools{ff, fp}, a, dest, opts); e == nil {
				t.Fatal("overwrote normalized file")
			}
			again, _, e := digestOrdinary(ctx, dest, 2<<20)
			if e != nil || again != out.NormalizedSHA256 {
				t.Fatal("normalized file changed")
			}
			opts.MaxSamples = 32
			if _, e = NormalizeSelectedAudio(ctx, DirectTools{ff, fp}, a, filepath.Join(d, fmt.Sprintf("tiny.%s.wav", x.ext)), opts); e == nil {
				t.Fatal("decode sample budget ignored")
			}
		})
	}
}
