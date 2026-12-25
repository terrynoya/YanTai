package textdiff

import "testing"

func TestParagraphsDetectReplace(t *testing.T) {
	spans := Paragraphs("昨夜灯塔。\n他没有回头。", "昨夜灯塔。\n他回头看了一眼。")
	var kinds []string
	for _, s := range spans {
		kinds = append(kinds, s.Kind)
	}
	if len(spans) < 2 {
		t.Fatalf("spans %+v", spans)
	}
	hasDel, hasAdd := false, false
	for _, s := range spans {
		if s.Kind == "del" && s.Text == "他没有回头。" {
			hasDel = true
		}
		if s.Kind == "add" && s.Text == "他回头看了一眼。" {
			hasAdd = true
		}
	}
	if !hasDel || !hasAdd {
		t.Fatalf("want del+add, got %+v kinds %v", spans, kinds)
	}
}

func TestParagraphsIdentical(t *testing.T) {
	spans := Paragraphs("同一段", "同一段")
	if len(spans) != 1 || spans[0].Kind != "equal" {
		t.Fatalf("%+v", spans)
	}
}
