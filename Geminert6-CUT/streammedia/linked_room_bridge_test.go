package streammedia

// Test-only bridge from the separate portable Linked Room browser fixture
// to the actual shared paired compositor. Ordinary seekable FFmpeg output
// can round the AAC edit duration; do not weaken exact clock admission or
// invent a passing receipt. Exercise the same bounded flatten/proof functions
// as the Windows protected core, but in an explicitly disposable Linux
// fixture. No production route, command or native storage authority is added.
import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/geminert6-art/cut/timeline2"
)

func TestLinkedRoomPortableSharedEncoderBridge(t *testing.T) {
	raw := os.Getenv("CUT_TEST_LINKED_ROOM_BRIDGE")
	if testing.Short() || raw == "" {
		t.Skip("explicit disposable portable browser bridge only")
	}
	if runtime.GOOS != "linux" || len(raw) > 64<<10 {
		t.Fatal("portable fixture bridge boundary")
	}
	var c struct {
		Source, Output, FFmpeg, FFprobe, SHA256 string
		Document                                json.RawMessage
	}
	dec := json.NewDecoder(bytes.NewBufferString(raw))
	dec.DisallowUnknownFields()
	if e := dec.Decode(&c); e != nil {
		t.Fatal(e)
	}
	var extra any
	if e := dec.Decode(&extra); e != io.EOF {
		t.Fatal("fixture config trailing data")
	}
	for _, p := range []string{c.Source, c.Output, c.FFmpeg, c.FFprobe} {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			t.Fatal("explicit fixture path required")
		}
	}
	r, err := os.Lstat(filepath.Dir(c.Output))
	if err != nil || !r.IsDir() || r.Mode().Perm()&0077 != 0 || r.Mode()&os.ModeSymlink != 0 {
		t.Fatal("ordinary private fixture directory required")
	}
	i, e := os.Lstat(c.Source)
	if e != nil || !i.Mode().IsRegular() || i.Size() < 1 || i.Size() > nativePairStreamCap {
		t.Fatal("fixture source bound")
	}
	f, e := os.Open(c.Source)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, i.Size()+1))
	if e != nil || int64(len(data)) != i.Size() || pairHash(data) != c.SHA256 {
		t.Fatal("selected fixture original digest")
	}
	d, e := timeline2.Parse(c.Document)
	if e != nil {
		t.Fatal(e)
	}
	p, e := planNativePair(d)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	tools := DirectTools{FFmpeg: c.FFmpeg, FFprobe: c.FFprobe}
	src, _, e := DiscoverProtectedPairedOriginal(ctx, tools, c.Source, p.assetID, bytes.NewReader(data), int64(len(data)))
	if e != nil || !reflect.DeepEqual(src, d.Sources[0]) {
		t.Fatal("fixture paired original descriptor", e)
	}
	var wav, mp4 bytes.Buffer
	pcm, e := pairPCM(ctx, tools, c.Source, p, &cappedWriter{w: &wav, left: 44 + p.plan.Samples*4})
	if e != nil || int64(wav.Len()) != 44+p.plan.Samples*4 {
		t.Fatal("fixture selected PCM", e)
	}
	if e = pairRender(ctx, tools, c.Source, bytes.NewReader(wav.Bytes()), p, &cappedWriter{w: &mp4, left: nativePairStreamCap}); e != nil {
		t.Fatal("fixture shared paired render", e)
	}
	out, e := os.OpenFile(c.Output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		t.Fatal(e)
	}
	ok := false
	defer func() {
		out.Close()
		if !ok {
			_ = os.Remove(c.Output)
		}
	}()
	if _, e = out.Write(mp4.Bytes()); e != nil {
		t.Fatal(e)
	}
	if e = out.Sync(); e != nil {
		t.Fatal(e)
	}
	if e = out.Close(); e != nil {
		t.Fatal(e)
	}
	proof, e := pairRenderProof(ctx, tools, c.Source, c.Output, p, bytes.NewReader(wav.Bytes()), pcm, bytes.NewReader(mp4.Bytes()), int64(mp4.Len()))
	if e != nil || proof.Frames != p.plan.Frames || proof.AACDecode.PresentedSamples != p.plan.Samples || proof.SelectedPCM.Samples != p.plan.Samples {
		t.Fatal("fixture paired full output proof", e)
	}
	copied, e := os.ReadFile(c.Source)
	if e != nil || !bytes.Equal(copied, data) {
		t.Fatal("fixture original changed")
	}
	ok = true
	t.Log("actual shared portable paired mux/PCM/RGB clock proofs passed; not Windows native protected storage/runtime")
}
