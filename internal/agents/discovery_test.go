package agents

import "testing"

func TestFilterFloatsInstalledAndRespectsFlag(t *testing.T) {
	cat := []Agent{
		{Identity: "a", Name: "Alpha", ShortName: "alpha", Description: "first"},
		{Identity: "b", Name: "Beta", ShortName: "beta", Description: "second"},
		{Identity: "c", Name: "Gamma", ShortName: "gamma", Description: "third"},
	}
	avail := map[string]bool{"b": true}

	all := Filter(cat, avail, "", false)
	if len(all) != 3 || all[0].Identity != "b" {
		t.Fatalf("expected ready agent floated first, got %+v", all)
	}

	only := Filter(cat, avail, "", true)
	if len(only) != 1 || only[0].Identity != "b" {
		t.Fatalf("expected only installed agent, got %+v", only)
	}

	custom := Filter(cat, avail, ":my-agent acp", false)
	if len(custom) != 3 {
		t.Fatalf("expected :command query to keep list visible, got %d", len(custom))
	}
}
