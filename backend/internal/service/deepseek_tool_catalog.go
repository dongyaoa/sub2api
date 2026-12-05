package service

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
