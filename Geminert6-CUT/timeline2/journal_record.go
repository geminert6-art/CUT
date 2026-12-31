package timeline2

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
)

const JournalFormat = "cut.timeline.journal.2"
const MaxJournalRevisions = 2048
const MaxJournalBytes int64 = 192 << 20
const CheckpointDepth = 31
const MaxJournalRecord = MaxDocument + MaxCommand + 4096

var digestRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

func jhash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

type journalRecord struct {
	Format         string          `json:"format"`
	ProjectID      string          `json:"projectId"`
	WorkspaceID    string          `json:"workspaceId"`
	RevisionID     string          `json:"revisionId"`
	Sequence       int             `json:"sequence"`
	ParentRevision string          `json:"parentRevision"`
	PreviousSHA256 string          `json:"previousSha256"`
	DocumentSHA256 string          `json:"documentSha256"`
	Action         string          `json:"action"`
	Command        json.RawMessage `json:"command,omitempty"`
	Timeline       json.RawMessage `json:"timeline,omitempty"`
	Target         int             `json:"targetSequence,omitempty"`
}

func (r journalRecord) bytes() ([]byte, error) {
	if r.Format != JournalFormat || !uuid.MatchString(r.ProjectID) || !uuid.MatchString(r.WorkspaceID) || !uuid.MatchString(r.RevisionID) || r.Sequence < 1 || r.Sequence > MaxJournalRevisions || !digestRE.MatchString(r.DocumentSHA256) {
		return nil, bad("journal identity")
	}
	if r.Sequence == 1 {
		if r.Action != "init" || r.ParentRevision != "" || r.PreviousSHA256 != "" || len(r.Timeline) == 0 || len(r.Command) != 0 || r.Target != 0 {
			return nil, bad("invalid genesis")
		}
	} else {
		if !uuid.MatchString(r.ParentRevision) || !digestRE.MatchString(r.PreviousSHA256) {
			return nil, bad("invalid chain fields")
		}
		switch r.Action {
		case "edit":
			if len(r.Command) == 0 || r.Target != 0 {
				return nil, bad("edit fields")
			}
		case "undo", "redo":
			if r.Target < 1 || r.Target >= r.Sequence || len(r.Command) != 0 || len(r.Timeline) != 0 {
				return nil, bad("history fields")
			}
		default:
			return nil, bad("unknown action")
		}
	}
	if len(r.Timeline) > 0 {
		d, e := Parse(r.Timeline)
		if e != nil {
			return nil, e
		}
		r.Timeline, e = d.Bytes()
		if e != nil || jhash(r.Timeline) != r.DocumentSHA256 {
			return nil, bad("checkpoint digest")
		}
	}
	if len(r.Command) > 0 {
		c, e := ParseCommand(r.Command)
		if e != nil {
			return nil, e
		}
		r.Command, e = c.Bytes()
		if e != nil {
			return nil, e
		}
	}
	raw, e := json.Marshal(r)
	if e != nil || len(raw) > MaxJournalRecord {
		return nil, bad("record bound")
	}
	o, e := parseObjectLimits(raw, MaxJournalRecord, 165000)
	if e != nil {
		return nil, e
	}
	return canonical(o)
}
func parseJournalRecord(b []byte) (journalRecord, error) {
	var r journalRecord
	if len(b) > MaxJournalRecord {
		return r, bad("record bound")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if e := dec.Decode(&r); e != nil {
		return r, e
	}
	out, e := r.bytes()
	if e != nil {
		return r, e
	}
	if !bytes.Equal(b, out) {
		return journalRecord{}, bad("noncanonical journal bytes")
	}
	return r, nil
}
