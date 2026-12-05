package typescript

import (
	"context"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.laravel.com/console"

	"github.com/reusserdesign/laravel-go-typescript-transformer/transformer"
)

// Transform is the typescript:transform command.
type Transform struct {
	typescript *TypeScript
	paths      []string
	output     string
	format     bool
	watch      bool
	interval   time.Duration
}

// Name implements laravel.Command.
func (*Transform) Name() string { return "typescript:transform" }

// Description implements laravel.Command.
func (*Transform) Description() string { return "Transforms Go types to TypeScript" }

// Signals traps the shutdown signals, so --watch stops between runs.
func (*Transform) Signals() []os.Signal { return console.ShutdownSignals() }

// LongRunning reports that the command may run until stopped, with --watch,
// so it runs without a trace span around its whole lifetime.
func (*Transform) LongRunning() bool { return true }

// Flags implements laravel.Command.
func (t *Transform) Flags(flags *flag.FlagSet) {
	t.paths, t.output, t.format, t.watch, t.interval = nil, "", false, false, time.Second
	flags.Func("path", "A package `pattern` to scan instead of TYPESCRIPT_TRANSFORMER_PATHS, such as ./models (repeatable, or comma-separated)", func(value string) error {
		for p := range strings.SplitSeq(value, ",") {
			if p = strings.TrimSpace(p); p != "" {
				t.paths = append(t.paths, p)
			}
		}

		return nil
	})
	flags.StringVar(&t.output, "output", "", "The `directory` to write to instead of TYPESCRIPT_TRANSFORMER_OUTPUT_DIRECTORY")
	flags.BoolVar(&t.format, "format", false, "Format the written files with Prettier when no formatter is configured")
	flags.BoolVar(&t.watch, "watch", false, "Watch the Go files for changes and transform again")
}

// Run implements laravel.Command.
func (t *Transform) Run(ctx context.Context, c *console.Console) error {
	cfg := t.typescript.config
	if len(t.paths) > 0 {
		cfg.Paths = t.paths
	}
	if t.output != "" {
		cfg.OutputDirectory = t.output
	}
	if t.format && cfg.Formatter == nil {
		f := transformer.PrettierFormatter()
		f.Dir = cfg.Dir
		cfg.Formatter = f
	}
	if err := transform(ctx, c, cfg); err != nil && !t.watch {
		return err
	} else if err != nil {
		c.Error(err.Error())
	}
	if !t.watch {
		return nil
	}
	c.Info("Watching for changes...")
	last := latestChange(cfg)
	ticker := time.NewTicker(t.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-c.Signals:
			c.Info("Stopped watching.")

			return nil
		case <-ticker.C:
		}
		if changed := latestChange(cfg); changed.After(last) {
			last = changed
			if err := transform(ctx, c, cfg); err != nil {
				c.Error(err.Error())
			}
		}
	}
}

func transform(ctx context.Context, c *console.Console, cfg Config) error {
	result, err := transformer.Transform(ctx, cfg)
	if err != nil {
		return err
	}
	for _, key := range result.Missing {
		c.Warnf("%s is referenced but not transformed, so it is written as unknown. Mark it with //typescript:transform, or add a replacement.", key)
	}
	for _, f := range result.Written {
		c.Linef("  %s", relative(cfg.Dir, f))
	}
	for _, f := range result.Deleted {
		c.Linef("  %s (deleted)", relative(cfg.Dir, f))
	}
	switch len(result.Transformed) {
	case 1:
		c.Success("Transformed 1 type.")
	default:
		c.Successf("Transformed %d types.", len(result.Transformed))
	}

	return nil
}

func relative(dir, path string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return path
	}
	if rel, err := filepath.Rel(abs, path); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}

	return path
}

// latestChange returns when a Go file beneath cfg.Dir last changed, skipping
// directories that hold no Go source for the application.
func latestChange(cfg Config) time.Time {
	var latest time.Time
	root := cfg.Dir
	if root == "" {
		root = "."
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", "vendor", ".git", "storage", "public":
				return filepath.SkipDir
			}

			return nil
		}
		if !strings.HasSuffix(path, ".go") && d.Name() != "go.mod" {
			return nil
		}
		if info, err := os.Stat(path); err == nil && info.ModTime().After(latest) {
			latest = info.ModTime()
		}

		return nil
	})

	return latest
}
