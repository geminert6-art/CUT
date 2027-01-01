package trimtools

import "errors"

var ErrMedia = errors.New("approved trim tool verification failed")
var ErrWindows = errors.New("native x64 Windows required")

func Problem(e error) string {
	if errors.Is(e, ErrMedia) {
		return "media"
	}
	if errors.Is(e, ErrWindows) {
		return "platform"
	}
	return "startup"
}
func Message(code string) string {
	switch code {
	case "media":
		return "CUT did not run the selected tools. Choose the original Gyan 7.1.1 full-build ZIP and its matching ffmpeg.exe/ffprobe.exe from a private, clean extracted bin folder."
	case "platform":
		return "This pilot requires native x64 Windows. The ordinary CUT launcher is unchanged."
	case "startup":
		return "CUT could not open its private trim room. Quit any other trim window first. The pilot requires a private LocalAppData on fixed NTFS; do not change existing folders or delete projects."
	default:
		return "The local trim host did not return a valid startup result."
	}
}
