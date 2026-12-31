package stylev2

import (
	"encoding/json"
	"errors"
	"sort"

	"github.com/geminert6-art/cut/timeline"
)

func fieldsOf(b []byte) (map[string]json.RawMessage, error) {
	if _, err := strictTree(b); err != nil {
		return nil, err
	}
	var o map[string]json.RawMessage
	if e := json.Unmarshal(b, &o); e != nil || o == nil {
		return nil, errors.New("caption edit object required")
	}
	return o, nil
}
func readSingle(c json.RawMessage, d timeline.Time) (Cue, error) {
	wrap, e := json.Marshal(struct {
		Version int               `json:"version"`
		Cues    []json.RawMessage `json:"cues"`
	}{2, []json.RawMessage{c}})
	if e != nil {
		return Cue{}, e
	}
	t, e := Decode(wrap, d)
	if e != nil {
		return Cue{}, e
	}
	return t.Cues[0], nil
}

// EditCue edits one stable cue ID. Add takes a complete cue; change takes
// one or more of text/start/end/style. If style is supplied it must be complete.
// Unspecified fields, including all effects, are preserved byte-for-byte after
// canonicalization. Sorting after a timing change never removes another cue.
func EditCue(t Track, d timeline.Time, op, id string, payload json.RawMessage) ([]byte, error) {
	if err := t.Validate(d); err != nil {
		return nil, err
	}
	if !cueID.MatchString(id) {
		return nil, errors.New("valid cue id required")
	}
	idx := -1
	for i, c := range t.Cues {
		if c.ID == id {
			idx = i
			break
		}
	}
	out := Track{Version: 2, Cues: append([]Cue{}, t.Cues...)}
	switch op {
	case "add":
		if idx >= 0 {
			return nil, errors.New("cue id already exists")
		}
		c, e := readSingle(payload, d)
		if e != nil {
			return nil, e
		}
		if c.ID != id {
			return nil, errors.New("new cue id differs")
		}
		out.Cues = append(out.Cues, c)
	case "change":
		if idx < 0 {
			return nil, errors.New("cue id not found")
		}
		patch, e := fieldsOf(payload)
		if e != nil || len(patch) == 0 {
			return nil, errors.New("nonempty exact caption patch required")
		}
		original, e := json.Marshal(out.Cues[idx])
		if e != nil {
			return nil, e
		}
		var merged map[string]json.RawMessage
		if e = json.Unmarshal(original, &merged); e != nil {
			return nil, e
		}
		for k, v := range patch {
			switch k {
			case "text", "start", "end", "style":
				merged[k] = v
			default:
				return nil, errors.New("unsupported caption edit member")
			}
		}
		data, e := json.Marshal(merged)
		if e != nil {
			return nil, e
		}
		out.Cues[idx], e = readSingle(data, d)
		if e != nil {
			return nil, e
		}
	case "delete":
		if idx < 0 || len(payload) != 0 {
			return nil, errors.New("known cue id and no payload required")
		}
		out.Cues = append(out.Cues[:idx], out.Cues[idx+1:]...)
	default:
		return nil, errors.New("unsupported caption edit")
	}
	sort.SliceStable(out.Cues, func(i, j int) bool { return out.Cues[i].Start.Cmp(out.Cues[j].Start) < 0 })
	return out.CanonicalBytes(d)
}
