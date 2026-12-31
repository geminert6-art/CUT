//go:build go1.25 && ((linux && !android) || (android && (amd64 || arm64)))

package timeline2

func captionDisk(path string, create bool) (journalStore, error) { return newDiskJournal(path, create) }
