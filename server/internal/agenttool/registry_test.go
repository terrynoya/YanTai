package agenttool

import "testing"

func TestRegistryForIntentSetup(t *testing.T) {
	r := New()
	r.Register(Def{
		Name: "get_work_setup", Domain: "setup", Risk: RiskRead,
		Run: func(args map[string]any) Result { return Okf("ok", "{}") },
	})
	r.Register(Def{
		Name: "upsert_work_setup", Domain: "setup", Risk: RiskMutate,
		Run: func(args map[string]any) Result { return Okf("ok", "{}") },
	})
	r.Register(Def{
		Name: "draft_chapter_body", Domain: "body", Risk: RiskDraft,
		Run: func(args map[string]any) Result { return Okf("ok", "{}") },
	})
	r.Register(Def{
		Name: "list_chapters", Domain: "chapter", Risk: RiskRead,
		IntentTags: []string{"setup"},
		Run:        func(args map[string]any) Result { return Okf("ok", "{}") },
	})
	tools := r.ForIntent("setup")
	names := map[string]bool{}
	for _, ttool := range tools {
		names[ttool.Function.Name] = true
	}
	if !names["get_work_setup"] || !names["upsert_work_setup"] {
		t.Fatalf("setup catalog missing setup tools: %v", names)
	}
	if names["draft_chapter_body"] {
		t.Fatal("setup intent should not include draft")
	}
	if !names["list_chapters"] {
		t.Fatal("setup should include list_chapters")
	}
}

func TestRegistryExecUnknown(t *testing.T) {
	r := New()
	out := r.Exec("nope", "{}")
	if out.OK {
		t.Fatal("expected failure")
	}
}
