package service

import (
	"context"
	"log/slog"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"

	lmfpd "github.com/Ikaleio/dubias/sdk/go"
	"github.com/Wei-Shaw/sub2api/internal/pkg/modelfingerprint"
)

const (
	// Stable definition for queued runs. The SDK varies the actual language,
	// length and wording independently for each of the three challenges.
	IntelligenceMonitorFingerprintPrompt          = "Independently choose 300 integers from 1 to 355 inclusive, by first instinct. No tools, code, counting, sorting or repeating patterns. Return the numbers only."
	IntelligenceMonitorFingerprintMaxOutputTokens = 8192
	fingerprintSampleCount                        = 3
	fingerprintConfidenceThreshold                = 0.80
)

// A succeeded run means that transport and analysis completed. Only Verdict
// describes consistency with the model named in the immutable run snapshot.
type IntelligenceFingerprint struct {
	Verdict      string   `json:"verdict"`
	Reason       string   `json:"reason"`
	MatchedModel string   `json:"matched_model,omitempty"`
	Confidence   *float64 `json:"confidence,omitempty"`
	ValidSamples int      `json:"valid_samples"`
}

type IntelligenceFingerprintDetail struct {
	LibraryVersion string                             `json:"library_version"`
	ModelCount     int                                `json:"model_count"`
	RequestedRank  int                                `json:"requested_rank,omitempty"`
	Candidates     []IntelligenceFingerprintCandidate `json:"candidates"`
	Samples        []IntelligenceFingerprintSample    `json:"samples"`
}

type IntelligenceFingerprintCandidate struct {
	Model      string   `json:"model"`
	Confidence *float64 `json:"confidence,omitempty"`
}

type IntelligenceFingerprintSample struct {
	Expected  int   `json:"expected"`
	Parsed    int   `json:"parsed"`
	Accepted  bool  `json:"accepted"`
	AccountID int64 `json:"account_id,omitempty"`
}

var fingerprintClaudeVersion = regexp.MustCompile(`^(claude-[a-z]+-[0-9]+)(?:[.-]([0-9]{1,2}))?(?:-[0-9]{8})?$`)

// Preserve the wire ID in the request. Restrict aliases to version spelling,
// dated Claude snapshots and the explicitly pooled Astra/Sol reference.
func intelligenceFingerprintID(model string) string {
	if model == IntelligenceMonitorSolModel {
		return IntelligenceMonitorModel
	}
	if match := fingerprintClaudeVersion.FindStringSubmatch(model); match != nil {
		if match[2] != "" {
			return match[1] + "." + match[2]
		}
		return match[1]
	}
	return model
}

func (s *IntelligenceMonitorService) generateIntelligenceRound(ctx context.Context, run *IntelligenceMonitorRun, key string) (*int, string, string) {
	generate := func() (*int, string, string) {
		if run.SourceType == "openai_oauth" {
			return s.generateOpenAIOAuth(ctx, run)
		}
		return s.generate(ctx, run, key)
	}
	if run.TestKind != IntelligenceMonitorTestFingerprint {
		return generate()
	}

	library, err := modelfingerprint.Load()
	if err != nil {
		slog.Error("loading model fingerprint library", "error", err)
		return nil, "", "local model fingerprint library is unavailable"
	}
	summary := &IntelligenceFingerprint{Verdict: "unknown", Reason: "insufficient_samples"}
	detail := &IntelligenceFingerprintDetail{
		LibraryVersion: library.BuiltAt(), ModelCount: library.Size(),
		Candidates: []IntelligenceFingerprintCandidate{}, Samples: []IntelligenceFingerprintSample{},
	}
	run.Fingerprint, run.FingerprintDetail = summary, detail
	requested := intelligenceFingerprintID(intelligenceMonitorModel(run.Model))
	if !library.Includes(requested) {
		// A closed-set ranking cannot check an absent ID. Avoid paid probes.
		summary.Reason = "unsupported_model"
		return nil, "", ""
	}

	challenges, err := lmfpd.GenerateChallenges(fingerprintSampleCount)
	if err != nil {
		return nil, "", "could not prepare model fingerprint challenges"
	}
	var prompts []string
	defer func() {
		run.fingerprintPrompt = ""
		run.Prompt = strings.Join(prompts, "\n\n")
	}()
	// Begin each probe with the queued route, so a missing forwarding
	// trace cannot silently inherit the previous probe's account.
	source := run.SourceSnapshot
	var status *int
	var outputs []lmfpd.Output
	var sequences [][]int
	// Share one scheduler slot and one total deadline. Stop as soon as a
	// calibrated, single-source comparison would no longer be possible.
	for i, challenge := range challenges {
		if ctx.Err() != nil {
			return status, "", "fingerprint monitoring cancelled or timed out"
		}
		if i > 0 {
			if msg := s.validateRunSource(ctx, run, key); msg != "" {
				return status, "", msg
			}
		}
		run.fingerprintPrompt = challenge.Prompt
		prompts = append(prompts, challenge.Prompt)
		run.SourceSnapshot = maps.Clone(source)
		var text, msg string
		status, text, msg = generate()
		if msg != "" {
			return status, "", msg
		}
		if len(text) > 64<<10 {
			return status, "", "fingerprint reply exceeded the 64 KiB limit"
		}
		numbers := lmfpd.ParseNumbers(text)
		current := intelligenceSnapshotID(run.SourceSnapshot["execution_account_id"])
		detail.Samples = append(detail.Samples, IntelligenceFingerprintSample{
			Expected: challenge.ExpectedCount, Parsed: len(numbers), AccountID: current,
		})
		if len(numbers) < max(80, int(math.Ceil(0.55*float64(challenge.ExpectedCount)))) {
			return status, "", ""
		}
		if (run.SourceType == "local_group" && current == 0) || current != detail.Samples[0].AccountID {
			// A mixed round cannot be attributed to the last account alone.
			run.SourceSnapshot = source
			summary.Reason = "mixed_sources"
			return status, "", ""
		}
		// Score only the requested prefix, as the SDK does. Identical prefixes
		// of different lengths may be a cached answer to a shorter challenge.
		numbers = numbers[:min(len(numbers), challenge.ExpectedCount)]
		for _, previous := range sequences {
			n := min(len(previous), len(numbers))
			if slices.Equal(previous[:n], numbers[:n]) {
				summary.Reason = "duplicate_samples"
				return status, "", ""
			}
		}
		detail.Samples[i].Accepted = true
		summary.ValidSamples++
		sequences = append(sequences, numbers)
		outputs = append(outputs, lmfpd.Output{Text: text, ExpectedCount: challenge.ExpectedCount})
	}

	analysis, err := library.Analyze(outputs, true)
	if err != nil {
		return status, "", "model fingerprint analysis failed"
	}
	applyIntelligenceFingerprint(requested, analysis, summary, detail)
	return status, "", ""
}

func applyIntelligenceFingerprint(requested string, analysis *lmfpd.Analysis, summary *IntelligenceFingerprint, detail *IntelligenceFingerprintDetail) {
	if analysis.Decision == "not_model" {
		summary.Reason = "not_model"
		return
	}
	if analysis.Decision != "scored" || analysis.UsedOutputs != fingerprintSampleCount || len(analysis.Results) == 0 {
		summary.Reason = "insufficient_samples"
		return
	}
	for i, candidate := range analysis.Results {
		if i < 3 {
			detail.Candidates = append(detail.Candidates, IntelligenceFingerprintCandidate{Model: candidate.DisplayName, Confidence: candidate.Probability})
		}
		if candidate.Model == requested {
			detail.RequestedRank = i + 1
		}
	}
	first := analysis.Results[0]
	summary.MatchedModel = first.DisplayName
	summary.Confidence = first.Probability
	switch {
	case detail.RequestedRank == 0:
		summary.Reason = "unsupported_model"
	case first.Probability == nil || analysis.ProbabilityStatus != "reference_calibrated":
		summary.Reason = "uncalibrated"
	case *first.Probability < fingerprintConfidenceThreshold:
		summary.Reason = "low_confidence"
	case first.Model != requested:
		summary.Verdict, summary.Reason = "mismatch", "different_model"
	case requested == IntelligenceMonitorModel && strings.Contains(first.DisplayName, "/"):
		summary.Reason = "shared_profile"
	default:
		summary.Verdict, summary.Reason = "match", "matched"
	}
}

func finishIntelligenceFingerprint(run *IntelligenceMonitorRun) {
	// Do not retain arbitrary model text, challenge sequences or credentials.
	run.RawText, run.HTML = "", ""
	if run.Error == "" && run.Fingerprint == nil {
		run.Error = "missing fingerprint analysis"
	}
	if run.Error != "" {
		run.Status, run.Fingerprint = "failed", nil
		return
	}
	run.Status = "succeeded"
}
