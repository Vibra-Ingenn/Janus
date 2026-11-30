package discover

import "testing"

func TestLoadRecommendedEmbedded(t *testing.T) {
	doc, err := LoadRecommended()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Tasks["chat"]) == 0 {
		t.Fatal("expected chat picks in embedded recommended.json")
	}
}