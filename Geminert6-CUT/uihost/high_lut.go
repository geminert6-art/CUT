package main

import (
	"errors"
	"github.com/geminert6-art/cut/colorlut"
	"github.com/geminert6-art/cut/timeline2"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const maxProjectLUTs = 16
const maxProjectLUTBytes int64 = 64 << 20

func parseHighLUT(format string, bits int, b []byte) (*colorlut.LUT, error) {
	if format == "cube" && bits == 0 {
		return colorlut.Parse(format, b)
	}
	if format == "3dl" {
		return colorlut.Parse3DL(b, bits)
	}
	return nil, errors.New("unsupported LUT format")
}
func lutDir(p *highProject) string { return filepath.Join(p.Dir, "luts") }
func lutPath(p *highProject, ref timeline2.LUTEdit) string {
	return filepath.Join(lutDir(p), ref.TransformSHA256+".lut")
}
func highLUTRef(l *colorlut.LUT) timeline2.LUTEdit {
	i := l.Info()
	return timeline2.LUTEdit{SourceSHA256: i.SHA256, TransformSHA256: i.TransformSHA256, Format: i.Format, OutputBits: i.OutputBits, IntensityPermille: 1000}
}
func readHighLUT(p *highProject, ref timeline2.LUTEdit) (*colorlut.LUT, error) {
	if !ref.Valid() {
		return nil, errors.New("invalid LUT receipt")
	}
	if e := ordinaryDir(lutDir(p)); e != nil {
		return nil, e
	}
	b, e := readFileBounded(lutPath(p, ref), colorlut.MaxBytes)
	if e != nil {
		return nil, e
	}
	l, e := parseHighLUT(ref.Format, ref.OutputBits, b)
	if e != nil {
		return nil, e
	}
	if e = l.Verify(ref.SourceSHA256, ref.TransformSHA256); e != nil {
		return nil, e
	}
	return l, nil
}

// Render always parses the exact retained original and interpretation. No user
// path, browser-supplied table, external lookup or executable LUT expression.
func highRenderLUTs(p *highProject, d timeline2.Document) map[string]*colorlut.LUT {
	plan, e := d.Plan()
	if e != nil {
		return nil
	}
	out := map[string]*colorlut.LUT{}
	for _, v := range plan.Visuals {
		ref := v.VideoEdit().LUT
		if ref == nil {
			continue
		}
		if old := out[ref.TransformSHA256]; old != nil {
			continue
		}
		if len(out) >= maxProjectLUTs {
			return nil
		}
		l, e := readHighLUT(p, *ref)
		if e != nil {
			return nil
		}
		out[ref.TransformSHA256] = l
	}
	return out
}
func (h *highWorkspace) importLUT(w http.ResponseWriter, r *http.Request) {
	if h.active == nil || h.highBusy() {
		fail(w, 409, "Current idle saved project required")
		return
	}
	head, e := h.active.J.Head()
	if e != nil || r.Header.Get("X-CUT-Workspace") != head.WorkspaceID || r.Header.Get("X-CUT-Revision") != head.RevisionID {
		fail(w, 409, "Current saved revision required")
		return
	}
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		fail(w, 400, "Raw bounded LUT bytes required")
		return
	}
	format := r.Header.Get("X-CUT-LUT-Format")
	bits, e := strconv.Atoi(r.Header.Get("X-CUT-LUT-Bits"))
	if e != nil || bits < 0 || bits > 16 {
		fail(w, 400, "Invalid output bit depth")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, colorlut.MaxBytes)
	defer r.Body.Close()
	b, e := io.ReadAll(r.Body)
	if e != nil {
		fail(w, 400, "LUT exceeds 16 MiB")
		return
	}
	l, e := parseHighLUT(format, bits, b)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	ref := highLUTRef(l)
	if !ref.Valid() {
		fail(w, 400, "Unsupported LUT interpretation")
		return
	}
	p := h.active
	dir := lutDir(p)
	if e = os.Mkdir(dir, 0700); e == nil {
		e = syncDir(p.Dir)
	} else if os.IsExist(e) {
		e = nil
	}
	if e != nil || ordinaryDir(dir) != nil {
		fail(w, 409, "Private LUT storage unavailable")
		return
	}
	dest := lutPath(p, ref)
	if _, e = os.Lstat(dest); e == nil {
		if _, e = readHighLUT(p, ref); e != nil {
			fail(w, 409, "Existing LUT receipt differs")
			return
		}
		jsonBody(w, 200, ref)
		return
	} else if !os.IsNotExist(e) {
		fail(w, 409, "LUT storage unavailable")
		return
	}
	entries, e := os.ReadDir(dir)
	if e != nil || len(entries) >= maxProjectLUTs {
		fail(w, 409, "Project LUT limit reached")
		return
	}
	var total int64
	for _, ent := range entries {
		info, e := ent.Info()
		if e != nil || !info.Mode().IsRegular() || !strings.HasSuffix(ent.Name(), ".lut") || !hexDigest.MatchString(strings.TrimSuffix(ent.Name(), ".lut")) || info.Size() > colorlut.MaxBytes {
			fail(w, 409, "Unrecognized private LUT entry")
			return
		}
		total += info.Size()
	}
	free, e := highFree(dir)
	if e != nil || total+int64(len(b)) > maxProjectLUTBytes || int64(len(b)) > free-highReserveFloor {
		fail(w, 409, "Project LUT storage budget reached")
		return
	}
	if r.Context().Err() != nil {
		fail(w, 409, "LUT selection cancelled")
		return
	}
	if e = writeNew(dest, b); e != nil || syncDir(dir) != nil {
		fail(w, 409, "LUT commit unavailable")
		return
	}
	if _, e = readHighLUT(p, ref); e != nil {
		fail(w, 409, "LUT readback differs")
		return
	}
	jsonBody(w, 200, ref)
}
