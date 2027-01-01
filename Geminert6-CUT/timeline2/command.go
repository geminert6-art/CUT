package timeline2

import (
	"bytes"
	"encoding/json"
	"strings"
)

const MaxCommand = 128 << 10

type Command struct {
	PairedTrim       *PairedPilotTrim `json:"pairedTrim,omitempty"`
	Op               string           `json:"op"`
	TrackID          string           `json:"trackId,omitempty"`
	ClipID           string           `json:"clipId,omitempty"`
	NewID            string           `json:"newId,omitempty"`
	Kind             string           `json:"kind,omitempty"`
	Name             string           `json:"name,omitempty"`
	Enabled          *bool            `json:"enabled,omitempty"`
	Locked           *bool            `json:"locked,omitempty"`
	Duration         *Time            `json:"duration,omitempty"`
	Output           *Output          `json:"output,omitempty"`
	Source           *Source          `json:"source,omitempty"`
	Clip             *Clip            `json:"clip,omitempty"`
	At               *Time            `json:"at,omitempty"`
	Start            *Time            `json:"start,omitempty"`
	End              *Time            `json:"end,omitempty"`
	Speed            *Time            `json:"speed,omitempty"`
	Video            *VideoEdit       `json:"video,omitempty"`
	Audio            *AudioEdit       `json:"audio,omitempty"`
	Motion           *MotionTrack     `json:"motion,omitempty"`
	Ramp             *SpeedRamp       `json:"ramp,omitempty"`
	Transition       *Transition      `json:"transition,omitempty"`
	TransitionID     string           `json:"transitionId,omitempty"`
	Preset           string           `json:"preset,omitempty"`
	SpanFrames       int64            `json:"spanFrames,omitempty"`
	StrengthPermille int              `json:"strengthPermille,omitempty"`
}

var commandFields = map[string]string{"paired-styled-trim-v2": "pairedTrim video", "paired-styled-trim-v1": "pairedTrim video", "paired-pilot-trim-v1": "pairedTrim", "pilot-trim-v1": "trackId clipId start end", "pilot-effects-v1": "trackId clipId start end video", "set-duration": "duration", "set-output": "output", "add-source": "source", "add-track": "trackId kind name", "track-enabled": "trackId enabled", "track-locked": "trackId locked", "rename-track": "trackId name", "insert-clip": "trackId clip", "remove-clip": "clipId", "move-clip": "clipId trackId at", "trim-clip": "clipId start end", "set-speed": "clipId speed", "set-speed-ramp": "clipId ramp", "clear-speed-ramp": "clipId", "set-speed-ramp-preset": "clipId preset strengthPermille", "set-video": "clipId video", "set-motion": "clipId motion", "set-transition": "transition", "remove-transition": "transitionId", "clear-motion": "clipId", "set-motion-preset": "clipId preset spanFrames strengthPermille", "set-audio": "clipId audio", "clip-enabled": "clipId enabled", "split-clip": "clipId newId at"}

func (c Command) Bytes() ([]byte, error) {
	raw, e := json.Marshal(c)
	if e != nil || len(raw) > MaxCommand {
		return nil, bad("command bound")
	}
	o, e := parseObject(raw)
	if e != nil {
		return nil, e
	}
	fields, ok := commandFields[c.Op]
	if !ok {
		return nil, bad("unknown command")
	}
	ks := strings.Fields(fields)
	if len(o) != 1+len(ks) {
		return nil, bad("command fields")
	}
	for _, k := range ks {
		if v, ok := o[k]; !ok || v == nil {
			return nil, bad("missing command member")
		}
	}
	for _, id := range []string{c.TrackID, c.ClipID, c.NewID, c.TransitionID} {
		if id != "" && !uuid.MatchString(id) {
			return nil, bad("command identity")
		}
	}
	if c.Name != "" && !validLabel(c.Name) {
		return nil, bad("command label")
	}
	if c.PairedTrim != nil {
		if e := c.PairedTrim.Validate(); e != nil {
			return nil, e
		}
	}
	if c.Source != nil && c.Source.Still != nil {
		if !uuid.MatchString(c.Source.AssetID) {
			return nil, bad("invalid still asset identity")
		}
		if _, err := c.Source.VisualDescriptor(); err != nil {
			return nil, err
		}
	}
	if c.Transition != nil {
		if err := validateTransition(*c.Transition); err != nil {
			return nil, err
		}
	}
	if c.Op == "set-speed-ramp-preset" && (!validSpeedPreset(c.Preset) || !inRange(c.StrengthPermille, 1, 1000)) {
		return nil, bad("invalid speed-ramp preset request")
	}
	if c.Ramp != nil {
		if _, err := validateRampKeys(c.Ramp); err != nil {
			return nil, err
		}
	}
	if c.Clip != nil && c.Clip.Ramp != nil {
		if _, err := validateRampKeys(c.Clip.Ramp); err != nil {
			return nil, err
		}
	}
	if c.Op == "set-motion-preset" {
		if !validMotionPreset(c.Preset) || c.SpanFrames < 2 || c.SpanFrames > MaxFrames || !inRange(c.StrengthPermille, 1, 1000) {
			return nil, bad("invalid motion preset request")
		}
	}
	if c.Motion != nil {
		n := NeutralVideoEdit()
		n.Motion = c.Motion
		if err := n.validateMotionValues(); err != nil {
			return nil, err
		}
	}
	if c.Video != nil {
		if e := c.Video.validateStatic(); e != nil {
			return nil, e
		}
	}
	if c.Clip != nil && c.Clip.Video != nil {
		if e := c.Clip.Video.validateStatic(); e != nil {
			return nil, e
		}
	}
	if c.Audio != nil {
		if e := c.Audio.validateEffects(); e != nil {
			return nil, e
		}
	}
	if c.Clip != nil && c.Clip.Audio != nil {
		if e := c.Clip.Audio.validateEffects(); e != nil {
			return nil, e
		}
	}
	return canonical(o)
}
func ParseCommand(b []byte) (Command, error) {
	var c Command
	if len(b) > MaxCommand {
		return c, bad("command bound")
	}
	o, e := parseObject(b)
	if e != nil {
		return c, e
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if e = dec.Decode(&c); e != nil {
		return Command{}, e
	}
	actual, e := c.Bytes()
	if e != nil {
		return Command{}, e
	}
	input, e := canonical(o)
	if e != nil || !bytes.Equal(actual, input) {
		return Command{}, bad("noncanonical command members")
	}
	return c, nil
}
func (c Command) edit() (Edit, error) {
	if _, e := c.Bytes(); e != nil {
		return nil, e
	}
	switch c.Op {
	case "set-duration":
		return SetDuration(*c.Duration), nil
	case "set-output":
		return SetOutput(*c.Output), nil
	case "add-source":
		return AddSource(*c.Source), nil
	case "add-track":
		return AddTrack(c.TrackID, c.Kind, c.Name), nil
	case "track-enabled":
		return TrackEnabled(c.TrackID, *c.Enabled), nil
	case "track-locked":
		return TrackLocked(c.TrackID, *c.Locked), nil
	case "rename-track":
		return RenameTrack(c.TrackID, c.Name), nil
	case "insert-clip":
		return InsertClip(c.TrackID, *c.Clip), nil
	case "remove-clip":
		return RemoveClip(c.ClipID), nil
	case "move-clip":
		return MoveClip(c.ClipID, c.TrackID, *c.At), nil
	case "paired-styled-trim-v2":
		return SetOptionalStyledLinkedTrim(*c.PairedTrim, *c.Video), nil
	case "paired-styled-trim-v1":
		return SetStyledLinkedTrim(*c.PairedTrim, *c.Video), nil
	case "paired-pilot-trim-v1":
		return SetPairedPilotTrim(*c.PairedTrim), nil
	case "pilot-trim-v1":
		return setPilotTrim(c.TrackID, c.ClipID, *c.Start, *c.End), nil
	case "pilot-effects-v1":
		return setPilotEffects(c.TrackID, c.ClipID, *c.Start, *c.End, *c.Video), nil
	case "trim-clip":
		return TrimClip(c.ClipID, *c.Start, *c.End), nil
	case "set-audio":
		return SetAudio(c.ClipID, *c.Audio), nil
	case "set-transition":
		return SetTransition(*c.Transition), nil
	case "remove-transition":
		return RemoveTransition(c.TransitionID), nil
	case "set-motion":
		return SetMotion(c.ClipID, *c.Motion), nil
	case "clear-motion":
		return ClearMotion(c.ClipID), nil
	case "set-motion-preset":
		return SetMotionPreset(c.ClipID, c.Preset, c.SpanFrames, c.StrengthPermille), nil
	case "set-video":
		return SetVideo(c.ClipID, *c.Video), nil
	case "set-speed":
		return SetSpeed(c.ClipID, *c.Speed), nil
	case "set-speed-ramp":
		return SetSpeedRamp(c.ClipID, *c.Ramp), nil
	case "clear-speed-ramp":
		return ClearSpeedRamp(c.ClipID), nil
	case "set-speed-ramp-preset":
		return SetSpeedRampPreset(c.ClipID, c.Preset, c.StrengthPermille), nil
	case "clip-enabled":
		return SetClipEnabled(c.ClipID, *c.Enabled), nil
	case "split-clip":
		return SplitClip(c.ClipID, c.NewID, *c.At), nil
	}
	return nil, bad("unknown command")
}
