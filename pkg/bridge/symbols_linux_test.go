//go:build linux

package bridge

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every C symbol the bridge may bind (required + optional alternates).
var bridgeSymbolNames = []string{
	"llama_model_load_from_file",
	"llama_load_model_from_file",
	"llama_model_free",
	"llama_free_model",
	"llama_init_from_model",
	"llama_new_context_with_model",
	"llama_free",
	"llama_model_get_vocab",
	"llama_tokenize",
	"llama_decode",
	"llama_backend_init",
	"llama_backend_free",
	"llama_get_logits_ith",
	"llama_vocab_n_tokens",
	"llama_n_vocab",
	"llama_n_ctx",
	"llama_token_to_piece",
	"llama_vocab_eos",
	"llama_token_eos",
	"llama_vocab_eot",
	"llama_token_eot",
	"llama_kv_cache_clear",
	"llama_get_memory",
	"llama_memory_clear",
	"llama_memory_seq_rm",
	"llama_memory_seq_pos_max",
	"llama_vocab_is_eog",
	"ggml_backend_load_all",
	"llama_model_chat_template",
	"llama_chat_apply_template",
	"llama_model_default_params",
	"llama_context_default_params",
	"llama_sampler_chain_init",
	"llama_sampler_chain_add",
	"llama_sampler_sample",
	"llama_sampler_free",
	"llama_sampler_init_greedy",
	"llama_sampler_init_temp",
	"llama_sampler_init_top_k",
	"llama_sampler_init_top_p",
	"llama_sampler_init_min_p",
	"llama_sampler_init_grammar",
	"llama_sampler_init_dist",
}

func janusLibLinuxDir(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		cand := filepath.Join(dir, "lib", "linux", "libllama.so")
		if _, err := os.Stat(cand); err == nil {
			return filepath.Join(dir, "lib", "linux")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("lib/linux/libllama.so not found from test cwd")
		}
		dir = parent
	}
}

func symbolPresent(handle uintptr, name string) bool {
	var stub func()
	if err := registerSym(&stub, handle, name); err != nil {
		return false
	}
	return true
}

// TestLinuxBridgeSymbolsResolve dlopens bundled libllama.so (no model load) and checks bridge symbols.
func TestLinuxBridgeSymbolsResolve(t *testing.T) {
	libDir := janusLibLinuxDir(t)
	prev := os.Getenv("LD_LIBRARY_PATH")
	os.Setenv("LD_LIBRARY_PATH", libDir+":"+prev)
	t.Cleanup(func() {
		if prev == "" {
			os.Unsetenv("LD_LIBRARY_PATH")
		} else {
			os.Setenv("LD_LIBRARY_PATH", prev)
		}
	})

	libPath := filepath.Join(libDir, "libllama.so")
	handle, err := openLib(libPath)
	if err != nil {
		t.Fatalf("dlopen %s: %v", libPath, err)
	}
	t.Cleanup(func() { _ = closeLib(handle) })

	var found, missing []string
	for _, name := range bridgeSymbolNames {
		if symbolPresent(handle, name) {
			found = append(found, name)
			t.Logf("FOUND  %s", name)
		} else {
			missing = append(missing, name)
			t.Logf("MISSING %s", name)
		}
	}
	t.Logf("summary: %d found, %d missing", len(found), len(missing))

	requiredAny := [][]string{
		{"llama_model_load_from_file", "llama_load_model_from_file"},
		{"llama_model_free", "llama_free_model"},
		{"llama_init_from_model", "llama_new_context_with_model"},
		{"llama_vocab_n_tokens", "llama_n_vocab"},
		{"llama_vocab_eos", "llama_token_eos"},
	}
	for _, group := range requiredAny {
		ok := false
		for _, n := range group {
			if symbolPresent(handle, n) {
				ok = true
				break
			}
		}
		if !ok {
			t.Fatalf("required symbol group missing: %s", strings.Join(group, " | "))
		}
	}

	fmt.Fprintf(os.Stderr, "symbol_resolve: found=%d missing=%d\n", len(found), len(missing))
}