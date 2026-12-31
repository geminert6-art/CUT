// Package captionbundle provides a revision-bound companion for the existing
// CUT plain caption lane. It never adds unsupported fields to g6.project v1.
package captionbundle

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"regexp"

	"github.com/geminert6-art/cut/captions"
	"github.com/geminert6-art/cut/timeline"
	format "github.com/geminert6-art/suite-format/project"
)

const Format = "g6.cut.caption-companion"
const Major = 1
const MaxCompanionBytes = captions.MaxBytes + captions.MaxCues*32 + 8192
const StateNotSelected = "not-selected"
const StateMissing = "selected-file-missing"
const StateAvailable = "available"
const StateDifferentRevision = "different-revision"
const StateInvalid = "invalid"

var hexDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)
var ErrDifferentRevision = errors.New("caption companion belongs to a different portable project revision")

type Identity struct {
	ProjectID      string `json:"projectId"`
	RevisionID     string `json:"revisionId"`
	LogicalSHA256  string `json:"logicalSha256"`
	TimelineID     string `json:"timelineId"`
	TimelineSHA256 string `json:"timelineSha256"`
	DurationMS     int64  `json:"durationMs"`
}
type Project struct {
	Identity
	Title            string `json:"title"`
	MissingOriginals int    `json:"missingOriginals"`
}
type Source struct {
	Format string `json:"format"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}
type Companion struct {
	Format      string         `json:"format"`
	Major       int            `json:"major"`
	Project     Identity       `json:"project"`
	Source      Source         `json:"source"`
	TrackSHA256 string         `json:"trackSha256"`
	Track       captions.Track `json:"track"`
}
type Status struct {
	Project                    Project `json:"project"`
	State                      string  `json:"captionState"`
	CueCount                   *int    `json:"cueCount,omitempty"`
	TrackSHA256                string  `json:"trackSha256,omitempty"`
	Source                     *Source `json:"source,omitempty"`
	PackageContainsCaptionLane bool    `json:"packageContainsCaptionLane"`
	Message                    string  `json:"message"`
}

func bad(s string) error  { return fmt.Errorf("caption companion: %s", s) }
func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// DurationMS floors the exact output-frame length (not rounded source trim
// totals), so a millisecond cue never extends beyond the movie's actual end.
func DurationMS(doc timeline.Document) (int64, error) {
	if e := doc.Validate(); e != nil {
		return 0, e
	}
	if len(doc.Clips) == 0 {
		return 0, nil
	}
	p, e := doc.Plan()
	if e != nil {
		return 0, e
	}
	duration := new(big.Rat).Quo(new(big.Rat).SetInt64(p.Frames), p.FrameRate.Rat())
	duration.Mul(duration, new(big.Rat).SetInt64(1000))
	ms := new(big.Int).Quo(duration.Num(), duration.Denom())
	if !ms.IsInt64() || ms.Sign() < 0 || ms.Int64() > captions.MaxDurationMS {
		return 0, bad("project duration exceeds caption lane bounds")
	}
	return ms.Int64(), nil
}

type docRef struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	SchemaMajor int    `json:"schemaMajor"`
	SHA256      string `json:"sha256"`
}
type assetRef struct {
	ID string `json:"id"`
}

func file(path string, limit int64) (*os.File, os.FileInfo, error) {
	if path == "" {
		return nil, nil, bad("explicit selected file required")
	}
	before, e := os.Lstat(path)
	if e != nil {
		return nil, nil, e
	}
	if !before.Mode().IsRegular() || before.Size() > limit {
		return nil, nil, bad("select a bounded regular file")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, nil, e
	}
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || !os.SameFile(before, st) || st.Size() != before.Size() {
		f.Close()
		return nil, nil, bad("selected file changed")
	}
	return f, st, nil
}
func bounded(path string, limit int64) ([]byte, error) {
	f, st, e := file(path, limit)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil {
		return nil, e
	}
	if int64(len(b)) != st.Size() {
		return nil, bad("selected file length changed")
	}
	return b, nil
}
func readProject(c context.Context, path string) (Project, error) {
	var out Project
	if e := c.Err(); e != nil {
		return out, e
	}
	f, st, e := file(path, format.MaxPackage)
	if e != nil {
		return out, e
	}
	defer f.Close()
	snapshot, e := format.Open(c, f, st.Size())
	if e != nil {
		return out, e
	}
	cat := snapshot.Catalog()
	var m struct {
		Documents []docRef   `json:"documents"`
		Assets    []assetRef `json:"assets"`
	}
	if e = json.Unmarshal(cat.Manifest, &m); e != nil {
		return out, e
	}
	if len(m.Documents) != 1 || m.Documents[0].Kind != "cut.timeline" || m.Documents[0].SchemaMajor != 1 {
		return out, bad("expected one supported CUT timeline")
	}
	dref := m.Documents[0]
	var raw bytes.Buffer
	if e = snapshot.CopyResource(c, dref.ID, &raw); e != nil {
		return out, e
	}
	doc, e := timeline.Parse(raw.Bytes())
	if e != nil {
		return out, e
	}
	if len(doc.Sources) != len(m.Assets) {
		return out, bad("CUT source catalog differs from declared originals")
	}
	ids := map[string]bool{}
	for _, a := range m.Assets {
		ids[a.ID] = true
	}
	for _, src := range doc.Sources {
		if !ids[src.AssetID] {
			return out, bad("timeline source declaration absent")
		}
	}
	ms, e := DurationMS(doc)
	if e != nil {
		return out, e
	}
	return Project{Identity: Identity{cat.ProjectID, cat.RevisionID, cat.LogicalSHA256, dref.ID, dref.SHA256, ms}, Title: cat.Title, MissingOriginals: cat.Missing}, nil
}
func validFormat(s string) bool { return s == "json" || s == "srt" || s == "vtt" }
func trackFrom(b []byte, kind string, duration int64) (captions.Track, error) {
	if kind == "json" {
		return captions.Decode(b, duration)
	}
	if kind == "srt" || kind == "vtt" {
		return captions.ParseSidecar(b, kind, duration)
	}
	return captions.Track{}, bad("choose JSON, SRT or VTT")
}
func build(project Project, selected []byte, kind string) (Companion, error) {
	if !validFormat(kind) || len(selected) > captions.MaxBytes {
		return Companion{}, bad("selected caption format or size")
	}
	track, e := trackFrom(selected, kind, project.DurationMS)
	if e != nil {
		return Companion{}, e
	}
	canonical, e := track.Encode(project.DurationMS)
	if e != nil {
		return Companion{}, e
	}
	return Companion{Format: Format, Major: Major, Project: project.Identity, Source: Source{kind, int64(len(selected)), sha(selected)}, TrackSHA256: sha(canonical), Track: track}, nil
}

// Bind validates the explicitly selected project and caption source; the
// returned value is inert editable data. It does not write anything itself.
func Bind(c context.Context, selectedProject, kind, selectedCaption string) (Companion, error) {
	p, e := readProject(c, selectedProject)
	if e != nil {
		return Companion{}, e
	}
	b, e := bounded(selectedCaption, captions.MaxBytes)
	if e != nil {
		return Companion{}, e
	}
	if e = c.Err(); e != nil {
		return Companion{}, e
	}
	return build(p, b, kind)
}

// BindTrack is for the editor's already approved plain lane. The user
// explicitly selects the portable project revision to associate with it.
func BindTrack(c context.Context, selectedProject string, track captions.Track) (Companion, error) {
	p, e := readProject(c, selectedProject)
	if e != nil {
		return Companion{}, e
	}
	b, e := track.Encode(p.DurationMS)
	if e != nil {
		return Companion{}, e
	}
	return build(p, b, "json")
}
func (x Companion) Encode() ([]byte, error) {
	if x.Format != Format || x.Major != Major || !validFormat(x.Source.Format) || x.Source.Bytes < 0 || x.Source.Bytes > captions.MaxBytes || !hexDigest.MatchString(x.Source.SHA256) || !hexDigest.MatchString(x.Project.LogicalSHA256) || !hexDigest.MatchString(x.Project.TimelineSHA256) || !hexDigest.MatchString(x.TrackSHA256) {
		return nil, bad("unsupported companion metadata")
	}
	track, e := x.Track.Encode(x.Project.DurationMS)
	if e != nil {
		return nil, e
	}
	if sha(track) != x.TrackSHA256 {
		return nil, bad("caption lane differs from its recorded digest")
	}
	b, e := json.MarshalIndent(x, "", "  ")
	if e != nil {
		return nil, e
	}
	b = append(b, '\n')
	if len(b) > MaxCompanionBytes {
		return nil, bad("companion exceeds bounded size")
	}
	return b, nil
}
func decode(b []byte, p Project) (Companion, error) {
	var x Companion
	if len(b) > MaxCompanionBytes {
		return x, bad("companion too large")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(&x); e != nil {
		return x, e
	}
	if _, e := d.Token(); e != io.EOF {
		return x, bad("trailing JSON")
	}
	encoded, e := x.Encode()
	if e != nil {
		return Companion{}, e
	}
	// The companion writer defines its own exact representation. This keeps
	// metadata and source fingerprint stable through ordinary roundtrips.
	if !bytes.Equal(encoded, b) {
		return Companion{}, bad("not a canonical companion; choose the exported JSON caption lane instead")
	}
	if x.Project != p.Identity {
		return Companion{}, ErrDifferentRevision
	}
	return x, nil
}

// Inspect never searches neighboring files. Without an explicitly selected
// companion it reports captions UNKNOWN, not a known empty caption lane.
func Inspect(c context.Context, selectedProject, selectedCompanion string) (Status, *Companion, error) {
	p, e := readProject(c, selectedProject)
	if e != nil {
		return Status{}, nil, e
	}
	status := Status{Project: p, State: StateNotSelected, Message: "Project v1 contains no caption lane. Select its companion explicitly.", PackageContainsCaptionLane: false}
	if selectedCompanion == "" {
		return status, nil, nil
	}
	b, e := bounded(selectedCompanion, MaxCompanionBytes)
	if errors.Is(e, os.ErrNotExist) {
		status.State = StateMissing
		status.Message = "The selected caption companion is missing; captions are unavailable."
		return status, nil, nil
	}
	if e != nil {
		status.State = StateInvalid
		return status, nil, e
	}
	if e = c.Err(); e != nil {
		return status, nil, e
	}
	x, e := decode(b, p)
	if errors.Is(e, ErrDifferentRevision) {
		status.State = StateDifferentRevision
		status.Message = "The companion does not match this exact project revision."
		return status, nil, e
	}
	if e != nil {
		status.State = StateInvalid
		return status, nil, e
	}
	count := len(x.Track.Cues)
	status.State = StateAvailable
	status.CueCount = &count
	status.TrackSHA256 = x.TrackSHA256
	status.Source = &x.Source
	status.Message = "Matching caption lane available; it is stored separately from the portable project."
	return status, &x, nil
}

// SaveNew creates only a new explicitly selected regular file. The entire
// bounded output is built before the write; previous files are not replaced.
func SaveNew(c context.Context, approvedOutput string, b []byte) error {
	if e := c.Err(); e != nil {
		return e
	}
	if approvedOutput == "" || len(b) > MaxCompanionBytes {
		return bad("new bounded output required")
	}
	f, e := os.OpenFile(approvedOutput, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	n, e := f.Write(b)
	if e == nil && n != len(b) {
		e = io.ErrShortWrite
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	return e
}
func WriteCompanion(c context.Context, approvedOutput string, x Companion) error {
	b, e := x.Encode()
	if e != nil {
		return e
	}
	return SaveNew(c, approvedOutput, b)
}
func Export(c context.Context, selectedProject, selectedCompanion, kind, approvedOutput string) error {
	status, x, e := Inspect(c, selectedProject, selectedCompanion)
	if e != nil {
		return e
	}
	if x == nil || status.State != StateAvailable {
		return bad("select the matching caption companion before export")
	}
	var b []byte
	if kind == "json" {
		b, e = x.Track.Encode(x.Project.DurationMS)
	} else {
		b, e = x.Track.Sidecar(kind, x.Project.DurationMS)
	}
	if e != nil {
		return e
	}
	return SaveNew(c, approvedOutput, b)
}
