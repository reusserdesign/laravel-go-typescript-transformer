package transformer

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/reusserdesign/laravel-go-typescript-transformer/ts"
)

// ManifestFile is the name of the manifest kept in the output directory.
const ManifestFile = "typescript-transformer-manifest.json"

// Result reports what a run did.
type Result struct {
	// Transformed are the types written, sorted by key.
	Transformed []*Transformed
	// Files are the absolute paths of every file the writer produced.
	Files []string
	// Written are the files that changed and were written.
	Written []string
	// Deleted are files from an earlier run that the writer no longer
	// produces.
	Deleted []string
	// Missing are the keys of types that transformed types refer to but
	// that were not transformed or replaced, so they were written as
	// their fallback, such as unknown.
	Missing []string
}

// Transform loads the packages in cfg.Paths and the registered types'
// packages, transforms them, and writes the result.
func Transform(ctx context.Context, cfg Config) (*Result, error) {
	registered, err := registrations(cfg.Types)
	if err != nil {
		return nil, err
	}
	patterns := slices.Clone(cfg.Paths)
	for _, r := range registered {
		if !slices.Contains(patterns, r.pkg) {
			patterns = append(patterns, r.pkg)
		}
	}
	program, err := Load(ctx, cfg.Dir, patterns...)
	if err != nil {
		return nil, err
	}

	return program.Transform(ctx, cfg)
}

// Transform transforms the program's types with cfg and writes the result.
// cfg.Dir and cfg.Paths are ignored: the program is already loaded.
func (p *Program) Transform(ctx context.Context, cfg Config) (*Result, error) {
	items, missing, err := p.Collect(cfg)
	if err != nil {
		return nil, err
	}
	writer := cfg.Writer
	if writer == nil {
		writer = GlobalNamespaceWriter{}
	}
	files, err := writer.Write(items)
	if err != nil {
		return nil, err
	}
	result := &Result{Transformed: items, Missing: missing}
	if err := write(cfg, files, result); err != nil {
		return nil, err
	}
	if cfg.Formatter != nil && len(result.Written) > 0 {
		if err := cfg.Formatter.Format(ctx, result.Written); err != nil {
			return result, err
		}
	}

	return result, nil
}

// Collect transforms the program's types with cfg without writing them. It
// returns the types to write, sorted by key, and the keys of referenced
// types that are missing.
func (p *Program) Collect(cfg Config) ([]*Transformed, []string, error) {
	registered, err := registrations(cfg.Types)
	if err != nil {
		return nil, nil, err
	}
	candidates, err := p.candidates(registered)
	if err != nil {
		return nil, nil, err
	}
	transformers := cfg.Transformers
	if transformers == nil {
		transformers = DefaultTransformers(cfg.NativeEnums)
	}
	locate := cfg.Locate
	if locate == nil {
		locate = DefaultLocate
	}

	var items []*Transformed
	for _, t := range candidates {
		if t.Directive.Hidden {
			continue
		}
		c := newContext(&cfg)
		c.Name = cmpOr(t.Directive.Name, t.Name())
		c.Location = locate(t.Object.Pkg().Path(), p.mainModule)
		if t.Directive.Location != "" {
			c.Location = strings.Split(t.Directive.Location, ".")
		}
		for _, tr := range transformers {
			item, err := tr.Transform(c, t)
			if err != nil {
				return nil, nil, fmt.Errorf("typescript: transforming %s: %w", t.Key(), err)
			}
			if item != nil {
				items = append(items, item)

				break
			}
		}
	}
	for _, provider := range cfg.Providers {
		provided, err := provider.Provide(newContext(&cfg))
		if err != nil {
			return nil, nil, err
		}
		items = append(items, provided...)
	}

	items, missing := prune(items)
	slices.SortStableFunc(items, func(a, b *Transformed) int { return strings.Compare(a.Key, b.Key) })

	return items, missing, nil
}

// prune drops the items written only if referenced that nothing written
// refers to, and returns the keys of references nothing resolves.
func prune(items []*Transformed) ([]*Transformed, []string) {
	byKey := map[string]*Transformed{}
	for _, item := range items {
		if _, dup := byKey[item.Key]; !dup || !item.OnlyIfReferenced {
			byKey[item.Key] = item
		}
	}
	keep := map[string]bool{}
	missing := map[string]bool{}
	var queue []*Transformed
	for _, item := range byKey {
		if !item.OnlyIfReferenced {
			keep[item.Key] = true
			queue = append(queue, item)
		}
	}
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]
		walkReferences(item.Node, func(key string) bool { _, ok := byKey[key]; return ok }, func(r *ts.Reference) {
			ref, ok := byKey[r.Key]
			if !ok {
				// Builtins such as error have no package, and nothing to mark.
				if strings.Contains(r.Key, ".") && (r.Fallback == nil || r.Fallback == ts.Node(ts.Unknown)) {
					missing[r.Key] = true
				}

				return
			}
			if !keep[r.Key] {
				keep[r.Key] = true
				queue = append(queue, ref)
			}
		})
	}
	var out []*Transformed
	for _, item := range items {
		if keep[item.Key] && byKey[item.Key] == item {
			out = append(out, item)
		}
	}

	return out, slices.Sorted(maps.Keys(missing))
}

// DefaultLocate places a package's types at its import path relative to the
// main module, split at slashes, with characters TypeScript doesn't allow
// in names replaced by underscores: app/http/requests is http.requests. A
// package outside the main module uses its whole import path.
func DefaultLocate(pkgPath, mainModule string) []string {
	rel := pkgPath
	if mainModule != "" {
		if pkgPath == mainModule {
			return nil
		}
		if r, ok := strings.CutPrefix(pkgPath, mainModule+"/"); ok {
			rel = r
		}
	}
	segments := strings.Split(rel, "/")
	for i, s := range segments {
		segments[i] = strings.Map(func(r rune) rune {
			if r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r) {
				return r
			}

			return '_'
		}, s)
		if s := segments[i]; s != "" && unicode.IsDigit(rune(s[0])) {
			segments[i] = "_" + s
		}
	}

	return segments
}

func registrations(values []any) (map[string]Registration, error) {
	out := map[string]Registration{}
	for _, v := range values {
		r, ok := registrationOf(v)
		if !ok {
			return nil, fmt.Errorf("typescript: can't register %T: register a value of a named type, such as models.User{}", v)
		}
		if prev, ok := out[r.key]; ok && r.values == nil {
			r.values = prev.values
		}
		out[r.key] = r
	}

	return out, nil
}

// write writes the files that changed into the output directory, and keeps
// the manifest when cfg.Manifest is set, after the PHP WriteFilesAction.
func write(cfg Config, files []File, result *Result) error {
	dir := cfg.OutputDirectory
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(cmpOr(cfg.Dir, "."), dir)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	manifestPath := filepath.Join(dir, ManifestFile)
	var old map[string]string
	if cfg.Manifest {
		if data, err := os.ReadFile(manifestPath); err == nil {
			_ = json.Unmarshal(data, &old)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	manifest := map[string]string{}
	for _, f := range files {
		full := filepath.Join(dir, filepath.FromSlash(f.Path))
		sum := md5.Sum([]byte(f.Contents))
		hash := hex.EncodeToString(sum[:])
		manifest[f.Path] = hash
		result.Files = append(result.Files, full)
		if old != nil && old[f.Path] == hash {
			if _, err := os.Stat(full); err == nil {
				continue
			}
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(f.Contents), 0o644); err != nil {
			return err
		}
		result.Written = append(result.Written, full)
	}
	if !cfg.Manifest {
		return nil
	}
	for _, stale := range slices.Sorted(maps.Keys(old)) {
		if _, ok := manifest[stale]; ok {
			continue
		}
		full := filepath.Join(dir, filepath.FromSlash(stale))
		if err := os.Remove(full); err == nil {
			result.Deleted = append(result.Deleted, full)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if maps.Equal(old, manifest) {
		return nil
	}
	data, err := json.MarshalIndent(manifest, "", "    ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	return os.WriteFile(manifestPath, data, 0o644)
}
