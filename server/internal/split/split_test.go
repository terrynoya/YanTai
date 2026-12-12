package split

import "testing"

func TestSplitByHeading(t *testing.T) {
	pre := "这段前言需要超过四十字才会单独成为序章，所以再写几句夜色与潮水，垫在第一章标题之前作为序章。"
	parts := Split(pre + "\n\n第一章 登船\n他买了最便宜的票。\n\n第二章 夜航\n船已离岸。")
	if len(parts) != 3 {
		t.Fatalf("got %d parts %#v", len(parts), titles(parts))
	}
	if parts[0].Title != "序章" || parts[1].Title != "第一章 登船" || parts[2].Title != "第二章 夜航" {
		t.Fatalf("titles: %#v", titles(parts))
	}
	if parts[1].Heuristic {
		t.Fatal("heading split should not be heuristic")
	}
}

func TestSplitHeuristic(t *testing.T) {
	var b []rune
	for i := 0; i < 5000; i++ {
		b = append(b, '潮')
		if i%40 == 0 {
			b = append(b, '\n', '\n')
		}
	}
	parts := Split(string(b))
	if len(parts) < 2 {
		t.Fatalf("want packed chapters, got %d", len(parts))
	}
	if !parts[0].Heuristic {
		t.Fatal("expected heuristic mark")
	}
}

func titles(parts []Part) []string {
	s := make([]string, len(parts))
	for i, p := range parts {
		s[i] = p.Title
	}
	return s
}
