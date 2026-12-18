package service

import "strings"

const deepSeekToolPrefix = "deepseek-tools-"

// DeepSeekToolModel is the stable request and billing ID for a registered
// /v1/tools/{tool} route, regardless of the selected account's spelling.
func DeepSeekToolModel(tool string) string {
	return deepSeekToolPrefix + tool
}

// Only registered standalone tools have aliases. In particular, deepseek-*
// is a general model wildcard and must never become a tools-only pattern.
func deepSeekToolModelIDs(model string) (canonical, short string, ok bool) {
	const prefix = "deepseek-"
	id := strings.TrimSpace(model)
	if len(id) <= len(prefix) || !strings.EqualFold(id[:len(prefix)], prefix) {
		return model, "", false
	}
	tool := strings.TrimPrefix(strings.ToLower(id[len(prefix):]), "tools-")
	if _, metered := deepSeekToolTariffs[tool]; !metered {
		return model, "", false
	}
	return DeepSeekToolModel(tool), prefix + tool, true
}

// Keep both spellings intact in account and pricing configuration. Lookups
// prefer the existing billing ID if both have been explicitly configured.
func modelLookupNames(model string) []string {
	if canonical, short, ok := deepSeekToolModelIDs(model); ok {
		return []string{canonical, short}
	}
	return []string{model}
}

func anyModelHasPrefix(models []string, prefix string) bool {
	for _, model := range models {
		if strings.HasPrefix(model, prefix) {
			return true
		}
	}
	return false
}

// IsDeepSeekToolCatalogEntry identifies the standalone tools and their shared
// whitelist pattern. These IDs select billable endpoints, not chat models.
func IsDeepSeekToolCatalogEntry(modelID string) bool {
	modelID = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(modelID)), "deepseek/")
	_, _, ok := deepSeekToolModelIDs(modelID)
	return ok || modelID == deepSeekToolPrefix+"*"
}

// DeepSeekToolTariff is a built-in USD list price before any group/user rate or
// explicitly configured price-card override. Units follow tool usage metering.
type DeepSeekToolTariff struct {
	Tool           string  `json:"tool"`
	Endpoint       string  `json:"endpoint"`
	Unit           string  `json:"unit"`
	UnitsPerCharge float64 `json:"units_per_charge"`
	Price          float64 `json:"price"`
}

// ListDeepSeekToolTariffs returns independent, consistently ordered copies of
// the same default tariffs used for billing. It does not query configuration.
func ListDeepSeekToolTariffs() []DeepSeekToolTariff {
	tools := [...]string{"search", "fetch", "ocr", "tts", "asr"}
	result := make([]DeepSeekToolTariff, 0, len(tools))
	for _, tool := range tools {
		tariff := deepSeekToolTariffs[tool]
		result = append(result, DeepSeekToolTariff{
			Tool:           tool,
			Endpoint:       "/v1/tools/" + tool,
			Unit:           tariff.unit,
			UnitsPerCharge: tariff.unitsPerCharge,
			Price:          tariff.price,
		})
	}
	return result
}
