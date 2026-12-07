package engine

import "strings"

// ThinkingBlockOpen/Close match Qwen/DeepSeek-style templates (same as Janus chat API).
const (
	ThinkingBlockOpen  = "<think>"
	ThinkingBlockClose = "</think>"
)

type thinkTag struct {
	open, close string
}

var completionThinkTags = []thinkTag{
	{ThinkingBlockOpen, ThinkingBlockClose},
	{"<|channel>thought", "<channel|>"},
	{"<|channel|>analysis<|message|>", "<|end|>"},
	{"<|start|>assistant<|channel|>final", "<|message|>"},
}

// AppendThinkingDisabled ends the prompt like chat with think=false (empty reasoning block).
func AppendThinkingDisabled(prompt string) string {
	return prompt + ThinkingBlockOpen + "\n\n" + ThinkingBlockClose + "\n\n"
}

// SplitCompletionAnswer splits a finished generation into reasoning and visible answer.
// unfinished is true when generation ended inside a reasoning block.
func SplitCompletionAnswer(text string) (reasoning, content string, unfinished bool) {
	for _, t := range completionThinkTags {
		if strings.HasPrefix(text, t.close) {
			rest := strings.TrimSpace(strings.TrimPrefix(text, t.close))
			return "", rest, rest == "" && text != ""
		}
	}
	for _, t := range completionThinkTags {
		if i := strings.Index(text, t.open); i >= 0 {
			if j := strings.Index(text[i:], t.close); j >= 0 {
				j += i
				r := strings.TrimSpace(text[i+len(t.open) : j])
				c := strings.TrimSpace(text[j+len(t.close):])
				return r, c, false
			}
			r := strings.TrimSpace(text[i+len(t.open):])
			return r, "", true
		}
	}
	return "", strings.TrimSpace(text), false
}

// ShortAnswerOK reports whether a post-load smoke answer looks sane (not empty garbage).
func ShortAnswerOK(content string) bool {
	content = strings.TrimSpace(content)
	if content == "" {
		return false
	}
	if strings.Contains(content, "<|im_start|>") {
		return false
	}
	if strings.Count(content, "|") >= 8 && len(strings.ReplaceAll(strings.ReplaceAll(content, "|", ""), " ", "")) < 4 {
		return false
	}
	upper := strings.ToUpper(content)
	if strings.Contains(upper, "OK") {
		return true
	}
	if len(content) > 64 {
		return false
	}
	return strings.ContainsAny(content, "0123456789") || len(strings.Fields(content)) <= 8
}