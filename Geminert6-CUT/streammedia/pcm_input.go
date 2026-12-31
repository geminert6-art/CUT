package streammedia

import (
	"bytes"
	"io"
	"os"
)

// Only the PCM input path permits RIFF/WAVE, and only when the selected
// immutable receipt is an ordinary WAV. MOV still uses its explicit local
// demuxer and disabled external data references. No broad auto-probing.
func pcmInput(path string, raw bool) ([]string, bool, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, false, e
	}
	defer f.Close()
	var h [12]byte
	if _, e = io.ReadFull(f, h[:]); e != nil {
		return nil, false, e
	}
	wav := bytes.Equal(h[:4], []byte("RIFF")) && bytes.Equal(h[8:12], []byte("WAVE"))
	if wav {
		return []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", "wav", "-f", "wav", "-i", path}, true, nil
	}
	return localMOVArgs(path, raw), false, nil
}
