package config

import "testing"

func TestDraftWithDefaults(t *testing.T) {
	d := Draft{}.WithDefaults(4096)
	if d.MinChars != 400 || d.DefaultChars != 1800 || d.BatchChars != 8000 || d.MaxTokens != 8192 {
		t.Fatalf("%+v", d)
	}
	d = Draft{MinChars: 200, DefaultChars: 900, BatchChars: 5000, MaxTokens: 4096}.WithDefaults(0)
	if d.MinChars != 200 || d.BatchChars != 5000 || d.MaxTokens != 4096 {
		t.Fatalf("%+v", d)
	}
}
