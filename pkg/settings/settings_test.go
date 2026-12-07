package settings

import (
	"os"
	"testing"
)

func TestApplyRespectsExistingEnv(t *testing.T) {
	t.Setenv("JANUS_LISTEN_ADDR", "127.0.0.1:8996")
	f := &File{Values: map[string]string{
		"JANUS_LISTEN_ADDR": "127.0.0.1:8990",
	}}
	f.Apply()
	if got := os.Getenv("JANUS_LISTEN_ADDR"); got != "127.0.0.1:8996" {
		t.Fatalf("Apply overwrote env: got %q", got)
	}
}

func TestEnvOverrideWinsSnapshotAndMergePatch(t *testing.T) {
	t.Cleanup(func() {
		_ = os.Remove(Path())
		RefreshInitialEnv()
	})
	t.Setenv("JANUS_PROMPT_CACHE", "0")
	RefreshInitialEnv()

	if !IsEnvOverridden("JANUS_PROMPT_CACHE") {
		t.Fatal("expected JANUS_PROMPT_CACHE to be marked as env-overridden")
	}
	if !EnvOverrides()["JANUS_PROMPT_CACHE"] {
		t.Fatal("expected EnvOverrides() to include JANUS_PROMPT_CACHE")
	}

	if _, err := MergePatch(map[string]string{"JANUS_PROMPT_CACHE": "1"}); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("JANUS_PROMPT_CACHE"); got != "0" {
		t.Fatalf("MergePatch overwrote env: got %q, want %q", got, "0")
	}
	if got := Snapshot()["JANUS_PROMPT_CACHE"]; got != "0" {
		t.Fatalf("Snapshot() = %q, want %q from env", got, "0")
	}
}

func TestNewKnownKeysAccepted(t *testing.T) {
	t.Cleanup(func() {
		_ = os.Remove(Path())
		RefreshInitialEnv()
	})
	for _, k := range []string{"JANUS_SPECULATIVE", "JANUS_DRAFT_MODEL", "JANUS_THINKING_MAX_TOKENS", "JANUS_HF_DOWNLOAD_DIR"} {
		t.Setenv(k, "")
	}
	RefreshInitialEnv()

	patch := map[string]string{
		"JANUS_SPECULATIVE":         "1",
		"JANUS_DRAFT_MODEL":         "/tmp/draft.gguf",
		"JANUS_THINKING_MAX_TOKENS": "1024",
		"JANUS_HF_DOWNLOAD_DIR":     "/tmp/dl",
	}
	f, err := MergePatch(patch)
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range patch {
		if f.Values[k] != want {
			t.Fatalf("f.Values[%s] = %q, want %q", k, f.Values[k], want)
		}
		if os.Getenv(k) != want {
			t.Fatalf("os.Getenv(%s) = %q, want %q", k, os.Getenv(k), want)
		}
	}
}
