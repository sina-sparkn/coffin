package styles

import (
	"strings"
	"testing"
)

func TestRenderScrollbarAndAttach(t *testing.T) {
	th := Default()
	if bar := th.RenderScrollbar(10, 10, 0, 10); bar != nil {
		t.Fatalf("expected nil scrollbar when content fits, got %v", bar)
	}
	top := th.RenderScrollbar(40, 10, 0, 8)
	if len(top) != 8 {
		t.Fatalf("expected height 8, got %d", len(top))
	}
	if !strings.Contains(top[0], "┃") || !strings.Contains(top[7], "│") {
		t.Fatalf("expected thumb at top and track at bottom, got %v", top)
	}
	bot := th.RenderScrollbar(40, 10, 30, 8)
	if !strings.Contains(bot[7], "┃") || !strings.Contains(bot[0], "│") {
		t.Fatalf("expected thumb at bottom and track at top, got %v", bot)
	}
	attached := AttachScrollbar([]string{"abc", "def"}, top[:2], 5)
	if len(attached) != 2 || !strings.HasPrefix(attached[0], "abc  ") {
		t.Fatalf("unexpected attached rows: %q", attached)
	}
	// NO_COLOR uses ASCII # and |
	t.Setenv("NO_COLOR", "1")
	nc := Resolve("auto")
	ncBar := nc.RenderScrollbar(20, 5, 0, 4)
	if ncBar[0] != "#" || ncBar[3] != "|" {
		t.Fatalf("expected ASCII scrollbar in NO_COLOR mode, got %v", ncBar)
	}
}
