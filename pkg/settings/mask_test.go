package settings

import (
	"os"
	"strings"
	"testing"
)

func TestMaskedSnapshotAndEchoKeepsSecret(t *testing.T) {
	// Settings file lives next to the test binary (a temp folder).
	t.Cleanup(func() { _ = os.Remove(Path()) })
	t.Setenv("OPENROUTER_API_KEY", "")
	t.Setenv("JANUS_ADMIN_PASSWORD", "")

	secret := "sk-test-abcdefghijklmnop1234"
	pw := "hunter22"
	if _, err := MergePatch(map[string]string{"OPENROUTER_API_KEY": secret, "JANUS_ADMIN_PASSWORD": pw, "OLLAMA_MODEL": "m"}); err != nil {
		t.Fatal(err)
	}

	snap := SnapshotMasked()
	for k, v := range snap {
		if strings.Contains(v, secret) || (v != "" && strings.Contains(v, pw)) {
			t.Fatalf("%s leaked a secret", k)
		}
	}
	if snap["OPENROUTER_API_KEY"] != "••••1234" {
		t.Fatalf("api key mask = %q", snap["OPENROUTER_API_KEY"])
	}
	if snap["JANUS_ADMIN_PASSWORD"] != "••••••••" {
		t.Fatalf("password mask = %q", snap["JANUS_ADMIN_PASSWORD"])
	}
	if snap["OLLAMA_MODEL"] != "m" {
		t.Fatalf("non-secret should be shown, got %q", snap["OLLAMA_MODEL"])
	}

	// Page saves the masked values back unchanged: real values must survive.
	if _, err := MergePatch(map[string]string{"OPENROUTER_API_KEY": snap["OPENROUTER_API_KEY"], "JANUS_ADMIN_PASSWORD": snap["JANUS_ADMIN_PASSWORD"]}); err != nil {
		t.Fatal(err)
	}
	full := Snapshot()
	if full["OPENROUTER_API_KEY"] != secret || full["JANUS_ADMIN_PASSWORD"] != pw {
		t.Fatal("masked echo overwrote a stored secret")
	}

	// A real new value still replaces it; empty still clears it.
	if _, err := MergePatch(map[string]string{"OPENROUTER_API_KEY": "new-key"}); err != nil {
		t.Fatal(err)
	}
	if Snapshot()["OPENROUTER_API_KEY"] != "new-key" {
		t.Fatal("new key not saved")
	}
	if _, err := MergePatch(map[string]string{"OPENROUTER_API_KEY": ""}); err != nil {
		t.Fatal(err)
	}
	if Snapshot()["OPENROUTER_API_KEY"] != "" {
		t.Fatal("empty value should clear the key")
	}
}
