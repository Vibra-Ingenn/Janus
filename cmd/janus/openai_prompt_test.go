package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInjectJanusDefaultSystemPrompt(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("X-Client-Name", "Janus Test")
	msgs := []oai_message{{Role: "user", Content: "hi"}}
	if !injectJanusDefaultSystemPrompt(req, msgs) {
		t.Fatal("Test tab should get default system prompt")
	}

	req.Header.Set("X-Client-Name", "Vibe Engine")
	if injectJanusDefaultSystemPrompt(req, msgs) {
		t.Fatal("API client must not get default system prompt")
	}

	withSys := []oai_message{{Role: "system", Content: "x"}, {Role: "user", Content: "hi"}}
	if injectJanusDefaultSystemPrompt(req, withSys) {
		t.Fatal("should not inject when system message present")
	}
}
