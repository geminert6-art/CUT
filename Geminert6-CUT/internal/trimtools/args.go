package trimtools

import "errors"

const Scope = "CUT local Windows 720p30 trim pilot"
const EffectsScope = "CUT local Windows 720p30 effects room"
const LinkedScope = "CUT local Windows 720p30 linked edit room"
const StyledLinkedScope = "CUT local Windows 720p30 styled linked room"

// Fixed grammar: mixed R0 options, duplicate flags, relative paths (further
// checked using Windows-specific path policy) or a host override never work.
func Arguments(args []string) (archive, ff, probe string, err error) {
	if len(args) != 6 || args[0] != "--approved-media-archive" || args[2] != "--ffmpeg" || args[4] != "--ffprobe" || args[1] == "" || args[3] == "" || args[5] == "" {
		return "", "", "", errors.New("select the verified local archive, ffmpeg.exe and ffprobe.exe for the independent Windows trim pilot")
	}
	return args[1], args[3], args[5], nil
}
