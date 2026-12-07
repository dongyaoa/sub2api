package service

import "encoding/json"

type videoRequestDigests struct {
	current string
	legacy  string
}

func (h videoRequestDigests) matches(stored string) bool {
	return stored == h.current || (h.legacy != "" && stored == h.legacy)
}

func videoRequestHashes(model string, payload []byte) videoRequestDigests {
	raw := seedancePayloadHash(model, payload)
	if model != "seedance-2.5-flash" {
		return videoRequestDigests{current: raw}
	}
	var fields map[string]json.RawMessage
	var media []yyVideoMedia
	if json.Unmarshal(payload, &fields) != nil || json.Unmarshal(fields["media_inputs"], &media) != nil ||
		!isYYStandaloneFlashAudio(model, media) {
		return videoRequestDigests{current: raw}
	}
	// The old parser inserted text_to_video when operation was absent. Only
	// historical fingerprints can match that spelling. Newly created tasks
	// keep automatic and explicit mode distinct on idempotent replay.
	legacy := raw
	if _, present := fields["operation"]; !present {
		fields["operation"] = json.RawMessage(`"text_to_video"`)
		oldPayload, err := json.Marshal(fields)
		if err == nil {
			legacy = seedancePayloadHash(model, oldPayload)
		}
	}
	return videoRequestDigests{current: seedancePayloadHash("flash-audio-v2:"+model, payload), legacy: legacy}
}
