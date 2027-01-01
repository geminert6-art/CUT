package streammedia

// Test-only shared combined encode/proof bridge for the portable UI fixture.
// Never a product fallback or Windows NTFS proof. Explicit synthetic input,
// bounded private root, exclusive files and real paired/styled proof.
import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func TestStyledLinkedRoomPortableEncoderBridge(t *testing.T) {
	raw := os.Getenv("CUT_TEST_STYLED_LINKED_BRIDGE")
	if testing.Short() || raw == "" {
		t.Skip("explicit portable styled room fixture")
	}
	if runtime.GOOS != "linux" || len(raw) > 128<<10 {
		t.Fatal("portable fixture boundary")
	}
	var c struct {
		Source, Output, Proof, FFmpeg, FFprobe, SHA256 string
		Document                                       json.RawMessage
		Cube, Caption                                  []byte
	}
	dec := json.NewDecoder(bytes.NewBufferString(raw))
	dec.DisallowUnknownFields()
	if e := dec.Decode(&c); e != nil {
		t.Fatal(e)
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		t.Fatal("trailing config")
	}
	for _, p := range []string{c.Source, c.Output, c.Proof, c.FFmpeg, c.FFprobe} {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			t.Fatal("absolute fixture path required")
		}
	}
	root := filepath.Dir(c.Output)
	i, e := os.Lstat(root)
	if e != nil || !i.IsDir() || i.Mode().Perm()&0077 != 0 || i.Mode()&os.ModeSymlink != 0 || filepath.Dir(c.Proof) != root || c.Output == c.Proof {
		t.Fatal("private fixture output root")
	}
	f, e := os.Open(c.Source)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > nativePairStreamCap {
		t.Fatal("fixture original bound")
	}
	original, e := io.ReadAll(io.LimitReader(f, st.Size()+1))
	if e != nil || int64(len(original)) != st.Size() || pairHash(original) != c.SHA256 {
		t.Fatal("fixture original digest")
	}
	d, e := timeline2.Parse(c.Document)
	if e != nil {
		t.Fatal(e)
	}
	p, e := planNativePairedStyled(d, c.Cube, c.Caption)
	if e != nil {
		t.Fatal(e)
	}
	ctx, stop := context.WithTimeout(context.Background(), 80*time.Second)
	defer stop()
	tools := DirectTools{FFmpeg: c.FFmpeg, FFprobe: c.FFprobe}
	src, _, e := DiscoverProtectedPairedOriginal(ctx, tools, c.Source, p.pair.assetID, bytes.NewReader(original), int64(len(original)))
	if e != nil || !reflect.DeepEqual(src, d.Sources[0]) {
		t.Fatal("fixture original descriptor", e)
	}
	var wav, mp4 bytes.Buffer
	ref, e := p.prepare(ctx, tools, DirectAsset{Path: c.Source, Bytes: int64(len(original)), SHA256: c.SHA256}, bytes.NewReader(original), &cappedWriter{w: &wav, left: 44 + p.pair.plan.Samples*4})
	if e != nil || int64(wav.Len()) != 44+p.pair.plan.Samples*4 {
		t.Fatal("exact selected PCM", e)
	}
	wf, e := os.CreateTemp(root, "selected-fixture-*.wav")
	if e != nil {
		t.Fatal(e)
	}
	defer os.Remove(wf.Name())
	if _, e = wf.Write(wav.Bytes()); e != nil {
		wf.Close()
		t.Fatal(e)
	}
	if e = wf.Close(); e != nil {
		t.Fatal(e)
	}
	if e = ref.encode(ctx, wf.Name(), &cappedWriter{w: &mp4, left: nativePairStreamCap}); e != nil {
		t.Fatal("actual combined encode", e)
	}
	write := func(path string, b []byte) {
		o, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = o.Write(b); e != nil {
			o.Close()
			t.Fatal(e)
		}
		if e = o.Sync(); e != nil {
			o.Close()
			t.Fatal(e)
		}
		if e = o.Close(); e != nil {
			t.Fatal(e)
		}
	}
	ok := false
	defer func() {
		if !ok {
			os.Remove(c.Output)
			os.Remove(c.Proof)
		}
	}()
	write(c.Output, mp4.Bytes())
	proof, e := ref.verify(ctx, c.Output, bytes.NewReader(wav.Bytes()), bytes.NewReader(mp4.Bytes()), int64(mp4.Len()))
	if e != nil || proof.Frames != p.pair.plan.Frames || proof.SelectedPCM.Samples != p.pair.plan.Samples || proof.AACDecode.PresentedSamples != p.pair.plan.Samples || proof.PresentedCaptions.ActiveFrames != proof.PresentedCaptions.VisibleFrames || proof.PresentedCaptions != proof.StoredCaptions {
		t.Fatal("combined full readback proof", e)
	}
	now, e := os.ReadFile(c.Source)
	if e != nil || !bytes.Equal(now, original) {
		t.Fatal("fixture original changed")
	}
	proof.OutputSHA256 = pairHash(mp4.Bytes())
	b, e := json.Marshal(proof)
	if e != nil {
		t.Fatal(e)
	}
	write(c.Proof, b)
	ok = true
	t.Log("actual portable shared graded/visible caption/stereo proof; no native Windows runtime claim")
}
