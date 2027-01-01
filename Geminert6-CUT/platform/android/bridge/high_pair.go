package cutnative

// A deliberately separate, private, experimental V2 A/V source + selection
// broker. Nothing in the ordinary editor or the video-only pilot consults this
// store. Only trusted native code may submit a full decode/lineage proof; the
// broker itself never certifies a media codec. The raw source is stored once.
import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"syscall"

	"github.com/geminert6-art/cut/timeline"
	"github.com/geminert6-art/cut/timeline2"
)

const pairMaxFrames int64 = 96
const pairMaxBytes int64 = 96 << 20
const pairSr = 48000
const pairPerFrame int64 = 1600
const pairMarker = "cut.android.v2-pair-qualification.1"

var pairStoreLock sync.Mutex // native store is in one application process

type HighPairStore struct{ root string }
type HighPairStage struct {
	s    *HighPairStore
	id   string
	dead bool
}
type HighPairProject struct {
	s  *HighPairStore
	id string
}

type pairRecord struct {
	ID, VideoAsset, AudioAsset, VideoTrack, AudioTrack, VideoClip, AudioClip string
	OriginalSHA, VideoSHA, PcmSHA                                            string
	OriginalBytes, VideoBytes, PcmBytes, Frames                              int64
}
type pairSelection struct {
	Revision, SourceRevision, OriginalSHA, VideoSHA, PcmSHA, Nonce string
	First, End                                                     int64
}
type pairView struct {
	ID             string `json:"id"`
	Revision       string `json:"revision"`
	SourceRevision string `json:"sourceRevision"`
	OriginalSHA    string `json:"originalSha"`
	VideoSHA       string `json:"videoSha"`
	PcmSHA         string `json:"pcmSha"`
	Frames         int64  `json:"frames"`
	First          int64  `json:"first"`
	End            int64  `json:"end"`
	FirstSample    int64  `json:"firstSample"`
	EndSample      int64  `json:"endSample"`
	OutputFrames   int64  `json:"outputFrames"`
	OutputSamples  int64  `json:"outputSamples"`
}

func OpenHighPairStore(dir string) (*HighPairStore, error) {
	pairStoreLock.Lock()
	defer pairStoreLock.Unlock()
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || filepath.Dir(dir) == dir {
		return nil, bad
	}
	if e := ensureDir(dir); e != nil {
		return nil, e
	}
	if resolved, e := filepath.EvalSymlinks(dir); e != nil || resolved != dir {
		return nil, bad
	}
	var marker string
	if e := readJSON(filepath.Join(dir, "format.json"), 128, &marker); os.IsNotExist(e) {
		list, e := os.ReadDir(dir)
		if e != nil || len(list) != 0 {
			return nil, bad
		}
		if e = writeJSON(filepath.Join(dir, "format.json"), pairMarker); e != nil {
			return nil, e
		}
	} else if e != nil || marker != pairMarker {
		return nil, bad
	}
	for _, n := range []string{"stage", "projects"} {
		if e := ensureDir(filepath.Join(dir, n)); e != nil {
			return nil, e
		}
	}
	return &HighPairStore{dir}, nil
}
func (s *HighPairStore) MakeStage() (*HighPairStage, error) {
	pairStoreLock.Lock()
	defer pairStoreLock.Unlock()
	area := filepath.Join(s.root, "stage")
	if e := privateDir(area); e != nil {
		return nil, e
	}
	entries, e := os.ReadDir(area)
	if e != nil || len(entries) >= 4 {
		return nil, errors.New("Private paired staging is full")
	}
	id, e := timeline.NewID()
	if e != nil {
		return nil, e
	}
	dir := filepath.Join(area, id)
	if e = os.Mkdir(dir, 0700); e != nil {
		return nil, e
	}
	for _, n := range []string{"original.mp4", "video.mp4", "audio.pcm"} {
		f, e := os.OpenFile(filepath.Join(dir, n), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e == nil {
			e = f.Close()
		}
		if e != nil {
			_ = os.RemoveAll(dir)
			return nil, e
		}
	}
	return &HighPairStage{s: s, id: id}, nil
}
func (x *HighPairStage) dir() string { return filepath.Join(x.s.root, "stage", x.id) }
func (x *HighPairStage) entry(n string) (string, error) {
	pairStoreLock.Lock()
	defer pairStoreLock.Unlock()
	if x.dead || !idPattern.MatchString(x.id) || privateDir(x.dir()) != nil {
		return "", bad
	}
	return filepath.Join(x.dir(), n), nil
}
func (x *HighPairStage) OriginalPath() (string, error) { return x.entry("original.mp4") }
func (x *HighPairStage) VideoPath() (string, error)    { return x.entry("video.mp4") }
func (x *HighPairStage) PcmPath() (string, error)      { return x.entry("audio.pcm") }
func (x *HighPairStage) Discard() error {
	pairStoreLock.Lock()
	defer pairStoreLock.Unlock()
	if x.dead {
		return nil
	}
	if !idPattern.MatchString(x.id) || privateDir(filepath.Dir(x.dir())) != nil || privateDir(x.dir()) != nil {
		return bad
	}
	if e := os.RemoveAll(x.dir()); e != nil {
		return e
	}
	x.dead = true
	return syncDirectory(filepath.Dir(x.dir()))
}
func pairOwned(p string, max int64) (os.FileInfo, error) {
	info, e := os.Lstat(p)
	if e != nil {
		return nil, e
	}
	ns, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() < 1 || info.Size() > max || ns.Nlink != 1 || uint32(os.Geteuid()) != ns.Uid {
		return nil, bad
	}
	return info, nil
}
func pairDigest(dir, leaf, expected string, max int64) (int64, error) {
	if !digestPattern.MatchString(expected) || privateDir(dir) != nil {
		return 0, bad
	}
	p := filepath.Join(dir, leaf)
	before, e := pairOwned(p, max)
	if e != nil {
		return 0, e
	}
	actual, n, e := hashed(p, max)
	if e != nil || actual != expected {
		return 0, bad
	}
	after, e := pairOwned(p, max)
	if e != nil || !os.SameFile(before, after) || n != before.Size() || n != after.Size() || before.ModTime() != after.ModTime() {
		return 0, bad
	}
	return n, nil
}

// Derive independent opaque asset IDs from BOTH logical roles and the same
// project salt. Thus no mutable receipt can substitute different digests while
// continuing to match the full-source document in the immutable journal.
func (r pairRecord) asset(role string) string {
	h := sha256.New()
	fmt.Fprintf(h, "cut.android.v2.paired-source.v1/%s/%s/%s/%d/%s/%d/%s/%d/%d", role, r.ID, r.OriginalSHA, r.OriginalBytes, r.VideoSHA, r.VideoBytes, r.PcmSHA, r.PcmBytes, r.Frames)
	return pairID(h.Sum(nil))
}

func pairID(digest []byte) string {
	b := append([]byte{}, digest[:16]...)
	b[6] = (b[6] & 0x0f) | 0x80
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// A caller holding the old revision cannot unknowingly receive a different
// selection after corruption or a valid-looking in-place receipt rewrite.
// A nonce also distinguishes switching away from and back to the same cut.
func (s pairSelection) id(project string) string {
	h := sha256.New()
	fmt.Fprintf(h, "cut.android.v2.paired-selection.v1/%s/%s/%s/%s/%s/%s/%d/%d", project, s.SourceRevision, s.OriginalSHA, s.VideoSHA, s.PcmSHA, s.Nonce, s.First, s.End)
	return pairID(h.Sum(nil))
}

func (r pairRecord) valid() bool {
	ids := map[string]bool{}
	for _, id := range []string{r.ID, r.VideoAsset, r.AudioAsset, r.VideoTrack, r.AudioTrack, r.VideoClip, r.AudioClip} {
		if ids[id] || !idPattern.MatchString(id) {
			return false
		}
		ids[id] = true
	}
	return r.Frames >= 1 && r.Frames <= pairMaxFrames && r.OriginalBytes >= 1 && r.OriginalBytes <= pairMaxBytes && r.VideoBytes >= 1 && r.VideoBytes <= pairMaxBytes && r.PcmBytes == r.Frames*pairPerFrame*4 && digestPattern.MatchString(r.OriginalSHA) && digestPattern.MatchString(r.VideoSHA) && digestPattern.MatchString(r.PcmSHA) && r.OriginalSHA != r.VideoSHA && r.VideoAsset == r.asset("video") && r.AudioAsset == r.asset("audio")
}
func (r pairRecord) verify(dir string) error {
	if !r.valid() {
		return bad
	}
	for _, m := range []struct {
		leaf, sha string
		n         int64
	}{{"original.mp4", r.OriginalSHA, r.OriginalBytes}, {"video.mp4", r.VideoSHA, r.VideoBytes}, {"audio.pcm", r.PcmSHA, r.PcmBytes}} {
		n, e := pairDigest(dir, m.leaf, m.sha, m.n)
		if e != nil || n != m.n {
			return bad
		}
	}
	return nil
}
func (r pairRecord) document(first, end int64) (timeline2.Document, error) {
	if !r.valid() || first < 0 || end <= first || end > r.Frames {
		return timeline2.Document{}, bad
	}
	a, _ := timeline.NewTime(first, 30)
	b, _ := timeline.NewTime(end, 30)
	length, _ := timeline.NewTime(end-first, 30)
	zero, _ := timeline.NewTime(0, 1)
	one, _ := timeline.NewTime(1, 1)
	rate, _ := timeline.NewTime(30, 1)
	tick, _ := timeline.NewTime(1, 30)
	pair := []timeline2.Source{{AssetID: r.VideoAsset, Video: &timeline2.Video{Codec: "h264", Width: 1280, Height: 720, Color: "bt709", BitDepth: 8, PixelAspect: one, TimeBase: tick, DurationTicks: r.Frames, FrameCount: r.Frames, Timing: "cfr", FrameRate: &rate}}, {AssetID: r.AudioAsset, Audio: &timeline2.Audio{Codec: "pcm_s16le", Channels: 2, SampleRate: 48000, StartOffset: zero, DurationSamples: r.Frames * pairPerFrame}}}
	d := timeline2.Document{SchemaMajor: 2, Profile: timeline2.Profile, Output: timeline2.Output{Width: 1280, Height: 720, FrameRate: rate, SampleRate: pairSr, Color: "bt709", BitDepth: 8}, Duration: length, Sources: []timeline2.Source{}, Tracks: []timeline2.Track{{ID: r.VideoTrack, Kind: "video", Name: "Video", Enabled: true, Clips: []timeline2.Clip{}}, {ID: r.AudioTrack, Kind: "audio", Name: "Embedded stereo", Enabled: true, Clips: []timeline2.Clip{}}}, Transitions: []timeline2.Transition{}}
	if e := timeline2.AddAVSources(pair)(&d); e != nil {
		return timeline2.Document{}, e
	}
	e := timeline2.InsertAVPair(timeline2.AVPairInsert{VideoTrackID: r.VideoTrack, AudioTrackID: r.AudioTrack, VideoClipID: r.VideoClip, AudioClipID: r.AudioClip, VideoAssetID: r.VideoAsset, AudioAssetID: r.AudioAsset, At: zero, Start: a, End: b})(&d)
	return d, e
}

// Commit takes only the separate, complete native paired proof. Caller has
// verified full track list, compressed-video lineage and native decodes; no
// one-sided receipt or project is visible until the directory rename.
func (x *HighPairStage) Commit(frames, samples int64, originalSHA, videoSHA, pcmSHA string) (*HighPairProject, error) {
	pairStoreLock.Lock()
	defer pairStoreLock.Unlock()
	if x.dead || !idPattern.MatchString(x.id) || frames < 1 || frames > pairMaxFrames || samples != frames*pairPerFrame {
		return nil, bad
	}
	area := filepath.Join(x.s.root, "projects")
	if privateDir(area) != nil || privateDir(filepath.Dir(x.dir())) != nil {
		return nil, bad
	}
	entries, e := os.ReadDir(area)
	if e != nil || len(entries) >= 24 {
		return nil, bad
	}
	r := pairRecord{ID: x.id, Frames: frames, OriginalSHA: originalSHA, VideoSHA: videoSHA, PcmSHA: pcmSHA}
	for _, id := range []*string{&r.VideoTrack, &r.AudioTrack, &r.VideoClip, &r.AudioClip} {
		*id, e = timeline.NewID()
		if e != nil {
			return nil, e
		}
	}
	r.OriginalBytes, e = pairDigest(x.dir(), "original.mp4", originalSHA, pairMaxBytes)
	if e != nil {
		return nil, e
	}
	r.VideoBytes, e = pairDigest(x.dir(), "video.mp4", videoSHA, pairMaxBytes)
	if e != nil {
		return nil, e
	}
	r.PcmBytes, e = pairDigest(x.dir(), "audio.pcm", pcmSHA, samples*4)
	if e != nil || r.PcmBytes != samples*4 {
		return nil, bad
	}
	r.VideoAsset, r.AudioAsset = r.asset("video"), r.asset("audio")
	d, e := r.document(0, frames)
	if e != nil {
		return nil, e
	}
	j, e := timeline2.InitJournal(context.Background(), filepath.Join(x.dir(), "source-journal"), r.ID, r.ID, d)
	if e != nil {
		return nil, e
	}
	if e = j.Close(); e != nil {
		return nil, e
	}
	if e = writeJSON(filepath.Join(x.dir(), "source.json"), r); e != nil {
		return nil, e
	}
	if e = r.verify(x.dir()); e != nil {
		return nil, e
	}
	dest := filepath.Join(area, r.ID)
	if _, e = os.Lstat(dest); !os.IsNotExist(e) {
		return nil, bad
	}
	if e = os.Rename(x.dir(), dest); e != nil {
		return nil, e
	}
	x.dead = true
	if e = syncDirectory(area); e != nil {
		return nil, e
	}
	if e = syncDirectory(filepath.Dir(x.dir())); e != nil {
		return nil, e
	}
	return &HighPairProject{x.s, r.ID}, nil
}
func (s *HighPairStore) Open(id string) (*HighPairProject, error) {
	pairStoreLock.Lock()
	defer pairStoreLock.Unlock()
	if !idPattern.MatchString(id) {
		return nil, bad
	}
	p := &HighPairProject{s, id}
	_, _, e := p.state()
	if e != nil {
		return nil, e
	}
	return p, nil
}
func (p *HighPairProject) dir() string { return filepath.Join(p.s.root, "projects", p.id) }
func (p *HighPairProject) state() (pairRecord, pairView, error) {
	var r pairRecord
	var v pairView
	if !idPattern.MatchString(p.id) || privateDir(filepath.Dir(p.dir())) != nil || privateDir(p.dir()) != nil {
		return r, v, bad
	}
	if e := readJSON(filepath.Join(p.dir(), "source.json"), 4096, &r); e != nil || r.ID != p.id || !r.valid() {
		return r, v, bad
	}
	j, e := timeline2.OpenJournal(context.Background(), filepath.Join(p.dir(), "source-journal"))
	if e != nil {
		return r, v, e
	}
	defer j.Close()
	h, e := j.Head()
	if e != nil || h.ProjectID != r.ID || h.WorkspaceID != r.ID {
		return r, v, bad
	}
	d, e := j.Document()
	if e != nil {
		return r, v, e
	}
	original, e := r.document(0, r.Frames)
	if e != nil || !reflect.DeepEqual(original, d) {
		return r, v, bad
	}
	first, end, rev := int64(0), r.Frames, h.RevisionID
	var sel pairSelection
	if e = readJSON(filepath.Join(p.dir(), "selection.json"), 4096, &sel); e == nil {
		if !idPattern.MatchString(sel.Nonce) || sel.Revision != sel.id(r.ID) || sel.SourceRevision != rev || sel.OriginalSHA != r.OriginalSHA || sel.VideoSHA != r.VideoSHA || sel.PcmSHA != r.PcmSHA {
			return r, v, bad
		}
		first, end, rev = sel.First, sel.End, sel.Revision
	} else if !os.IsNotExist(e) {
		return r, v, e
	}
	chosen, e := r.document(first, end)
	if e != nil {
		return r, v, e
	}
	plan, e := chosen.DirectCutPlan()
	if e != nil || len(plan.Visuals) != 1 || len(plan.Audio) != 1 {
		return r, v, bad
	}
	a, b := plan.Visuals[0], plan.Audio[0]
	if a.SourceFirstFrame != first || a.SourceEndFrame != end || a.OutputFirstFrame != 0 || a.OutputEndFrame != end-first || b.SourceStartSample != first*pairPerFrame || b.SourceEndSample != end*pairPerFrame || b.OutputStartSample != 0 || b.OutputEndSample != plan.Samples || plan.Samples != (end-first)*pairPerFrame {
		return r, v, bad
	}
	return r, pairView{r.ID, rev, h.RevisionID, r.OriginalSHA, r.VideoSHA, r.PcmSHA, r.Frames, first, end, b.SourceStartSample, b.SourceEndSample, plan.Frames, plan.Samples}, nil
}
func (p *HighPairProject) State() (string, error) {
	pairStoreLock.Lock()
	defer pairStoreLock.Unlock()
	_, v, e := p.state()
	if e != nil {
		return "", e
	}
	return encode(v)
}
func (p *HighPairProject) Trim(expected string, first, end int64) (string, error) {
	pairStoreLock.Lock()
	defer pairStoreLock.Unlock()
	r, v, e := p.state()
	if e != nil || v.Revision != expected {
		return "", bad
	}
	if _, e = r.document(first, end); e != nil {
		return "", e
	}
	if e = r.verify(p.dir()); e != nil {
		return "", e
	}
	if v.First == first && v.End == end {
		return encode(v)
	}
	nonce, e := timeline.NewID()
	if e != nil {
		return "", e
	}
	sel := pairSelection{SourceRevision: v.SourceRevision, OriginalSHA: r.OriginalSHA, VideoSHA: r.VideoSHA, PcmSHA: r.PcmSHA, First: first, End: end, Nonce: nonce}
	sel.Revision = sel.id(r.ID)
	temp := filepath.Join(p.dir(), "selection-"+nonce+".tmp")
	defer os.Remove(temp)
	if e = writeJSON(temp, sel); e != nil {
		return "", e
	}
	if e = os.Rename(temp, filepath.Join(p.dir(), "selection.json")); e != nil {
		return "", e
	}
	if e = syncDirectory(p.dir()); e != nil {
		return "", e
	}
	_, v, e = p.state()
	if e != nil {
		return "", e
	}
	return encode(v)
}

// Files returns generated own-private paths only after checking the exact
// current revision and rehashing all three mutually bound files. Not portable.
func (p *HighPairProject) Files(expected string) (string, error) {
	pairStoreLock.Lock()
	defer pairStoreLock.Unlock()
	r, v, e := p.state()
	if e != nil || v.Revision != expected {
		return "", bad
	}
	if e = r.verify(p.dir()); e != nil {
		return "", e
	}
	return encode(struct{ Original, Video, PCM string }{filepath.Join(p.dir(), "original.mp4"), filepath.Join(p.dir(), "video.mp4"), filepath.Join(p.dir(), "audio.pcm")})
}
