package handler

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDensifyRailLongChapter(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 40; i++ {
		b.WriteString("这是第")
		b.WriteString(itoa(i + 1))
		b.WriteString("段。码头的风很硬，文件袋还没拆开，两人谁也不先开口。\n\n")
	}
	body := b.String()
	length := utf8.RuneCountInString(body)
	if length < 1000 {
		t.Fatalf("fixture too short: %d", length)
	}
	seed := []railNode{
		{ID: "ev:1", Kind: "event", Title: "开场", Offset: 3},
		{ID: "ap:1", Kind: "appearance", Title: "程野出场", Offset: 168},
	}
	nodes := densifyRail(body, seed, length)
	if len(nodes) < 8 {
		t.Fatalf("want denser rail, got %d nodes", len(nodes))
	}
	if len(nodes) > 40 {
		t.Fatalf("too many nodes: %d", len(nodes))
	}
	// 语义点应仍在
	kinds := map[string]bool{}
	for _, n := range nodes {
		kinds[n.Kind] = true
	}
	if !kinds["event"] {
		t.Fatalf("event dropped: %+v", nodes)
	}
}

func TestRailTargetCount(t *testing.T) {
	if railTargetCount(16889) < 20 {
		t.Fatalf("16k chapter target too small: %d", railTargetCount(16889))
	}
}
