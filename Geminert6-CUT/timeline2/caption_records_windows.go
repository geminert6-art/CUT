//go:build windows && (amd64 || arm64) && go1.25

package timeline2

func captionDisk(path string, create bool) (journalStore, error) { return newWinJournal(path, create) }
