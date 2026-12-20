package agents

import "testing"

func TestCatalogAndFind(t *testing.T) {
	cat := Catalog()
	if len(cat) != 22 {
		t.Fatalf("expected 22 bundled agents, got %d", len(cat))
	}
	seen := make(map[string]bool)
	for _, a := range cat {
		if a.Identity == "" || a.Name == "" || a.ShortName == "" || a.Command == "" {
			t.Fatalf("incomplete agent entry: %+v", a)
		}
		if seen[a.Identity] {
			t.Fatalf("duplicate identity: %s", a.Identity)
		}
		seen[a.Identity] = true
	}

	if got, ok := Find("agy"); !ok || got.Identity != "antigravity.google" {
		t.Fatalf("Find(agy) failed: %+v, %v", got, ok)
	}
	if got, ok := Find("antigravity"); !ok || got.Command != "agy acp" {
		t.Fatalf("Find(antigravity) failed: %+v, %v", got, ok)
	}
	if got, ok := Find("claude"); !ok || got.Identity != "claude.com" {
		t.Fatalf("Find(claude) failed: %+v, %v", got, ok)
	}
	if got, ok := Find("OPENCODE.AI"); !ok || got.ShortName != "opencode" {
		t.Fatalf("Find(OPENCODE.AI) failed: %+v, %v", got, ok)
	}
	if _, ok := Find("nonexistent-agent"); ok {
		t.Fatal("expected Find(nonexistent-agent) to return false")
	}

	c := Custom("my-agent --stdio")
	if c.Command != "my-agent --stdio" || c.ShortName != "my-agent" {
		t.Fatalf("unexpected custom agent: %+v", c)
	}
}
