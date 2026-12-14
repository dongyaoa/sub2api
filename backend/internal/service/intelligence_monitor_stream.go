package service

import (
	"bufio"
	"errors"
	"io"
	"strings"

	"github.com/tidwall/gjson"
)

// SSE repeats metadata for every token and can include reasoning, heartbeats
// and a second copy of the answer. Bound the wire separately from the JSON
// document, each individual event, and the accumulated model text.
const (
	intelligenceStreamMaxBytes   = 16 << 20
	intelligenceResponseMaxBytes = 4 << 20
	intelligenceResponseTooLarge = "generation response exceeded the 4 MiB limit"
	intelligenceStreamTooLarge   = "generation event stream exceeded the 16 MiB limit"
)

// Read while the remote generator works, and stop at its terminal event even
// if the proxy keeps the connection open. A JSON-only compatible endpoint is
// still accepted, including a gateway with a stale text/event-stream header.
func readIntelligenceGenerationBody(body io.Reader, mode, contentType, key string, waitForChatDone bool) (string, string) {
	limited := &io.LimitedReader{R: body, N: intelligenceResponseMaxBytes + 1}
	reader := bufio.NewReader(limited)
	for {
		first, err := reader.Peek(1)
		if err != nil {
			if limited.N <= 0 {
				return "", intelligenceResponseTooLarge
			}
			if err == io.EOF {
				return "", "model returned no text"
			}
			return "", "generation response was interrupted"
		}
		if !strings.ContainsRune(" \t\r\n", rune(first[0])) {
			break
		}
		_, _ = reader.Discard(1)
	}
	first, _ := reader.Peek(1)
	jsonBody := first[0] == '{' || first[0] == '['
	if !jsonBody && (strings.Contains(strings.ToLower(contentType), "text/event-stream") || first[0] == ':' || first[0] == 'd' || first[0] == 'e') {
		// Extend the same reader so whitespace and bytes already buffered
		// during format detection still count toward the transport limit.
		limited.N += intelligenceStreamMaxBytes - intelligenceResponseMaxBytes
		text, _, message := readMonitorEventStream(reader, mode, key, waitForChatDone)
		if limited.N <= 0 {
			return "", intelligenceStreamTooLarge
		}
		return text, message
	}
	raw, err := io.ReadAll(reader)
	if limited.N <= 0 {
		return "", intelligenceResponseTooLarge
	}
	if err != nil {
		return "", "generation response was interrupted"
	}
	return extractIntelligenceJSONText(raw, mode, key)
}

// The terminal Responses object carries the token counts used for upstream probe billing.
// Each caller supplies its own wire limit (smaller for ordinary channel probes).
func readMonitorEventStream(body io.Reader, mode, key string, waitForChatDone bool) (final, responseJSON, message string) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), intelligenceResponseMaxBytes+1)
	scanner.Split(newBoundedSSESplit(nil, intelligenceResponseMaxBytes, nil))
	var deltas, data strings.Builder
	overflow := false
	appendText := func(part string) {
		if len(part) > intelligenceResponseMaxBytes-deltas.Len() {
			overflow = true
			return
		}
		deltas.WriteString(part)
	}
	eventName := ""
	terminal := false
	chatFinished := false
	var anthropic intelligenceAnthropicStream
	consume := func() {
		value := strings.TrimSpace(data.String())
		data.Reset()
		name := eventName
		eventName = ""
		if value == "" {
			return
		}
		if value == "[DONE]" {
			terminal = true
			if mode == MonitorAPIModeChatCompletions && chatFinished {
				return
			}
			// Transport termination alone does not prove a complete generation.
			// Require a Responses terminal or CC finish before this sentinel;
			// truncated proxies sometimes emit only the transport marker.
			message = "generation stream ended before completion"
			return
		}
		if !gjson.Valid(value) {
			terminal, message = true, "generation event stream contained invalid JSON"
			return
		}
		parsed := gjson.Parse(value)
		event := parsed.Get("type").String()
		if event == "" {
			event = name
		}
		if failure := parsed.Get("error"); failure.Exists() && failure.Type != gjson.Null {
			terminal = true
			message = intelligenceGenerationEventError("model generation returned an error", []byte(value), key)
			return
		}
		if mode == IntelligenceMonitorAPIModeMessages {
			terminal, message = anthropic.consume(event, parsed, appendText)
			return
		}
		switch event {
		case "response.output_text.delta":
			appendText(parsed.Get("delta").String())
		case "response.completed", "response.done":
			terminal = true
			response := parsed.Get("response")
			responseJSON = response.Raw
			final = extractOpenAIResponsesText([]byte(responseJSON))
			status := response.Get("status").String()
			failure := response.Get("error")
			if (status != "" && status != "completed") || (failure.Exists() && failure.Type != gjson.Null) {
				message = intelligenceGenerationEventError("model generation failed or returned an incomplete result", []byte(value), key)
			}
		case "response.failed", "response.incomplete", "response.cancelled", "response.canceled", "error":
			terminal = true
			responseJSON = parsed.Get("response").Raw
			final = extractOpenAIResponsesText([]byte(responseJSON))
			message = intelligenceGenerationEventError("model generation failed or returned an incomplete result", []byte(value), key)
		default:
			if mode == MonitorAPIModeChatCompletions {
				appendText(parsed.Get("choices.0.delta.content").String())
				finish := parsed.Get("choices.0.finish_reason").String()
				if finish != "" {
					// The local gateway still needs the usage chunk after finish
					// for billing, even for truncated or filtered generations.
					// Closing its bound request early cancels that upstream tail.
					chatFinished = true
					terminal = !waitForChatDone
					if finish != "stop" {
						message = "model output was truncated or filtered"
					}
				}
			}
		}
	}
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			consume()
			if terminal || overflow {
				break
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			eventName = value
		case "data":
			if data.Len() > 0 {
				_ = data.WriteByte('\n')
			}
			_, _ = data.WriteString(value)
		}
	}
	if !terminal && !overflow && scanner.Err() == nil {
		consume()
	}
	if overflow || len(final) > intelligenceResponseMaxBytes {
		return "", "", "generated text exceeded the 4 MiB limit"
	}
	if errors.Is(scanner.Err(), bufio.ErrTooLong) {
		return "", "", "generation event exceeded the 4 MiB or line count limit"
	}
	if !terminal {
		message = "generation stream ended before completion"
		if scanner.Err() != nil {
			message = "generation response was interrupted"
		}
	}
	if final == "" {
		final = deltas.String()
	}
	if final == "" && message == "" {
		message = "model returned no text"
	}
	return final, responseJSON, message
}
