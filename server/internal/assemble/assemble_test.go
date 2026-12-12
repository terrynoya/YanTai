package assemble

import (
	"strings"
	"testing"

	"noveleditor/server/internal/model"
)

func TestMessagesIncludesCitedRoleNotFutureHint(t *testing.T) {
	msgs := Messages(Input{
		Work:    model.Work{Title: "试作", Genre: "玄幻"},
		Chapter: &model.Chapter{Idx: 2, Title: "夜航", Body: "船已离岸。"},
		PrevChapter: &model.Chapter{Idx: 1, Title: "登船", Body: "他买了最便宜的票。"},
		Characters: []model.Character{
			{ID: "c1", Name: "沈衡", Role: "灯塔守夜人", Bio: "左手缺半截小指。", FrozenJSON: `["左手缺指"]`},
		},
		Relations:   []model.Relation{{FromID: "c1", ToID: "c1", Kind: "自持"}},
		Instruction: "扩写风声",
		MaxChars:    800,
		Ledger:      []Fact{{Name: "沈衡", Text: "出场", From: 1}},
	})
	if len(msgs) != 2 {
		t.Fatalf("want 2 messages, got %d", len(msgs))
	}
	blob := msgs[0].Content + msgs[1].Content
	for _, want := range []string{"沈衡", "左手缺指", "第 2 章", "确认章", "扩写风声", "已入账事实"} {
		if !strings.Contains(blob, want) {
			t.Fatalf("assembled prompt missing %q", want)
		}
	}
}
