package transformer

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/reusserdesign/laravel-go-typescript-transformer/ts"
)

// File is a file a [Writer] produces, with a path relative to the output
// directory.
type File struct {
	Path     string
	Contents string
}

// Writer lays transformed types out in files, after the PHP Writer.
type Writer interface {
	Write(items []*Transformed) ([]File, error)
}

// GlobalNamespaceWriter writes every type to one declaration file, in
// global namespaces named after their locations, after the PHP
// GlobalNamespaceWriter:
//
//	declare namespace models {
//	    export type User = {
//	        id: number;
//	    };
//	}
//
// Types refer to each other by qualified name, such as models.User, so the
// file needs no imports: TypeScript sees the namespaces once tsconfig.json
// includes the file. Native enums in a declaration file are types only;
// use the ModuleWriter for enums with values at run time.
type GlobalNamespaceWriter struct {
	// Path is the file's path, types.d.ts if empty. A path without the
	// .d.ts extension gets it.
	Path string
}

// Write implements [Writer].
func (w GlobalNamespaceWriter) Write(items []*Transformed) ([]File, error) {
	if err := checkDuplicates(items, true); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, item := range items {
		names[item.Key] = strings.Join(append(slices.Clone(item.Location), item.Name), ".")
	}
	c := &ts.Context{Resolve: mapResolver(names)}
	root := splitByLocation(items)
	var b strings.Builder
	for _, item := range root.items {
		// At the top of a declaration file, export would make the file a
		// module and hide its namespaces.
		prefix := ""
		if _, ok := item.Node.(ts.Enum); ok {
			prefix = "declare "
		}
		b.WriteString(prefix + item.Node.Write(c) + "\n")
	}
	for _, child := range root.children {
		b.WriteString("declare ")
		writeNamespace(&b, c, child)
	}

	return []File{{Path: declarationPath(w.Path), Contents: b.String()}}, nil
}

func writeNamespace(b *strings.Builder, c *ts.Context, l *location) {
	pad := strings.Repeat(ts.IndentString, c.Indent)
	b.WriteString("namespace " + l.name + " {\n")
	c.Indent++
	inner := pad + ts.IndentString
	for _, item := range l.items {
		b.WriteString(inner + declaration(c, item) + "\n")
	}
	for _, child := range l.children {
		b.WriteString(inner)
		writeNamespace(b, c, child)
	}
	c.Indent--
	b.WriteString(pad + "}\n")
}

func declaration(c *ts.Context, item *Transformed) string {
	out := item.Node.Write(c)
	if item.Export {
		out = "export " + out
	}

	return out
}

func declarationPath(p string) string {
	if p == "" {
		return "types.d.ts"
	}
	if strings.HasSuffix(p, ".d.ts") {
		return p
	}

	return strings.TrimSuffix(p, path.Ext(p)) + ".d.ts"
}

// FlatModuleWriter writes every type to one module, without namespaces,
// after the PHP FlatModuleWriter. Two types with the same name are an
// error.
type FlatModuleWriter struct {
	// Path is the file's path, types.ts if empty.
	Path string
}

// Write implements [Writer].
func (w FlatModuleWriter) Write(items []*Transformed) ([]File, error) {
	if err := checkDuplicates(items, false); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, item := range items {
		names[item.Key] = item.Name
	}
	c := &ts.Context{Resolve: mapResolver(names)}
	sorted := slices.Clone(items)
	slices.SortStableFunc(sorted, func(a, b *Transformed) int { return strings.Compare(a.Name, b.Name) })
	var b strings.Builder
	for _, item := range sorted {
		b.WriteString(declaration(c, item) + "\n")
	}

	return []File{{Path: cmpOr(w.Path, "types.ts"), Contents: b.String()}}, nil
}

// ModuleWriter writes a module for each location, importing the types it
// refers to from the others, after the PHP ModuleWriter. The types in
// app/models go to types/models/index.ts.
type ModuleWriter struct {
	// Path is the directory beneath the output directory that modules are
	// written in: types if empty, or the output directory itself with ".".
	Path string
	// ModuleFilename is each module's file name, index.ts if empty.
	ModuleFilename string
}

func (w ModuleWriter) filePath(loc []string) string {
	segments := append([]string{cmpOr(w.Path, "types")}, loc...)

	return path.Join(append(segments, cmpOr(w.ModuleFilename, "index.ts"))...)
}

// Write implements [Writer].
func (w ModuleWriter) Write(items []*Transformed) ([]File, error) {
	if err := checkDuplicates(items, true); err != nil {
		return nil, err
	}
	byKey := map[string]*Transformed{}
	for _, item := range items {
		byKey[item.Key] = item
	}
	var files []File
	var walk func(l *location)
	walk = func(l *location) {
		if len(l.items) > 0 {
			files = append(files, w.module(l, byKey))
		}
		for _, child := range l.children {
			walk(child)
		}
	}
	walk(splitByLocation(items))

	return files, nil
}

type importedName struct {
	name, alias string
	value       bool
}

func (w ModuleWriter) module(l *location, byKey map[string]*Transformed) File {
	current := w.filePath(l.path)
	names := map[string]string{}
	used := map[string]bool{}
	for _, item := range l.items {
		names[item.Key] = item.Name
		used[item.Name] = true
	}
	var importPaths []string
	imports := map[string][]*importedName{}
	for _, item := range l.items {
		for _, key := range references(item.Node, byKey) {
			ref, ok := byKey[key]
			if _, done := names[key]; !ok || done || !ref.Export {
				continue
			}
			from := relativePath(current, w.filePath(ref.Location))
			if from == "" {
				names[key] = ref.Name

				continue
			}
			imported := &importedName{name: ref.Name}
			_, imported.value = ref.Node.(ts.Enum)
			alias := ref.Name
			if used[alias] {
				alias = ref.Name + "Import"
				for n := 2; used[alias]; n++ {
					alias = fmt.Sprintf("%sImport%d", ref.Name, n)
				}
				imported.alias = alias
			}
			used[alias] = true
			names[key] = alias
			if imports[from] == nil {
				importPaths = append(importPaths, from)
			}
			imports[from] = append(imports[from], imported)
		}
	}
	c := &ts.Context{Resolve: mapResolver(names)}
	var b strings.Builder
	for _, from := range importPaths {
		parts := make([]string, len(imports[from]))
		for i, n := range imports[from] {
			part := n.name
			if !n.value {
				part = "type " + part
			}
			if n.alias != "" {
				part += " as " + n.alias
			}
			parts[i] = part
		}
		b.WriteString("import { " + strings.Join(parts, ", ") + " } from " + ts.Quote(from) + ";\n")
	}
	for _, item := range l.items {
		b.WriteString(declaration(c, item) + "\n")
	}

	return File{Path: current, Contents: b.String()}
}

// relativePath returns the import path of module to from module from, such
// as ../models for types/models/index.ts from types/http/index.ts, or ""
// for the same module. It ports the PHP ResolveRelativePathAction.
func relativePath(from, to string) string {
	fromIsFile := strings.Contains(path.Base(from), ".")
	toIsFile := strings.Contains(path.Base(to), ".")
	fromSegments := pathSegments(from, fromIsFile)
	toSegments := pathSegments(to, toIsFile)
	if slices.Equal(fromSegments, toSegments) {
		return ""
	}
	if fromIsFile {
		fromSegments = fromSegments[:len(fromSegments)-1]
	}
	if toIsFile && toSegments[len(toSegments)-1] == "index" {
		toSegments = toSegments[:len(toSegments)-1]
	}
	if slices.Equal(fromSegments, toSegments) {
		return ""
	}
	common := 0
	for common < min(len(fromSegments), len(toSegments)) && fromSegments[common] == toSegments[common] {
		common++
	}
	var rel []string
	for range len(fromSegments) - common {
		rel = append(rel, "..")
	}
	if len(rel) == 0 && common < len(toSegments) {
		rel = append(rel, ".")
	}
	suffixed := common < len(toSegments)
	rel = append(rel, toSegments[common:]...)
	out := strings.Join(rel, "/")
	if !suffixed {
		out += "/"
	}

	return out
}

func pathSegments(p string, isFile bool) []string {
	segments := strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' })
	if isFile && len(segments) > 0 {
		last := segments[len(segments)-1]
		// The file name without its extensions, so index.d.ts is index.
		if i := strings.IndexByte(last, '.'); i > 0 {
			last = last[:i]
		}
		segments[len(segments)-1] = last
	}

	return segments
}

// location is a node of the tree of locations that items are written in.
type location struct {
	name     string
	path     []string
	items    []*Transformed
	children []*location
}

func splitByLocation(items []*Transformed) *location {
	root := &location{}
	index := map[string]*location{"": root}
	for _, item := range items {
		current := root
		for i := range item.Location {
			key := strings.Join(item.Location[:i+1], "\x00")
			next, ok := index[key]
			if !ok {
				next = &location{name: item.Location[i], path: slices.Clone(item.Location[:i+1])}
				index[key] = next
				current.children = append(current.children, next)
			}
			current = next
		}
		current.items = append(current.items, item)
	}
	var sortTree func(l *location)
	sortTree = func(l *location) {
		slices.SortStableFunc(l.items, func(a, b *Transformed) int { return strings.Compare(a.Name, b.Name) })
		slices.SortFunc(l.children, func(a, b *location) int { return strings.Compare(a.name, b.name) })
		for _, child := range l.children {
			sortTree(child)
		}
	}
	sortTree(root)

	return root
}

// references returns the keys of the transformed types a node refers to,
// in order of first appearance.
func references(n ts.Node, byKey map[string]*Transformed) []string {
	var keys []string
	seen := map[string]bool{}
	known := func(key string) bool { _, ok := byKey[key]; return ok }
	walkReferences(n, known, func(r *ts.Reference) {
		if known(r.Key) && !seen[r.Key] {
			seen[r.Key] = true
			keys = append(keys, r.Key)
		}
	})

	return keys
}

// walkReferences calls visit for each reference beneath n that is written:
// a known reference's type arguments are walked, and an unknown one's
// fallback, since that is what it writes.
func walkReferences(n ts.Node, known func(string) bool, visit func(*ts.Reference)) {
	if n == nil {
		return
	}
	if r, ok := n.(*ts.Reference); ok {
		visit(r)
		if known(r.Key) {
			for _, arg := range r.Args {
				walkReferences(arg, known, visit)
			}
		} else {
			walkReferences(r.Fallback, known, visit)
		}

		return
	}
	if p, ok := n.(ts.Parent); ok {
		for _, child := range p.Children() {
			walkReferences(child, known, visit)
		}
	}
}

func checkDuplicates(items []*Transformed, perLocation bool) error {
	seen := map[string]*Transformed{}
	for _, item := range items {
		key := item.Name
		if perLocation {
			key = strings.Join(item.Location, ".") + "." + item.Name
		}
		if other, ok := seen[key]; ok {
			return fmt.Errorf("typescript: %s and %s are both written as %s; rename one with //typescript:transform name=", other.Key, item.Key, strings.TrimPrefix(key, "."))
		}
		seen[key] = item
	}

	return nil
}

func mapResolver(names map[string]string) ts.Resolver {
	return func(key string) (string, bool) {
		name, ok := names[key]

		return name, ok
	}
}

func cmpOr(s, fallback string) string {
	if s == "" {
		return fallback
	}

	return s
}
