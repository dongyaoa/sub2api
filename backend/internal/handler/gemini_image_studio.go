package handler

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const (
	gemini31FlashImageModel    = "gemini-3.1-flash-image"
	gemini3ProImageLegacyModel = "gemini-3-pro-image"
	gemini3ProImageModel       = "gemini-3-pro-image-preview"
	maxGeminiSourceImage       = 30 << 20
	maxGeminiSourceImages      = 14
)

var geminiStudioAspectRatios = map[string]struct{}{
	"1:1": {}, "16:9": {}, "9:16": {}, "4:3": {}, "3:4": {}, "3:2": {}, "2:3": {},
}

type geminiStudioInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiStudioPart struct {
	Text          string                  `json:"text,omitempty"`
	InlineData    *geminiStudioInlineData `json:"inlineData,omitempty"`
	FileData      map[string]string       `json:"fileData,omitempty"`
	ImageMetadata map[string]string       `json:"imageMetadata,omitempty"`
}

type geminiStudioContent struct {
	Role  string             `json:"role"`
	Parts []geminiStudioPart `json:"parts"`
}

type geminiStudioRequest struct {
	Contents         []geminiStudioContent `json:"contents"`
	ResponseFormat   string                `json:"response_format,omitempty"`
	GenerationConfig struct {
		ResponseModalities []string `json:"responseModalities"`
		ImageConfig        struct {
			AspectRatio   string `json:"aspectRatio,omitempty"`
			ImageSize     string `json:"imageSize,omitempty"`
			Layer         bool   `json:"layer,omitempty"`
			LayerMaxCount *int   `json:"layer_max_count,omitempty"`
			Task          string `json:"task,omitempty"`
		} `json:"imageConfig"`
	} `json:"generationConfig"`
}

type geminiStudioInput struct {
	metadata   service.ImageTaskMetadata
	parts      []geminiStudioPart
	mask       *geminiStudioInlineData
	Layer      bool            `json:"layer"`
	Count      *int            `json:"layer_max_count"`
	CamelCount *int            `json:"layerMaxCount"`
	Task       string          `json:"task"`
	Format     string          `json:"response_format"`
	ImageURLs  []string        `json:"image_urls"`
	JSONMask   json.RawMessage `json:"mask"`
	MaskEdit   bool            `json:"mask_edit"`
}

func (h *AsyncImageHandler) prepareGeminiTask(c *gin.Context, group *service.Group, body []byte) (service.ImageTaskMetadata, []byte, error) {
	input, err := parseGeminiStudioInput(c.Request.URL.Path, c.GetHeader("Content-Type"), body)
	if err != nil {
		return service.ImageTaskMetadata{}, nil, err
	}
	profile := service.GeminiImageCapabilities(input.metadata.Model)
	if profile == nil && input.needsProfile() && h.gemini != nil {
		profile, err = h.gemini.gatewayService.ImageStudioProfile(c.Request.Context(), group, input.metadata.Model)
		if err != nil {
			return service.ImageTaskMetadata{}, nil, errors.New("unable to resolve image model capabilities")
		}
	}
	native, err := input.build(c, profile)
	return input.metadata, native, err
}

func parseGeminiStudioInput(requestPath, contentType string, body []byte) (*geminiStudioInput, error) {
	input := &geminiStudioInput{}
	if strings.Contains(requestPath, "/edits") {
		input.metadata = service.ImageTaskMetadata{Operation: "edit", Quantity: 1}
		if err := input.readMultipart(contentType, body); err != nil {
			return nil, err
		}
	} else {
		if err := json.Unmarshal(body, input); err != nil {
			return nil, errors.New("invalid Gemini image options")
		}
		if len(input.JSONMask) > 0 || input.MaskEdit {
			return nil, errors.New("mask editing requires image and mask files at /v1/images/edits/async")
		}
		input.metadata = parseAsyncImageTaskMetadata(requestPath, contentType, body)
	}
	if input.CamelCount != nil {
		if input.Count != nil && *input.CamelCount != *input.Count {
			return nil, errors.New("conflicting layer counts")
		}
		input.Count = input.CamelCount
	}
	if input.metadata.Resolution == "" {
		input.metadata.Resolution = input.metadata.Size
	}
	input.metadata.Resolution = strings.ToUpper(strings.TrimSpace(input.metadata.Resolution))
	return input, nil
}

func (in *geminiStudioInput) needsProfile() bool {
	_, standard := geminiStudioAspectRatios[in.metadata.AspectRatio]
	return in.Layer || in.Count != nil || in.Task != "" || in.mask != nil || len(in.ImageURLs) > 0 ||
		in.metadata.Resolution == "8K" || (in.metadata.AspectRatio != "" && !standard)
}

func (in *geminiStudioInput) build(c *gin.Context, profile *service.ImageStudioCapabilities) ([]byte, error) {
	meta := &in.metadata
	switch {
	case meta.Model == "":
		return nil, errors.New("model is required")
	case !service.IsSafeGeminiModelPathSegment(meta.Model):
		return nil, errors.New("invalid model for Gemini image generation")
	case meta.Prompt == "":
		return nil, errors.New("prompt is required")
	case meta.Quantity > 1:
		return nil, errors.New("gemini image generation supports one image per request")
	case in.MaskEdit && in.mask == nil:
		return nil, errors.New("mask editing requires an uploaded mask")
	case profile == nil && in.needsProfile():
		return nil, errors.New("this model does not support the requested resolution, aspect_ratio or editing options")
	}
	if len(in.parts)+len(in.ImageURLs) > maxGeminiSourceImages {
		return nil, fmt.Errorf("a maximum of %d source images is supported for image edits", maxGeminiSourceImages)
	}
	for _, value := range in.ImageURLs {
		file, err := service.GeminiImageFileData(value)
		if err != nil {
			return nil, err
		}
		in.parts = append(in.parts, geminiStudioPart{FileData: file})
	}
	if meta.Operation == "edit" && len(in.parts) == 0 {
		return nil, errors.New("source image is required")
	}
	if in.mask != nil {
		if len(in.parts) != 1 || in.parts[0].InlineData == nil {
			return nil, errors.New("mask editing requires one uploaded base image")
		}
		meta.MaskEdit = true
		in.parts[0].ImageMetadata = map[string]string{"referenceType": "BASE_IMAGE"}
		in.parts = append(in.parts, geminiStudioPart{InlineData: in.mask, ImageMetadata: map[string]string{"referenceType": "MASK"}})
	} else if meta.AspectRatio == "" && profile == nil {
		meta.AspectRatio = "1:1"
	}
	in.parts = append(in.parts, geminiStudioPart{Text: meta.Prompt})
	request := geminiStudioRequest{Contents: []geminiStudioContent{{Role: "user", Parts: in.parts}}}
	request.GenerationConfig.ResponseModalities = []string{"TEXT", "IMAGE"}
	cfg := &request.GenerationConfig.ImageConfig
	cfg.AspectRatio, cfg.ImageSize = meta.AspectRatio, meta.Resolution
	if profile == nil {
		cfg.ImageSize = service.NormalizeImageBillingTierOrDefault(cfg.ImageSize)
	} else {
		request.GenerationConfig.ResponseModalities = []string{"IMAGE"}
		request.ResponseFormat = in.Format
		if request.ResponseFormat == "" {
			// Avoid buffering multi-layer Base64 responses. The task service
			// downloads all links immediately and stores them in our own bucket.
			request.ResponseFormat = "url"
		}
		if len(profile.Resolutions) == 1 {
			cfg.ImageSize = profile.DefaultSize()
		}
		cfg.Layer, cfg.LayerMaxCount, cfg.Task = in.Layer, in.Count, in.Task
		if in.Count != nil && *in.Count > profile.MaxLayers && profile.MaxLayers > 0 {
			*in.Count = profile.MaxLayers
		}
	}
	native, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode Gemini image request: %w", err)
	}
	plan, err := service.InspectGeminiImageRequest(c, native, profile)
	if err != nil {
		return nil, err
	}
	meta.Resolution, meta.Size = plan.Size, plan.Size
	meta.Layer, meta.Task = plan.Layer, cfg.Task
	if in.Count != nil {
		meta.LayerMaxCount = *in.Count
	}
	return native, nil
}

func (in *geminiStudioInput) readMultipart(contentType string, body []byte) error {
	mediaType, params, err := mime.ParseMediaType(strings.TrimSpace(contentType))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		return errors.New("gemini image editing requires multipart/form-data with a boundary")
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return errors.New("failed to parse source image")
		}
		name := part.FormName()
		if part.FileName() == "" {
			raw, err := io.ReadAll(io.LimitReader(part, (64<<10)+1))
			if err != nil || len(raw) > 64<<10 {
				return errors.New("invalid image form field")
			}
			value := strings.TrimSpace(string(raw))
			switch name {
			case "layer":
				in.Layer, err = strconv.ParseBool(value)
			case "mask_edit":
				in.MaskEdit, err = strconv.ParseBool(value)
			case "layer_max_count", "layerMaxCount":
				var n int
				n, err = strconv.Atoi(value)
				if name == "layerMaxCount" {
					in.CamelCount = &n
				} else {
					in.Count = &n
				}
			case "task":
				in.Task = value
			case "response_format":
				in.Format = value
			case "image_url":
				in.ImageURLs = append(in.ImageURLs, value)
			case "mask":
				return errors.New("mask must be an uploaded image")
			default:
				setAsyncImageMetadataField(&in.metadata, name, value)
			}
			if err != nil {
				return fmt.Errorf("invalid %s", name)
			}
			continue
		}
		if name != "image" && name != "mask" {
			continue
		}
		if name == "image" && len(in.parts) >= maxGeminiSourceImages {
			return fmt.Errorf("a maximum of %d source images is supported for image edits", maxGeminiSourceImages)
		}
		data, err := io.ReadAll(io.LimitReader(part, maxGeminiSourceImage+1))
		if err != nil || len(data) == 0 || len(data) > maxGeminiSourceImage {
			return fmt.Errorf("source image must be nonempty and at most %d MB", maxGeminiSourceImage>>20)
		}
		mimeType := http.DetectContentType(data)
		switch mimeType {
		case "image/png", "image/jpeg", "image/webp":
		default:
			return errors.New("source image must be PNG, JPEG, or WebP")
		}
		image := &geminiStudioInlineData{MimeType: mimeType, Data: base64.StdEncoding.EncodeToString(data)}
		if name == "mask" {
			if in.mask != nil {
				return errors.New("only one mask is allowed")
			}
			in.mask = image
		} else {
			in.parts = append(in.parts, geminiStudioPart{InlineData: image})
		}
	}
}

func setGeminiStudioEndpoint(c *gin.Context, model string) {
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.URL.Path = "/v1beta/models/" + model + ":generateContent"
	c.Params = gin.Params{{Key: "modelAction", Value: model + ":generateContent"}}
}

func normalizeGeminiStudioImageResponse(body []byte, requireSVG bool) ([]byte, error) {
	images := make([]map[string]string, 0, 4)
	var invalid, hasSVG bool
	service.VisitGeminiImageOutputs(body, func(output service.GeminiImageOutput) {
		hasSVG = hasSVG || output.MimeType == "image/svg+xml"
		item := map[string]string{"mime_type": output.MimeType}
		if output.Data != "" {
			if _, err := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding, strings.NewReader(output.Data))); err != nil {
				invalid = true
				return
			}
			item["b64_json"] = output.Data
		} else {
			u, err := url.Parse(output.URL)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
				invalid = true
				return
			}
			item["url"] = output.URL
		}
		if output.Text != "" {
			item["revised_prompt"] = output.Text
		}
		images = append(images, item)
	})
	if invalid {
		return nil, errors.New("gemini returned an invalid image attachment")
	}
	if len(images) == 0 {
		return nil, errors.New("gemini completed without returning an image")
	}
	if requireSVG && !hasSVG {
		return nil, errors.New("gemini returned a preview without the layered SVG file")
	}
	return json.Marshal(gin.H{"created": time.Now().Unix(), "data": images})
}
