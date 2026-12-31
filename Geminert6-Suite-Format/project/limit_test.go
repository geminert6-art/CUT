package project

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"hash/crc32"
	"io"
	"os"
	"testing"
)

type sparse struct {
	prefix, end []byte
	zero        int64
}

func (s sparse) ReadAt(b []byte, off int64) (int, error) {
	size := int64(len(s.prefix)+len(s.end)) + s.zero
	if off < 0 || off >= size {
		return 0, io.EOF
	}
	n := 0
	for len(b) > 0 && off < size {
		var read int
		if off < int64(len(s.prefix)) {
			read = copy(b, s.prefix[off:])
		} else if off < int64(len(s.prefix))+s.zero {
			run := int64(len(s.prefix)) + s.zero - off
			read = len(b)
			if int64(read) > run {
				read = int(run)
			}
			clear(b[:read])
		} else {
			read = copy(b, s.end[off-int64(len(s.prefix))-s.zero:])
		}
		n += read
		off += int64(read)
		b = b[read:]
	}
	if len(b) > 0 {
		return n, io.EOF
	}
	return n, nil
}
func TestExactPackageStreamLimits(t *testing.T) {
	if os.Getenv("G6_LARGE_TEST") != "1" {
		t.Skip("opt-in streamed file boundary checks")
	}
	sizes := []int64{256 << 20, MaxPackage}
	if os.Getenv("G6_ONLY_256") == "1" {
		sizes = sizes[:1]
	}
	if os.Getenv("G6_ONLY_MAX") == "1" {
		sizes = []int64{MaxPackage}
	}
	for _, target := range sizes {
		raw, _ := contents(t, fixture(t, "embedded"))
		m, _ := decode(raw, MaxManifest)
		m["documents"] = []any{}
		asset := m["assets"].([]any)[0].(map[string]any)
		payload := target - 1024
		for i := 0; i < 3; i++ {
			asset["bytes"] = payload
			p, e := parseManifest(canonical(m))
			if e != nil {
				t.Fatal(e)
			}
			over := int64(98 + 2*76 + 2*(len("project.json")+len(mediaName(s(asset, "sha256")))) + len(p.data))
			payload = target - over
		}
		h, crc := sha256.New(), crc32.NewIEEE()
		zeros := make([]byte, 64<<10)
		remaining := payload
		for remaining > 0 {
			n := int64(len(zeros))
			if n > remaining {
				n = remaining
			}
			h.Write(zeros[:n])
			crc.Write(zeros[:n])
			remaining -= n
		}
		hash := hex.EncodeToString(h.Sum(nil))
		asset["sha256"] = hash
		asset["bytes"] = payload
		p, e := parseManifest(canonical(m))
		if e != nil {
			t.Fatal(e)
		}
		media := member{name: mediaName(hash), size: payload, crc: crc.Sum32()}
		first := local(media)
		meta := member{name: "project.json", size: int64(len(p.data)), crc: crc32.ChecksumIEEE(p.data), offset: int64(len(first)) + payload}
		end := append(local(meta), p.data...)
		co := int64(len(first)+len(end)) + payload
		directory := append(cent(media), cent(meta)...)
		end = append(end, directory...)
		end = append(end, zipEnd(co, int64(len(directory)), 2)...)
		r := sparse{first, end, payload}
		actual := int64(len(first)+len(end)) + payload
		if actual != target {
			t.Fatal(actual, target)
		}
		cat, e := Verify(ctx, r, actual)
		if e != nil || cat.Assets != 1 || cat.PackageBytes != target {
			t.Fatal(cat, e)
		}
		if bytes.Equal(first, end) {
			t.Fatal("fixture layout")
		}
		t.Logf("verified %d exact input bytes; %d synthetic media bytes", actual, payload)
	}
}
