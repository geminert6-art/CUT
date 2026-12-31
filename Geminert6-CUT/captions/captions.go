// Package captions implements a plain-text, single-lane caption track and
// portable SRT/WebVTT sidecars. It does not change the frozen video timeline.
package captions

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxBytes = 1 << 20
const MaxCues = 4000
const MaxCueText = 500
const MaxDurationMS = 7200000

type Cue struct {
	StartMS int64  `json:"startMs"`
	EndMS   int64  `json:"endMs"`
	Text    string `json:"text"`
}
type Track struct {
	Version int   `json:"version"`
	Cues    []Cue `json:"cues"`
}

func Empty() Track { return Track{1, []Cue{}} }
func validText(s string) bool {
	if !utf8.ValidString(s) || len(s) > MaxCueText || strings.TrimSpace(s) == "" || strings.Contains(s, "\r") || strings.Contains(s, "\n\n") || strings.Contains(s, "-->") {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return false
		}
	}
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) == "" {
			return false
		}
	}
	return len(strings.Split(s, "\n")) <= 4
}
func (t Track) Validate(durationMS int64) error {
	return t.validateWithin(durationMS, MaxDurationMS)
}
func (t Track) validateWithin(durationMS, maxDuration int64) error {
	if t.Version != 1 || t.Cues == nil || len(t.Cues) > MaxCues || durationMS < 0 || durationMS > maxDuration {
		return errors.New("invalid caption track or project duration")
	}
	end := int64(0)
	size := 0
	for i, c := range t.Cues {
		if c.StartMS < end || c.EndMS <= c.StartMS || c.EndMS > durationMS || !validText(c.Text) {
			return fmt.Errorf("caption %d overlaps, is outside the project, or contains unsupported text", i+1)
		}
		size += len(c.Text)
		if size > MaxBytes/2 {
			return errors.New("caption text limit")
		}
		end = c.EndMS
	}
	return nil
}
func (t Track) Encode(durationMS int64) ([]byte, error) {
	if e := t.Validate(durationMS); e != nil {
		return nil, e
	}
	b, e := json.MarshalIndent(t, "", "  ")
	if e == nil && len(b) > MaxBytes {
		return nil, errors.New("encoded caption document exceeds portable limit")
	}
	return b, e
}
func Decode(b []byte, durationMS int64) (Track, error) {
	var t Track
	if len(b) > MaxBytes {
		return t, errors.New("caption document too large")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(&t); e != nil {
		return Track{}, e
	}
	var extra any
	if e := d.Decode(&extra); e != io.EOF {
		return Track{}, errors.New("unexpected extra caption content")
	}
	if e := t.Validate(durationMS); e != nil {
		return Track{}, e
	}
	return t, nil
}

// Replace is transactional; the approved single caption lane is sorted and
// nonoverlapping. The host persists the returned Track and handles undo.
func (t Track) Replace(index int, c Cue, durationMS int64) (Track, error) {
	if index < 0 || index >= len(t.Cues) {
		return t, errors.New("caption not found")
	}
	n := Track{t.Version, append([]Cue{}, t.Cues...)}
	n.Cues[index] = c
	if e := n.Validate(durationMS); e != nil {
		return t, e
	}
	return n, nil
}
func (t Track) Insert(c Cue, durationMS int64) (Track, error) {
	n := Track{t.Version, make([]Cue, 0, len(t.Cues)+1)}
	inserted := false
	for _, old := range t.Cues {
		if !inserted && old.StartMS >= c.StartMS {
			n.Cues = append(n.Cues, c)
			inserted = true
		}
		n.Cues = append(n.Cues, old)
	}
	if !inserted {
		n.Cues = append(n.Cues, c)
	}
	if e := n.Validate(durationMS); e != nil {
		return t, e
	}
	return n, nil
}
func (t Track) Remove(index int, durationMS int64) (Track, error) {
	if index < 0 || index >= len(t.Cues) {
		return t, errors.New("caption not found")
	}
	n := Track{t.Version, append(append([]Cue{}, t.Cues[:index]...), t.Cues[index+1:]...)}
	if e := n.Validate(durationMS); e != nil {
		return t, e
	}
	return n, nil
}

// At uses half-open time intervals. A cue ending at a cut no longer displays.
func (t Track) At(ms int64) (Cue, bool) {
	lo, hi := 0, len(t.Cues)
	for lo < hi {
		m := (lo + hi) / 2
		if t.Cues[m].EndMS <= ms {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo < len(t.Cues) && t.Cues[lo].StartMS <= ms && ms < t.Cues[lo].EndMS {
		return t.Cues[lo], true
	}
	return Cue{}, false
}

var srtStamp = regexp.MustCompile(`^(\d{2}):(\d{2}):(\d{2}),(\d{3})$`)
var vttStamp = regexp.MustCompile(`^(?:(\d{2}):)?(\d{2}):(\d{2})\.(\d{3})$`)

func timestamp(s string, vtt bool) (int64, error) {
	rx := srtStamp
	if vtt {
		rx = vttStamp
	}
	m := rx.FindStringSubmatch(s)
	if m == nil {
		return 0, errors.New("unsupported caption timestamp")
	}
	var n [4]int64
	for i := 0; i < 4; i++ {
		if m[i+1] == "" {
			continue
		}
		q, e := strconv.ParseInt(m[i+1], 10, 64)
		if e != nil {
			return 0, e
		}
		n[i] = q
	}
	if n[1] >= 60 || n[2] >= 60 {
		return 0, errors.New("invalid caption time component")
	}
	return n[0]*3600000 + n[1]*60000 + n[2]*1000 + n[3], nil
}
func stamp(ms int64, vtt bool) string {
	sep := ","
	if vtt {
		sep = "."
	}
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", ms/3600000, ms/60000%60, ms/1000%60, sep, ms%1000)
}
func splitBlocks(s string) [][]string {
	var blocks [][]string
	var current []string
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) == "" {
			if len(current) > 0 {
				blocks = append(blocks, current)
				current = nil
			}
			continue
		}
		current = append(current, line)
	}
	if len(current) > 0 {
		blocks = append(blocks, current)
	}
	return blocks
}

// ParseSidecar accepts plain basic subtitles. Styling/regions and timing
// settings need separate user-visible support and are rejected, not dropped.
func ParseSidecar(b []byte, format string, durationMS int64) (Track, error) {
	return parseSidecar(b, format, durationMS, MaxDurationMS, false)
}

// ParseHighPlainSidecar reads the same bounded plain subset over a four-hour
// timeline. Unlike the R0 importer, it refuses markup and arbitrary WebVTT
// region/cue identifiers rather than treating them as styled content.
func ParseHighPlainSidecar(b []byte, format string, durationMS int64) (Track, error) {
	return parseSidecar(b, format, durationMS, 4*60*60*1000, true)
}
func parseSidecar(b []byte, format string, durationMS, maxDuration int64, high bool) (Track, error) {
	t := Empty()
	if len(b) > MaxBytes || !utf8.Valid(b) {
		return Track{}, errors.New("invalid or oversized caption file")
	}
	vtt := format == "vtt"
	if !vtt && format != "srt" {
		return Track{}, errors.New("select SRT or WebVTT")
	}
	s := strings.TrimPrefix(string(b), "\ufeff")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if strings.Contains(s, "\r") {
		return Track{}, errors.New("unsupported line endings")
	}
	if vtt {
		lines := strings.SplitN(s, "\n", 2)
		if len(lines) != 2 || strings.TrimSpace(lines[0]) != "WEBVTT" {
			return Track{}, errors.New("unsupported WebVTT header")
		}
		s = lines[1]
	}
	for _, block := range splitBlocks(s) {
		if len(t.Cues) >= MaxCues {
			return Track{}, errors.New("too many captions")
		}
		i := 0
		if !strings.Contains(block[0], " --> ") {
			if !vtt {
				if _, e := strconv.Atoi(block[0]); e != nil {
					return Track{}, errors.New("invalid SRT cue number")
				}
			} else if high && block[0] != strconv.Itoa(len(t.Cues)+1) {
				return Track{}, errors.New("named WebVTT cues, annotations and style blocks are not supported")
			} else if block[0] == "STYLE" || block[0] == "REGION" || strings.HasPrefix(block[0], "NOTE") {
				return Track{}, errors.New("styled/annotated WebVTT is unsupported")
			}
			i++
		}
		if i >= len(block)-1 {
			return Track{}, errors.New("caption has no text")
		}
		parts := strings.Split(block[i], " --> ")
		if len(parts) != 2 {
			return Track{}, errors.New("invalid caption timeline")
		}
		start, e := timestamp(parts[0], vtt)
		if e != nil {
			return Track{}, e
		}
		end, e := timestamp(parts[1], vtt)
		if e != nil {
			return Track{}, e
		}
		text := strings.Join(block[i+1:], "\n")
		if high && !vtt && (strings.ContainsAny(text, "<>") || strings.Contains(text, `{\`)) {
			return Track{}, errors.New("styled SRT is unsupported; plain text required")
		}
		if vtt {
			if strings.ContainsAny(text, "<>") {
				return Track{}, errors.New("styled WebVTT is unsupported; plain text required")
			}
			text = html.UnescapeString(text)
		}
		t.Cues = append(t.Cues, Cue{start, end, text})
	}
	if e := t.validateWithin(durationMS, maxDuration); e != nil {
		return Track{}, e
	}
	return t, nil
}
func (t Track) Sidecar(format string, durationMS int64) ([]byte, error) {
	return t.makeSidecar(format, durationMS, MaxDurationMS)
}

// HighPlainSidecar shares the R0 portable text/size limits; duration is four hours.
func (t Track) HighPlainSidecar(format string, durationMS int64) ([]byte, error) {
	return t.makeSidecar(format, durationMS, 4*60*60*1000)
}
func (t Track) makeSidecar(format string, durationMS, maxDuration int64) ([]byte, error) {
	if e := t.validateWithin(durationMS, maxDuration); e != nil {
		return nil, e
	}
	vtt := format == "vtt"
	if !vtt && format != "srt" {
		return nil, errors.New("select SRT or WebVTT")
	}
	var b strings.Builder
	if vtt {
		b.WriteString("WEBVTT\n\n")
	}
	for i, c := range t.Cues {
		if !vtt {
			fmt.Fprintf(&b, "%d\n", i+1)
		}
		fmt.Fprintf(&b, "%s --> %s\n", stamp(c.StartMS, vtt), stamp(c.EndMS, vtt))
		x := c.Text
		if vtt {
			x = html.EscapeString(x)
		} else if strings.ContainsAny(x, "<>") {
			return nil, errors.New("SRT cannot portably preserve angle-bracket text; use WebVTT")
		}
		b.WriteString(x)
		b.WriteString("\n\n")
	}
	if b.Len() > MaxBytes {
		return nil, errors.New("caption file exceeds portable limit")
	}
	return []byte(b.String()), nil
}
