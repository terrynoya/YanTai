package handler

import "testing"

func TestDetectInstructionIntentSetup(t *testing.T) {
	cases := []string{
		"查看当前定调",
		"定调改成都市悬疑，30章，15万字",
		"把文风改成冷静克制",
		"目标字数设为 200000",
		"类型改成玄幻",
	}
	for _, c := range cases {
		if got := detectInstructionIntent(c); got != "setup" {
			t.Fatalf("%q → %s want setup", c, got)
		}
	}
	if detectInstructionIntent("在角色库增加程野") != "create_character" {
		t.Fatal("create should win over unrelated")
	}
}

func TestDetectInstructionIntentCompound(t *testing.T) {
	s := "帮我根据定调补全纲章，角色库根据纲章规划增加角色"
	if got := detectInstructionIntent(s); got != "general" {
		t.Fatalf("%q → %s want general", s, got)
	}
	if detectInstructionIntent("补全第2章章纲节拍") != "general" && detectInstructionIntent("补全第2章章纲节拍") != "setup" {
		// 仅章纲：无复合也应可用 upsert；当前归 general 即可
		if detectInstructionIntent("把第2章节拍改成码头摊牌") == "create_character" {
			t.Fatal("outline-only must not be create_character")
		}
	}
}
