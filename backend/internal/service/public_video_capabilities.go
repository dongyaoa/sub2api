package service

// PublicVideoCapabilities describes client input bindings, not the identity
// of the upstream account or the pricing tiers sold by a particular group.
type PublicVideoCapabilities struct {
	RequestFormat string                       `json:"request_format"`
	DurationField string                       `json:"duration_field"`
	Resolutions   []string                     `json:"resolutions"`
	FileUpload    bool                         `json:"file_upload"`
	Inputs        map[string]VideoInputBinding `json:"inputs"`
}

type VideoInputBinding struct {
	Field                      string   `json:"field"`
	Operation                  string   `json:"operation,omitempty"`
	Kind                       string   `json:"kind,omitempty"`
	Role                       string   `json:"role,omitempty"`
	MaxItems                   int      `json:"max_items,omitempty"`
	OmitOperationWhenUsedAlone bool     `json:"omit_operation_when_used_alone,omitempty"`
	VerifiedResolutions        []string `json:"verified_resolutions,omitempty"`
}

func DescribePublicVideoInputs(model string, endpoint OpenAIEndpointCapability) *PublicVideoCapabilities {
	inputs := map[string]VideoInputBinding{"text": {Field: "prompt"}}
	switch endpoint {
	case OpenAIEndpointCapabilityMuseVideo:
		if !IsMuseVideoModel(model) {
			return nil
		}
		inputs["first_frame"] = VideoInputBinding{Field: "image", MaxItems: 1}
		return &PublicVideoCapabilities{RequestFormat: "single_image", DurationField: "duration", Resolutions: []string{"auto", "720p", "1080p"}, Inputs: inputs}
	case OpenAIEndpointCapabilitySeedanceQueue:
		if !IsSeedanceQueueModel(model) {
			return nil
		}
		inputs["reference_image"] = VideoInputBinding{Field: "images[]", MaxItems: 30}
		inputs["reference_video"] = VideoInputBinding{Field: "videos[]", MaxItems: 10}
		inputs["reference_audio"] = VideoInputBinding{Field: "audios[]", MaxItems: 10}
		return &PublicVideoCapabilities{RequestFormat: "reference_arrays", DurationField: "duration", Resolutions: []string{"720p"}, Inputs: inputs}
	case OpenAIEndpointCapabilityYY2OfficialVideo, OpenAIEndpointCapabilityYY2CommonVideo:
		catalog := yyVideoSpecs
		if endpoint == OpenAIEndpointCapabilityYY2CommonVideo {
			catalog = yyCommonVideoSpecs
		}
		spec, ok := catalog[model]
		if !ok {
			return nil
		}
		const mediaURL = "media_inputs[].url"
		inputs["text"] = VideoInputBinding{Field: "prompt", Operation: "text_to_video"}
		inputs["reference_image"] = VideoInputBinding{Field: mediaURL, Operation: "image_to_video", Kind: "image", Role: "reference", MaxItems: spec.maxImages}
		if spec.maxVideos > 0 {
			op := "video_to_video"
			if model == "magi-2" {
				op = "image_to_video"
			}
			inputs["reference_video"] = VideoInputBinding{Field: mediaURL, Operation: op, Kind: "video", Role: "reference", MaxItems: spec.maxVideos}
		}
		if spec.maxAudios > 0 {
			role, op := "audio_reference", "text_to_video"
			if model == "magi-2" {
				role, op = "reference", "image_to_video"
			}
			binding := VideoInputBinding{Field: mediaURL, Operation: op, Kind: "audio", Role: role, MaxItems: spec.maxAudios}
			if endpoint == OpenAIEndpointCapabilityYY2OfficialVideo && model == "seedance-2.5-flash" {
				binding.Operation = ""
				binding.OmitOperationWhenUsedAlone = true
				binding.VerifiedResolutions = []string{"720p"}
			}
			inputs["reference_audio"] = binding
		}
		if endpoint == OpenAIEndpointCapabilityYY2OfficialVideo && model != "minimax-h3" {
			inputs["first_frame"] = VideoInputBinding{Field: mediaURL, Operation: "image_to_video", Kind: "image", Role: "first_frame", MaxItems: 1}
		}
		return &PublicVideoCapabilities{RequestFormat: "video.v1", DurationField: "duration_seconds", Resolutions: spec.resolutions, Inputs: inputs}
	default:
		return nil
	}
}
