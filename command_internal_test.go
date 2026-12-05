package typescript

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLatestChangeLooksAtGoFilesOnly(t *testing.T) {
	dir := t.TempDir()
	touch := func(name string, at time.Time) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	touch("models/user.go", base)
	touch("node_modules/pkg/x.go", base.Add(time.Hour))
	touch("resources/types/generated.d.ts", base.Add(2*time.Hour))
	if got := latestChange(Config{Dir: dir}); !got.Equal(base) {
		t.Fatalf("got %v, want %v", got, base)
	}
	touch("go.mod", base.Add(3*time.Hour))
	if got := latestChange(Config{Dir: dir}); !got.Equal(base.Add(3 * time.Hour)) {
		t.Fatalf("go.mod not watched: %v", got)
	}
}

func TestRelative(t *testing.T) {
	abs, _ := filepath.Abs("x")
	if got := relative(".", abs); got != "x" {
		t.Errorf("got %q", got)
	}
	if got := relative(".", "/elsewhere/y"); got != "/elsewhere/y" {
		t.Errorf("got %q", got)
	}
}
