//go:build e2e

package integration

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	_ "golang.org/x/image/webp"
)

// Paid smoke test. BASE_URL is the gateway root, GEMINI_API_KEY is a dedicated
// testing key. Set BANANA_LIVE=1 and select individual cases with -run.
func TestBananaImageLive(t *testing.T) {
	if os.Getenv("BANANA_LIVE") != "1" {
		t.Skip("set BANANA_LIVE=1 to enable billable image calls")
	}
	key := requireGeminiAPIKey(t)
	endpoint := strings.TrimRight(baseURL, "/") + endpointPrefix + "/v1beta/models/gemini-nano-banana-3:generateContent"
	client := &http.Client{Timeout: 15 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	part := func(kind string) map[string]any {
		img := image.NewRGBA(image.Rect(0, 0, 512, 512))
		var bg, fg color.Color = color.RGBA{24, 60, 112, 255}, color.RGBA{246, 174, 58, 255}
		if kind == "MASK" {
			bg, fg = color.Black, color.White
		}
		draw.Draw(img, img.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(140, 140, 372, 372), image.NewUniform(fg), image.Point{}, draw.Src)
		var buf bytes.Buffer
		require.NoError(t, png.Encode(&buf, img))
		out := map[string]any{"inlineData": map[string]any{"mimeType": "image/png", "data": buf.Bytes()}}
		if kind != "" {
			out["imageMetadata"] = map[string]string{"referenceType": kind}
		}
		return out
	}
	for _, tc := range []struct {
		name, prompt string
		config       map[string]any
		refs         []string
	}{
		{"8K", "Minimal poster with a blue mountain and orange sun", map[string]any{"imageSize": "8K", "aspectRatio": "16:9"}, nil},
		{"layers", "保持画面不变", map[string]any{"imageSize": "1K", "layer": true, "layer_max_count": 2}, []string{""}},
		{"svg", "Minimal vector poster of a red apple with the text APPLE", map[string]any{"imageSize": "1K", "task": "SVG_LAYERING"}, nil},
		{"mask", "Change the yellow square to green", map[string]any{"imageSize": "1K"}, []string{"BASE_IMAGE", "MASK"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts := make([]map[string]any, 0, 3)
			for _, kind := range tc.refs {
				parts = append(parts, part(kind))
			}
			parts = append(parts, map[string]any{"text": tc.prompt})
			body, err := json.Marshal(map[string]any{
				"contents":         []any{map[string]any{"role": "user", "parts": parts}},
				"generationConfig": map[string]any{"responseModalities": []string{"IMAGE"}, "imageConfig": tc.config},
				"response_format":  "b64_json",
			})
			require.NoError(t, err)
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, endpoint, bytes.NewReader(body))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("x-goog-api-key", key)
			resp, err := client.Do(req)
			require.NoError(t, err)
			defer func() { _ = resp.Body.Close() }()
			require.Equal(t, 200, resp.StatusCode)
			var reply struct {
				Candidates []struct {
					Content struct {
						Parts []struct {
							InlineData struct {
								MimeType string
								Data     []byte
							}
						}
					}
				}
			}
			require.NoError(t, json.NewDecoder(io.LimitReader(resp.Body, 160<<20)).Decode(&reply))
			require.NotEmpty(t, reply.Candidates)
			var images int
			var svg, alpha bool
			for _, p := range reply.Candidates[0].Content.Parts {
				d := p.InlineData
				if len(d.Data) == 0 {
					continue
				}
				if d.MimeType == "image/svg+xml" {
					var root struct {
						XMLName xml.Name `xml:"svg"`
					}
					require.NoError(t, xml.Unmarshal(d.Data, &root))
					svg = true
					continue
				}
				size, format, err := image.DecodeConfig(bytes.NewReader(d.Data))
				require.NoError(t, err)
				images++
				t.Logf("image %d: %s %dx%d", images, format, size.Width, size.Height)
				if tc.name == "8K" {
					require.GreaterOrEqual(t, max(size.Width, size.Height), 7000)
				}
				if tc.name == "layers" && format == "png" {
					raster, err := png.Decode(bytes.NewReader(d.Data))
					require.NoError(t, err)
					if opaque, ok := raster.(interface{ Opaque() bool }); ok && !opaque.Opaque() {
						alpha = true
					}
				}
			}
			require.Positive(t, images, "no inline image or preview")
			if tc.name == "svg" {
				require.True(t, svg, "missing SVG")
			}
			if tc.name == "layers" {
				require.GreaterOrEqual(t, images, 2)
				require.True(t, alpha, "expected a transparent PNG layer")
			}
		})
	}
}
