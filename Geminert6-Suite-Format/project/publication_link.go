//go:build !android

package project

import "path/filepath"

// Keep the existing no-clobber hard-link contract on supported desktop OSes.
func (s *stage) publishNew(name string) error {
	return s.parent.Link(filepath.Join(s.name, stageLeaf), name)
}

func (s *stage) matchesPublished() bool { return s.matches() }

// Retain the existing non-Android publication/durability behavior.
func (s *stage) syncPublished() error { return nil }
