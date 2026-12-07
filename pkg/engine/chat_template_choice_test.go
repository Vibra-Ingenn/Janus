package engine

import (
	"strings"
	"testing"
)

// Reproduces the row-51 bug: BeforeLoadModel sets trusted template, unloadLocked cleared it,
// then tryLoadLocked would fall back to the file template. Pending must survive unload.
func TestChatTemplatePendingSurvivesUnloadAndWinsOverFile(t *testing.T) {
	v := &VulkanBackend{}
	fileTmpl := "EMBEDDED_FROM_GGUF_SHOULD_NOT_WIN"
	trusted := "TRUSTED_LIBRARY_TEMPLATE_BODY"

	v.SetTrustedChatTemplate(trusted, "Template replaced", "tooltip")
	v.unloadLocked()

	v.stateMu.Lock()
	v.applyChatTemplateChoiceLocked(fileTmpl)
	got := v.chatTmpl
	status := v.templateStatus
	v.stateMu.Unlock()

	if got != trusted {
		t.Fatalf("after unload+load step want trusted %q got %q", trusted, got)
	}
	if status != "Template replaced" {
		t.Fatalf("want status Template replaced got %q", status)
	}

	v.ClearPendingChatTemplate()
	v.SetTrustedChatTemplate("GEMMA_TRUSTED", "Template replaced", "gemma note")
	v.unloadLocked()

	v.stateMu.Lock()
	v.applyChatTemplateChoiceLocked("GEMMA_EMBEDDED")
	got2 := v.chatTmpl
	v.stateMu.Unlock()

	if got2 != "GEMMA_TRUSTED" {
		t.Fatalf("second model want GEMMA_TRUSTED got %q", got2)
	}
}

func TestResolveChatTemplateChoice(t *testing.T) {
	tmpl, st, _ := ResolveChatTemplateChoice(" file ", " trusted ", " Official template ", "n")
	// Trusted template is kept byte-for-byte (Claude's review 12-02), so the log hash matches templates\index.json.
	if tmpl != " trusted " || st != "Official template" {
		t.Fatalf("pending wins: tmpl=%q status=%q", tmpl, st)
	}
	tmpl, st, _ = ResolveChatTemplateChoice("only file", "", "", "")
	if tmpl != "only file" || st != "" {
		t.Fatalf("file fallback: tmpl=%q status=%q", tmpl, st)
	}
}

func TestRefreshPendingTrustedTemplateBeforeApply(t *testing.T) {
	v := &VulkanBackend{}
	TrustedTemplateForLoad = func(path string) (string, string, string, bool) {
		return "REFRESHED_TRUSTED", "Template replaced", "from hook", true
	}
	t.Cleanup(func() { TrustedTemplateForLoad = nil })

	v.stateMu.Lock()
	v.refreshPendingTrustedTemplateLocked(`C:\models\fake.gguf`)
	v.applyChatTemplateChoiceLocked("DLL_EMBEDDED")
	got := v.chatTmpl
	v.stateMu.Unlock()

	if got != "REFRESHED_TRUSTED" {
		t.Fatalf("want refreshed trusted got %q", got)
	}
}

func TestChatTemplateHashPrefixTwelveHex(t *testing.T) {
	p := ChatTemplateHashPrefix("hello")
	if len(p) != 12 || strings.ContainsAny(p, "ghijklmnopqrstuvwxyz") {
		t.Fatalf("want 12 hex chars got %q", p)
	}
}