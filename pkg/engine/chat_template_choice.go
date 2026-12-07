package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"log"
	"strings"
)

// ChatTemplateHashPrefix returns the first 12 hex chars of SHA-256 of the template body.
func ChatTemplateHashPrefix(tmpl string) string {
	if tmpl == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(tmpl))
	return hex.EncodeToString(sum[:])[:12]
}

// ResolveChatTemplateChoice picks the template and status used at inference after load.
// pending* is set by SetTrustedChatTemplate before unloadLocked; embedded is from the GGUF.
func ResolveChatTemplateChoice(embedded, pendingTmpl, pendingStatus, pendingNote string) (tmpl, status, note string) {
	embedded = strings.TrimSpace(embedded)
	// Claude's review 12-02: keep the trusted template byte-for-byte (no trimming), so the hash in the log
	// matches templates\index.json and the maker's exact template is what runs.
	if strings.TrimSpace(pendingTmpl) != "" {
		return pendingTmpl, strings.TrimSpace(pendingStatus), strings.TrimSpace(pendingNote)
	}
	return embedded, "", ""
}

func logChatTemplateChoice(embedded, tmpl, status string) {
	if tmpl == "" {
		log.Printf("engine: model has no embedded chat template — using fallback prompt format")
		return
	}
	if status != "" {
		log.Printf("engine: chat template — %s (in use sha256=%s)", status, ChatTemplateHashPrefix(tmpl))
		return
	}
	emb := strings.TrimSpace(embedded)
	if emb != "" && emb != tmpl {
		log.Printf("engine: using trusted chat template (differs from file, in use sha256=%s)", ChatTemplateHashPrefix(tmpl))
		return
	}
	log.Printf("engine: chat template — file embedded (in use sha256=%s)", ChatTemplateHashPrefix(tmpl))
}

func (v *VulkanBackend) applyChatTemplateChoiceLocked(embedded string) {
	tmpl, status, note := ResolveChatTemplateChoice(embedded, v.pendingChatTmpl, v.pendingTemplateStatus, v.pendingTemplateNote)
	v.chatTmpl = tmpl
	v.templateStatus = status
	v.templateNote = note
	logChatTemplateChoice(embedded, tmpl, status)
}

// setPendingChatTemplateLocked sets trusted-template fields; caller must hold stateMu.
func (v *VulkanBackend) setPendingChatTemplateLocked(tmpl, status, note string) {
	v.pendingChatTmpl = tmpl
	if strings.TrimSpace(tmpl) == "" {
		v.pendingChatTmpl = ""
	}
	v.pendingTemplateStatus = strings.TrimSpace(status)
	v.pendingTemplateNote = strings.TrimSpace(note)
}

func (v *VulkanBackend) refreshPendingTrustedTemplateLocked(path string) {
	if TrustedTemplateForLoad == nil {
		return
	}
	tmpl, status, note, ok := TrustedTemplateForLoad(path)
	if !ok {
		return
	}
	if strings.TrimSpace(tmpl) != "" {
		v.setPendingChatTemplateLocked(tmpl, status, note)
	} else {
		v.pendingChatTmpl = ""
		v.pendingTemplateStatus = ""
		v.pendingTemplateNote = ""
	}
}