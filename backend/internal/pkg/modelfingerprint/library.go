// Package modelfingerprint loads the published Dubias reference detector
// without making network requests. See NOTICE.md for provenance and updates.
package modelfingerprint

import (
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	lmfpd "github.com/Ikaleio/dubias/sdk/go"
	"github.com/klauspost/compress/zstd"
)

//go:embed bank.json
var bank []byte

//go:embed shared_detector.bin.zst
var weights []byte

type Library struct {
	*lmfpd.Detector
	models map[string]bool
}

func (l *Library) Includes(id string) bool { return l.models[id] }
func (l *Library) Size() int               { return len(l.models) }

var (
	mu      sync.Mutex
	library *Library
)

// Load shares the SDK's concurrency-safe detector and cached features. Retry
// after transient failures such as a full temporary volume.
func Load() (*Library, error) {
	mu.Lock()
	defer mu.Unlock()
	if library != nil {
		return library, nil
	}
	var catalog struct {
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	if err := json.Unmarshal(bank, &catalog); err != nil {
		return nil, err
	}
	// The SDK accepts an offline directory, not an fs.FS. Write only the
	// public detector files to a private directory for the duration of Load.
	dir, err := os.MkdirTemp("", "sub2api-dubias-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "unified_bank.json"), bank, 0600); err != nil {
		return nil, err
	}
	decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(32<<20))
	if err != nil {
		return nil, err
	}
	defer decoder.Close()
	data, err := decoder.DecodeAll(weights, nil)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "shared_detector.bin"), data, 0600); err != nil {
		return nil, err
	}
	detector, err := lmfpd.Load(context.Background(), lmfpd.LoadOptions{Sources: []string{dir}})
	if err != nil {
		return nil, err
	}
	models := make(map[string]bool, len(catalog.Models))
	for _, m := range catalog.Models {
		models[m.ID] = true
	}
	library = &Library{Detector: detector, models: models}
	return library, nil
}
