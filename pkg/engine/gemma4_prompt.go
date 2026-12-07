package engine

import (
	"strings"

	"janus/pkg/bridge"
)

// IsGemma4ChatTemplate reports whether the GGUF chat template is Gemma 4's
// turn/channel format (llama_chat_apply_template often fails on its full Jinja).
func IsGemma4ChatTemplate(tmpl string) bool {
	return strings.Contains(tmpl, "<|turn>") && strings.Contains(tmpl, "<|channel>thought")
}

// FormatGemma4Chat renders msgs in the Gemma 4 turn format. enableThinking
// controls whether an empty thought channel is opened at the assistant turn
// (matches enable_thinking=false in the stock template).
func FormatGemma4Chat(msgs []bridge.ChatMessage, addAssistant bool, enableThinking bool) string {
	var b strings.Builder
	for _, m := range msgs {
		turn := gemma4TurnRole(m.Role)
		content := strings.TrimSpace(m.Content)
		if content == "" {
			continue
		}
		b.WriteString("<|turn>")
		b.WriteString(turn)
		b.WriteByte('\n')
		b.WriteString(content)
		b.WriteString("<turn|>\n")
	}
	if addAssistant {
		b.WriteString("<|turn>model\n")
		if !enableThinking {
			b.WriteString("<|channel>thought\n<channel|>")
		}
	}
	return b.String()
}

func gemma4TurnRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "assistant":
		return "model"
	case "developer":
		return "system"
	default:
		return strings.ToLower(strings.TrimSpace(role))
	}
}

// AppendGemmaThinkingDisabled ends the prompt like chat with thinking off.
func AppendGemmaThinkingDisabled(prompt string) string {
	if strings.Contains(prompt, "<|channel>thought") {
		return prompt
	}
	return prompt + "<|channel>thought\n<channel|>"
}