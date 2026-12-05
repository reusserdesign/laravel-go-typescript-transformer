package transformer_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/reusserdesign/laravel-go-typescript-transformer/transformer"
)

// fixtures loads the fixture packages once: type-checking takes a while.
var fixtures = sync.OnceValues(func() (*transformer.Program, error) {
	return transformer.Load(context.Background(), "..", "./internal/fixture/...")
})

func program(t testing.TB) *transformer.Program {
	t.Helper()
	p, err := fixtures()
	if err != nil {
		t.Fatal(err)
	}

	return p
}

// locate drops the fixture prefix, so locations read like an application's.
func locate(pkgPath, mainModule string) []string {
	return transformer.DefaultLocate(strings.TrimPrefix(pkgPath, mainModule+"/internal/fixture/"), "")
}

// run transforms the fixtures with cfg into a temporary directory and
// returns the files written, keyed by their path in it.
func run(t testing.TB, cfg transformer.Config) (map[string]string, *transformer.Result) {
	t.Helper()
	if cfg.OutputDirectory == "" {
		cfg.OutputDirectory = t.TempDir()
	}
	if cfg.Locate == nil {
		cfg.Locate = locate
	}
	if cfg.Replacements == nil {
		cfg.Replacements = transformer.DefaultReplacements()
	}
	result, err := program(t).Transform(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range result.Files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(cfg.OutputDirectory, f)
		files[filepath.ToSlash(rel)] = string(data)
	}

	return files, result
}
