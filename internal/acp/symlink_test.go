package acp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveRejectsDanglingSymlink(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "new.txt")
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip(err)
	}
	if got, err := ResolveWithinRoot(root, "link"); err == nil {
		t.Fatalf("escape allowed: %s", got)
	}
}
