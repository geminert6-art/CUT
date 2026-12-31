//go:build linux && !android && go1.25

package timeline2

func (s *diskJournal) publishStage(stage, dest string) error { return s.root.Link(stage, dest) }
