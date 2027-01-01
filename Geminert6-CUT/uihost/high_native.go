package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/geminert6-art/cut/timeline2"
)

// Optional internal native storage capability. The ordinary production
// constructor does not enable it on Windows; there is no CLI flag or
// environment variable to request it.
type nativeHighCollection interface {
	Check() error
	Close()
	ProjectIDs(limit int) ([]string, error)
	Project(id string) (nativeHighProject, error)
	CreateProject(id string, metadata []byte) (nativeHighProject, error)
}

type nativeHighProject interface {
	Check() error
	ReadMeta() ([]byte, error)
	LoadRecord(context.Context, timeline2.Source) (*highRecord, error)
	Usage() (int64, error)
	BeginImport(asset string, total int64) (nativeHighUpload, highUploadWriter, error)
}

type highUploadWriter interface {
	io.Writer
	Sync() error
	Close() error
}

type nativeHighUpload interface {
	SealOriginal(context.Context) (digest string, info os.FileInfo, locked *os.File, path string, err error)
	Commit(context.Context, []byte) error
	Abort() error
}

// This separate lane never creates a generic DirectResult or pathname export.
// All methods except serve are called by the host with its workspace lock held.
type nativeHighDirectHost interface {
	profile(*highWorkspace, timeline2.Document, highCaptionSummary) (string, error)
	start(*highWorkspace, http.ResponseWriter, string, timeline2.Document, highCaptionPin)
	current(*highWorkspace) *highExportView
	serve(*highWorkspace, http.ResponseWriter, *http.Request)
	close()
}

// Internal effects qualification host only; ordinary native/trim hosts do
// not satisfy this interface. No route exposes arbitrary file access.
type nativeHighLUTHost interface {
	importLUT(*highWorkspace, http.ResponseWriter, *http.Request)
	validateLUTEdit(*highWorkspace, timeline2.Command) error
}

// Only the separately marked authenticated paired fixture host implements
// this extra editor capability; ordinary/trim/effects hosts do not.
type nativeHighPairedHost interface {
	pairedImportAllowed(*highWorkspace, string, int64) bool
	pairedTrim(*highWorkspace, http.ResponseWriter, *http.Request, map[string]json.RawMessage)
}

// Strict nested typed edit request: object rejects duplicate keys and num
// rejects fractional, null, aliased or out-of-range integer encodings.
func parsePairedTrim(raw []byte) (timeline2.PairedPilotTrim, error) {
	var p timeline2.PairedPilotTrim
	m, e := object(raw)
	if e != nil || !fields(m, "assetId", "videoTrackId", "audioTrackId", "videoClipId", "audioClipId", "groupId", "firstFrame", "endFrameExclusive") {
		return p, errors.New("exact paired trim keys required")
	}
	if _, e = num(m["firstFrame"]); e != nil {
		return p, e
	}
	if _, e = num(m["endFrameExclusive"]); e != nil {
		return p, e
	}
	if e = strictStruct(raw, &p); e != nil {
		return p, e
	}
	if e = p.Validate(); e != nil {
		return p, e
	}
	return p, nil
}
