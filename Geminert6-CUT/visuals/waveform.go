package visuals

import (
	"context"
	"encoding/binary"
	"io"
	"math"
	"strconv"
)

// Reduce PCM samples into bin-local extrema without buffering the media.
// Each input frame is interleaved signed little-endian PCM, and stereo
// channels are never downmixed into potentially cancelling signals.
func readPeaks(ctx context.Context, r io.Reader, samples, channels, bins, tolerance int) (*Waveform, error) {
	if samples < 1 || samples > MaxAudioSamples || (channels != 1 && channels != 2) || bins < 1 || bins > MaxWaveformBins || (tolerance != 0 && tolerance != 1024) {
		return nil, mediaError("invalid bounded waveform shape")
	}
	bins = min(bins, samples)
	w := &Waveform{SampleRate: AudioRate, Samples: samples, Channels: channels, Bins: bins, Min: make([][]int16, channels), Max: make([][]int16, channels)}
	for c := 0; c < channels; c++ {
		w.Min[c] = make([]int16, bins)
		w.Max[c] = make([]int16, bins)
		for b := 0; b < bins; b++ {
			w.Min[c][b] = math.MaxInt16
			w.Max[c][b] = math.MinInt16
		}
	}
	stride := channels * 2
	buf := make([]byte, 64*1024) // divisible by both supported strides
	pos, bin := 0, 0
	end := samples / bins
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := io.ReadFull(r, buf)
		if n%stride != 0 {
			return nil, mediaError("truncated interleaved PCM frame")
		}
		actual := n / stride
		if actual > samples+tolerance-pos {
			return nil, mediaError("decoded audio exceeds its declared sample budget")
		}
		for off := 0; off < n; off += stride {
			// Decoder padding past the admitted presentation span is never
			// shown as timeline audio.
			if pos < samples {
				for pos >= end {
					bin++
					end = int(int64(bin+1) * int64(samples) / int64(bins))
				}
				for c := 0; c < channels; c++ {
					x := int16(binary.LittleEndian.Uint16(buf[off+2*c : off+2*c+2]))
					w.Min[c][bin] = min(w.Min[c][bin], x)
					w.Max[c][bin] = max(w.Max[c][bin], x)
				}
			}
			pos++
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil {
			return nil, mediaError("could not read decoded PCM")
		}
	}
	if pos < 1 || pos < samples-tolerance {
		return nil, mediaError("decoded audio is shorter than its admitted presentation")
	}
	w.DecodedSamples = pos
	// Host admission tolerates at most one AAC encoder frame of discrepancy.
	// Explicitly align any tiny decoded shortfall to zero, never fake peaks.
	if pos < samples {
		for b := bin; b < bins; b++ {
			edge := int(int64(b+1) * int64(samples) / int64(bins))
			if edge <= pos {
				continue
			}
			for c := 0; c < channels; c++ {
				w.Min[c][b] = min(w.Min[c][b], 0)
				w.Max[c][b] = max(w.Max[c][b], 0)
			}
		}
	}
	return w, nil
}
func decodeWaveform(ctx context.Context, t Tools, path string, samples, channels, bins, tolerance int) (*Waveform, error) {
	args := ffbase()
	args = append(args, movInput(path)...)
	args = append(args, "-map", "0:a:0", "-vn", "-sn", "-dn", "-ac", strconv.Itoa(channels), "-ar", strconv.Itoa(AudioRate), "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	var wave *Waveform
	e := toolOutput(ctx, t.FFmpeg, func(r io.Reader) error {
		w, err := readPeaks(ctx, r, samples, channels, bins, tolerance)
		wave = w
		return err
	}, args...)
	if e != nil {
		return nil, e
	}
	return wave, nil
}
