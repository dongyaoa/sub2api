package service

// Artwork uses the administrator-configured prompt captured when the run was
// queued. Fingerprints only accept server-generated challenges.
func intelligenceTestRequestDefinition(run *IntelligenceMonitorRun) (prompt string, limit int, valid bool) {
	if run == nil {
		return
	}
	switch run.TestKind {
	case "", IntelligenceMonitorTestPelican:
		if intelligenceSupportsCustomPrompt(run.SourceType) {
			prompt, valid := intelligenceArtworkPrompt(run.Prompt)
			return prompt, 24000, valid
		}
		return IntelligenceMonitorPrompt, 24000, true
	case IntelligenceMonitorTestFingerprint:
		if run.fingerprintPrompt != "" {
			return run.fingerprintPrompt, IntelligenceMonitorFingerprintMaxOutputTokens, true
		}
		return IntelligenceMonitorFingerprintPrompt, IntelligenceMonitorFingerprintMaxOutputTokens, true
	default:
		return
	}
}
