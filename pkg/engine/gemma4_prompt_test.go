package engine

import (
	"strings"
	"testing"

	"janus/pkg/bridge"
)

func TestIsGemma4ChatTemplate(t *testing.T) {
	tmpl := "<|turn>user\n<|channel>thought\n"
	if !IsGemma4ChatTemplate(tmpl) {
		t.Fatal("expected gemma4 template")
	}
	if IsGemma4ChatTemplate("<|im_start|>user") {
		t.Fatal("chatml is not gemma4")
	}
}

func TestFormatGemma4ChatThinkingOff(t *testing.T) {
	msgs := []bridge.ChatMessage{
		{Role: "system", Content: "Be brief."},
		{Role: "user", Content: "Hi"},
	}
	got := FormatGemma4Chat(msgs, true, false)
	for _, want := range []string{
		"<|turn>system\nBe brief.<turn|>\n",
		"<|turn>user\nHi<turn|>\n",
		"<|turn>model\n",
		"<|channel>thought\n<channel|>",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestFormatGemma4ChatThinkingOn(t *testing.T) {
	got := FormatGemma4Chat([]bridge.ChatMessage{{Role: "user", Content: "Hi"}}, true, true)
	if strings.Contains(got, "<|channel>thought") {
		t.Fatalf("thinking on must not pre-fill channel: %q", got)
	}
	if !strings.HasSuffix(strings.TrimSpace(got), "<|turn>model") {
		t.Fatalf("want open model turn: %q", got)
	}
}