package trimtools

import "errors"

var ErrMedia = errors.New("approved trim tool verification failed")
var ErrWindows = errors.New("native x64 Windows required")
var ErrStandardUser = errors.New("non-elevated standard Windows user required")

func Problem(e error) string {
	if errors.Is(e, ErrStandardUser) {
		return "standard-user"
	}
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

// Preserve the old trim wording and add truthful room-specific actionable
// startup errors without reflecting local paths or confidential tool data.
func MessageFor(scope, code string) string {
	if scope == StyledLinkedScope {
		switch code {
		case "standard-user":
			return "Open Styled Linked Room as a non-elevated standard Windows user. Do not change account security."
		case "media":
			return "Choose the original verified Gyan 7.1.1 archive and matching local ffmpeg.exe/ffprobe.exe."
		case "platform":
			return "Styled Linked Room requires native Windows x64. Ordinary CUT is unchanged."
		default:
			return "Could not open the separate private Styled Linked Room. Quit another room first; private fixed NTFS LocalAppData required."
		}
	}
	if scope == LinkedScope {
		switch code {
		case "standard-user":
			return "Open Linked Edit Room as a non-elevated standard Windows user. Do not change account security or existing folders."
		case "media":
			return "Linked Edit Room did not run the selected tools. Choose the original verified Gyan 7.1.1 archive and its matching local ffmpeg.exe/ffprobe.exe."
		case "platform":
			return "Linked Edit Room requires native Windows x64. Ordinary CUT is unchanged."
		case "startup":
			return "Could not open the separate private Linked Edit Room. Quit another Linked Edit Room window first. A private fixed NTFS LocalAppData is required."
		default:
			return "No verified local Linked Edit Room startup result."
		}
	}
	if scope != EffectsScope {
		return Message(code)
	}
	switch code {
	case "standard-user":
		return "Open Effects Room as a non-elevated standard Windows user. Do not change account security or existing folders."
	case "media":
		return "Effects Room did not run the selected tools. Choose the original verified Gyan 7.1.1 archive and its matching local ffmpeg.exe/ffprobe.exe."
	case "platform":
		return "Effects Room requires native Windows x64. Ordinary CUT is unchanged."
	case "startup":
		return "Could not open the separate private Effects Room. Quit another Effects Room window first. A private fixed NTFS LocalAppData is required."
	default:
		return "No verified local Effects Room startup result."
	}
}
