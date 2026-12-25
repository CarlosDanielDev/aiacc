package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOwnerDirProbesInOrder(t *testing.T) {
	home, work := t.TempDir(), t.TempDir()
	seed := func(dir, id string) {
		t.Helper()
		p := filepath.Join(dir, "projects", "proj", id+".jsonl")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	seed(work, "2222bbbb")
	seed(home, "1111aaaa")

	if got := OwnerDir("1111aaaa", []string{home, work}); got != home {
		t.Errorf("OwnerDir = %q, want the default dir that owns it", got)
	}
	if got := OwnerDir("2222bbbb", []string{home, work}); got != work {
		t.Errorf("OwnerDir = %q, want the profile dir that owns it", got)
	}
	if got := OwnerDir("deadbeef", []string{home, work}); got != "" {
		t.Errorf("OwnerDir = %q, want \"\" for an id nobody owns", got)
	}
	// First dir in order wins: the same id under two dirs resolves to the
	// caller's preferred one.
	seed(home, "2222bbbb")
	if got := OwnerDir("2222bbbb", []string{home, work}); got != home {
		t.Errorf("OwnerDir = %q, want the first dir in order to win", got)
	}
}

// An id that is not a transcript name must never become part of a glob.
func TestOwnerDirRefusesHostileIDs(t *testing.T) {
	dirs := []string{t.TempDir()}
	for _, id := range []string{"", "../../etc/passwd", "a*b", "x[0]", "id with space", "a\nb"} {
		if got := OwnerDir(id, dirs); got != "" {
			t.Errorf("OwnerDir(%q) = %q, want \"\"", id, got)
		}
	}
}
