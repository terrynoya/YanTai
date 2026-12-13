package names

import "testing"

func TestFirstRuneOffset(t *testing.T) {
	off := FirstRuneOffset("夜色。沈衡站在灯下。", []string{"沈衡"})
	if off != 3 {
		t.Fatalf("offset=%d", off)
	}
}

func TestRejectSpeechJunk(t *testing.T) {
	text := "不跟她说这些。了看那道光。沈衡道：「风来了。」"
	hits := ExtractMin(text, nil, 10, 1)
	got := map[string]int{}
	for _, h := range hits {
		got[h.Name] = h.Count
	}
	if _, ok := got["不跟她"]; ok {
		t.Fatalf("junk 不跟她: %v", got)
	}
	if _, ok := got["了看那"]; ok {
		t.Fatalf("junk 了看那: %v", got)
	}
	if got["沈衡"] < 1 {
		t.Fatalf("missed 沈衡: %v", got)
	}
}

func TestExtractMinOnce(t *testing.T) {
	hits := ExtractMin("林浅笑道：「灯还亮着。」众人说道：「走吧。」", nil, 10, 1)
	got := map[string]int{}
	for _, h := range hits {
		got[h.Name] = h.Count
	}
	if got["林浅"] < 1 {
		t.Fatalf("hits=%v", got)
	}
	if _, ok := got["众人"]; ok {
		t.Fatal("stopword leaked")
	}
}

func TestModernProseNames(t *testing.T) {
	text := "是程野发来的消息。从程野嘴里说出来。程野没提过这回事。程野没说话。那边有人在说话。有一项不对。有一道浅浅的划痕。明天见面再说，行吗。林晚皱了皱眉。林晚回了个嗯。便签上面是程野的字。他反而皱了皱眉。"
	hits := ExtractMin(text, nil, 20, 1)
	got := map[string]int{}
	for _, h := range hits {
		got[h.Name] = h.Count
	}
	if got["程野"] < 1 || got["林晚"] < 1 {
		t.Fatalf("missed leads: %v", got)
	}
	for _, junk := range []string{"有一", "有人在", "程野没", "见面再", "野嘴里", "是程野", "野发来", "反而"} {
		if _, ok := got[junk]; ok {
			t.Fatalf("junk %s in %v", junk, got)
		}
	}
}

func TestExtractSpeechNames(t *testing.T) {
	text := "沈衡道：「风来了。」沈衡问：「听见了吗？」林浅笑道：「你紧张什么。」林浅说道：「灯还亮着。」众人说道：「走吧。」"
	hits := Extract(text, nil, 10)
	got := map[string]int{}
	for _, h := range hits {
		got[h.Name] = h.Count
	}
	if got["沈衡"] < 2 || got["林浅"] < 2 {
		t.Fatalf("hits=%v", got)
	}
	if _, ok := got["众人"]; ok {
		t.Fatal("stopword leaked")
	}
}

func TestRejectProseFragments(t *testing.T) {
	if LooksLikeName("会儿才") || LooksLikeName("作上") || LooksLikeName("一会儿") {
		t.Fatal("fragment passed LooksLikeName")
	}
	text := "过一会儿才说道：「行。」便签作上的字很淡。程野说道：「嗯。」程野问道：「走？」"
	hits := ExtractMin(text, nil, 20, 1)
	got := map[string]int{}
	for _, h := range hits {
		got[h.Name] = h.Count
	}
	for _, junk := range []string{"会儿才", "作上", "一会儿"} {
		if _, ok := got[junk]; ok {
			t.Fatalf("junk %s in %v", junk, got)
		}
	}
	if got["程野"] < 1 {
		t.Fatalf("missed 程野: %v", got)
	}
}

func TestRejectAdverbsBeforeSpeech(t *testing.T) {
	for _, junk := range []string{"应该", "直接"} {
		if LooksLikeName(junk) {
			t.Fatalf("LooksLikeName(%s)=true", junk)
		}
	}
	text := "应该说：「先走。」直接说：「别吵。」程野说：「行。」程野问：「谁？」"
	hits := ExtractMin(text, nil, 20, 1)
	got := map[string]int{}
	for _, h := range hits {
		got[h.Name] = h.Count
	}
	for _, junk := range []string{"应该", "直接"} {
		if _, ok := got[junk]; ok {
			t.Fatalf("junk %s in %v", junk, got)
		}
	}
	if got["程野"] < 1 {
		t.Fatalf("missed 程野: %v", got)
	}
}

func TestRejectOfficeNounsAndMotion(t *testing.T) {
	for _, junk := range []string{"探出头", "公司", "咖啡"} {
		if LooksLikeName(junk) {
			t.Fatalf("LooksLikeName(%s)=true", junk)
		}
	}
	text := "门缝里探出头说：「谁？」是公司的安排。是咖啡的味道。林晚的字很淡。林晚发来消息。程野没说话。程野皱了皱眉。"
	hits := ExtractMin(text, nil, 20, 1)
	got := map[string]int{}
	for _, h := range hits {
		got[h.Name] = h.Count
	}
	for _, junk := range []string{"探出头", "公司", "咖啡"} {
		if _, ok := got[junk]; ok {
			t.Fatalf("junk %s in %v", junk, got)
		}
	}
	if got["林晚"] < 1 || got["程野"] < 1 {
		t.Fatalf("missed leads: %v", got)
	}
}
