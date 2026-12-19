package handler

import "testing"

func TestDetectInstructionIntentSetup(t *testing.T) {
	cases := []string{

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
	if got := detectInstructionIntent(s); got != "compound" {
		t.Fatalf("%q → %s want compound", s, got)
	}
	if detectInstructionIntent("补全第2章章纲节拍") != "outline" {
		t.Fatal("outline edit routed incorrectly")
	}
}
