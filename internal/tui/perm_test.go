package tui

import (
	"testing"
	"time"

	"coffin/internal/acp"
)

func TestPermissionIgnoresTypeAhead(t *testing.T) {
	reply := make(chan acp.RequestPermissionOutcome, 1)
	m := Model{permQueue: []*permRequest{{
		shownAt: time.Now(),
		opts:    []acp.PermissionOption{{OptionID: "y", Kind: "allow_once"}},
		reply:   reply,
	}}}
	m.handlePermissionKey("enter")
	if len(reply) != 0 {
		t.Fatal("in-flight enter approved the request")
	}
}
