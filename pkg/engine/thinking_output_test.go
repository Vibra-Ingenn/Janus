package engine

import "testing"

func TestSplitCompletionAnswer_thinkingOffPrefix(t *testing.T) {
	r, c, unfin := SplitCompletionAnswer("</think>\n\nOK")
	if unfin || r != "" || c != "OK" {
		t.Fatalf("got r=%q c=%q unfin=%v", r, c, unfin)
	}
}

func TestSplitCompletionAnswer_insideThink(t *testing.T) {
	_, c, unfin := SplitCompletionAnswer("<think>still thinking")
	if !unfin || c != "" {
		t.Fatalf("want unfinished empty content, got c=%q unfin=%v", c, unfin)
	}
}

func TestShortAnswerOK(t *testing.T) {
	if !ShortAnswerOK("OK") || !ShortAnswerOK("Sure, OK.") {
		t.Fatal("expected OK")
	}
	if ShortAnswerOK("") {
		t.Fatal("empty")
	}
}