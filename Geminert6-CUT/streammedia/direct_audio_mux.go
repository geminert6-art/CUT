package streammedia

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
)

func muxDirectPCM(ctx context.Context, t DirectTools, videoPath, pcmPath, outputPath string, fps, maxOutputBytes int64) error {
	if ctx == nil || !QualifiedDirectAVRate(fps) || maxOutputBytes < 1 || !filepath.IsAbs(videoPath) || !filepath.IsAbs(pcmPath) || !filepath.IsAbs(outputPath) {
		return audioFail("unsupported direct A/V profile")
	}
	a := append(directBase(), localMOVArgs(videoPath, false)...)
	a = append(a, "-protocol_whitelist", "file,pipe", "-format_whitelist", "s16le", "-f", "s16le", "-ar", "48000", "-ac", "2", "-i", pcmPath, "-map", "0:v:0", "-map", "1:a:0", "-sn", "-dn", "-c:v", "copy", "-c:a", "aac", "-profile:a", "aac_low", "-b:a", "192k", "-ar", "48000", "-ac", "2", "-movie_timescale", "240000", "-video_track_timescale", fmt.Sprint(fps*1000), "-use_editlist", "1", "-map_metadata", "-1", "-map_chapters", "-1", "-movflags", "+faststart", "-fs", fmt.Sprint(maxOutputBytes), "-f", "mp4", outputPath)
	return directRun(ctx, t.FFmpeg, io.Discard, a)
}
