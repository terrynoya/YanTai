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
