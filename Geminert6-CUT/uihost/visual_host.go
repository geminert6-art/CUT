package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/geminert6-art/cut/visuals"
)

const visualCacheEntries = 8
const visualCacheBytes = 16 << 20

type visualEntry struct {
	metadata, jpeg []byte
	used           uint64
}
type visualFlight struct {
	done  chan struct{}
	entry *visualEntry
	err   error
}
type visualCache struct {
	mu      sync.Mutex
	entries map[string]*visualEntry
	flights map[string]*visualFlight
	seq     uint64
	bytes   int
	slots   chan struct{}
}

func newVisualCache() *visualCache {
	return &visualCache{entries: map[string]*visualEntry{}, flights: map[string]*visualFlight{}, slots: make(chan struct{}, 2)}
}
func (c *visualCache) get(ctx context.Context, key string, a *assetRecord, t mediaTools) (*visualEntry, error) {
	c.mu.Lock()
	if v := c.entries[key]; v != nil {
		c.seq++
		v.used = c.seq
		c.mu.Unlock()
		return v, nil
	}
	if f := c.flights[key]; f != nil {
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-f.done:
			return f.entry, f.err
		}
	}
	f := &visualFlight{done: make(chan struct{})}
	c.flights[key] = f
	c.mu.Unlock()
	var entry *visualEntry
	var err error
	select {
	case <-ctx.Done():
		err = ctx.Err()
	case c.slots <- struct{}{}:
		result, e := visuals.Generate(ctx, visuals.Tools{FFmpeg: t.FFmpeg, FFprobe: t.FFprobe}, visuals.Request{Path: a.originalPath(), SHA256: a.Receipt.SHA256})
		<-c.slots
		err = e
		if e == nil {
			b, e := json.Marshal(result)
			if e != nil || len(b) == 0 || len(result.JPEG) == 0 || len(b)+len(result.JPEG) > visualCacheBytes {
				err = errors.New("visual result exceeds private cache budget")
			} else {
				entry = &visualEntry{metadata: b, jpeg: result.JPEG}
			}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.flights, key)
	if entry != nil && err == nil {
		c.seq++
		entry.used = c.seq
		for len(c.entries) >= visualCacheEntries || c.bytes+len(entry.metadata)+len(entry.jpeg) > visualCacheBytes {
			oldest := ""
			var tick uint64
			for k, v := range c.entries {
				if oldest == "" || v.used < tick {
					oldest, tick = k, v.used
				}
			}
			if oldest == "" {
				break
			}
			v := c.entries[oldest]
			c.bytes -= len(v.metadata) + len(v.jpeg)
			delete(c.entries, oldest)
		}
		c.entries[key] = entry
		c.bytes += len(entry.metadata) + len(entry.jpeg)
	}
	f.entry, f.err = entry, err
	close(f.done)
	return entry, err
}
func (h *host) visualAssetLocked(id string) (*project, *assetRecord, bool) {
	if !assetID.MatchString(id) {
		return nil, nil, false
	}
	p := h.Project
	d, e := p.document()
	if e != nil {
		return nil, nil, false
	}
	a := p.Records[id]
	for _, s := range d.Sources {
		if s.AssetID == id && a.matches(s) && s.Video != nil {
			return p, a, true
		}
	}
	return nil, nil, false
}
func (h *host) serveVisual(w http.ResponseWriter, r *http.Request) {
	sprite := strings.HasPrefix(r.URL.Path, "/media/") && strings.HasSuffix(r.URL.Path, "/sprite")
	id := strings.TrimPrefix(r.URL.Path, "/api/visuals/")
	if sprite {
		id = strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/media/"), "/sprite")
	}
	h.mu.Lock()
	p, a, ok := h.visualAssetLocked(id)
	if !ok || h.Visuals == nil || h.Tools.FFmpeg == "" || h.stopping {
		h.mu.Unlock()
		fail(w, 404, "Source visual unavailable")
		return
	}
	if h.visualJobs >= 16 {
		h.mu.Unlock()
		fail(w, 429, "Visual work busy; retry the selected source later")
		return
	}
	h.visualJobs++
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.visualJobs--; h.mu.Unlock() }()
	// A cached sprite or waveform is never permission to read a changed file.
	// Recheck actual SHA against the private receipt on each authorized GET.
	if f, _, e := a.verifiedOpen(false); e != nil {
		fail(w, 409, "Source changed; reopen and verify media")
		return
	} else {
		f.Close()
	}
	sha, i, e := hashFile(a.originalPath(), maxUpload)
	if e != nil || sha != a.Receipt.SHA256 || i.Size() != a.Receipt.Bytes {
		fail(w, 409, "Source changed; reopen and verify media")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	key := p.Meta.slot() + "/" + id + "/" + sha
	entry, e := h.Visuals.get(ctx, key, a, h.Tools)
	if e != nil || entry == nil {
		fail(w, 400, "Source visual generation failed or was cancelled")
		return
	}
	h.mu.Lock()
	current, record, ok := h.visualAssetLocked(id)
	still := ok && current == p && record == a && !h.stopping
	h.mu.Unlock()
	if !still {
		fail(w, 409, "Source selection changed")
		return
	}
	if f, _, e := a.verifiedOpen(false); e != nil {
		fail(w, 409, "Source changed; reopen and verify media")
		return
	} else {
		f.Close()
	}
	if ctx.Err() != nil {
		fail(w, 400, "Source visual request cancelled")
		return
	}
	if sprite {
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeContent(w, r, "sprite.jpg", time.Time{}, bytes.NewReader(entry.jpeg))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	http.ServeContent(w, r, "visual.json", time.Time{}, bytes.NewReader(entry.metadata))
}
