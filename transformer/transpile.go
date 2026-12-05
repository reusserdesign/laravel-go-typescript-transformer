package transformer

import (
	"go/types"
	"reflect"
	"slices"
	"strings"

	"github.com/reusserdesign/laravel-go-typescript-transformer/ts"
)

// Context is what a transformer gets with a type: the name and location the
// type will have, and helpers that write Go types as TypeScript.
type Context struct {
	// Name is the TypeScript name for the type: its Go name, or the name
	// its //typescript:transform comment gives.
	Name string
	// Location is where the type goes: its namespace segments with the
	// GlobalNamespaceWriter, or its directory with the ModuleWriter.
	Location []string

	config     *Config
	inProgress map[string]bool
}

func newContext(cfg *Config) *Context {
	return &Context{config: cfg, inProgress: map[string]bool{}}
}

// NullToOptional reports whether Config.NullToOptional is set.
func (c *Context) NullToOptional() bool { return c.config.NullToOptional }

// TypeScript writes a Go type as TypeScript, as encoding/json marshals it:
//
//	bool                       boolean
//	ints, uints and floats     number
//	string                     string
//	[]byte                     string (base64)
//	[]T, [N]T                  T[]
//	map[K]V                    Record<K, V>
//	*T                         T | null
//	any                        any
//	other interfaces           unknown
//	struct { ... }             { ... }
//	type parameter T           T
//
// A named type is replaced when Config.Replacements has its key, and is a
// reference to its TypeScript type when that type is transformed. Otherwise
// it is string when it implements encoding.TextMarshaler, unknown when it is
// a struct or implements json.Marshaler, and else its underlying type.
func (c *Context) TypeScript(t types.Type) ts.Node {
	switch t := t.(type) {
	case *types.Alias:
		return c.TypeScript(types.Unalias(t))
	case *types.Basic:
		return basic(t)
	case *types.Pointer:
		return ts.Nullable(c.TypeScript(t.Elem()))
	case *types.Slice:
		if isByte(t.Elem()) {
			return ts.String
		}

		return ts.Array{Of: c.TypeScript(t.Elem())}
	case *types.Array:
		return ts.Array{Of: c.TypeScript(t.Elem())}
	case *types.Map:
		return ts.Record(c.key(t.Key()), c.TypeScript(t.Elem()))
	case *types.Struct:
		return ts.ObjectLiteral(c.Properties(t, false))
	case *types.Interface:
		if t.Empty() {
			return ts.Any
		}

		return ts.Unknown
	case *types.TypeParam:
		return ts.Identifier(t.Obj().Name())
	case *types.Named:
		return c.named(t)
	default:
		return ts.Unknown
	}
}

func basic(t *types.Basic) ts.Node {
	info := t.Info()
	switch {
	case info&types.IsBoolean != 0:
		return ts.Boolean
	case info&types.IsString != 0:
		return ts.String
	case info&(types.IsInteger|types.IsFloat) != 0:
		return ts.Number
	case t.Kind() == types.UntypedNil:
		return ts.Null
	default:
		return ts.Unknown
	}
}

func isByte(t types.Type) bool {
	b, ok := types.Unalias(t).(*types.Basic)
	if !ok || b.Kind() != types.Uint8 {
		return false
	}
	// A named byte type with marshal methods is encoded element by element.
	if n, ok := t.(*types.Named); ok {
		return !hasMethod(n, "MarshalJSON") && !hasMethod(n, "MarshalText")
	}

	return true
}

// key writes a map's key type: encoding/json writes keys as strings, so
// TypeScript sees string for string kinds and text marshalers, number for
// integers, and the enum's type for a transformed enum.
func (c *Context) key(t types.Type) ts.Node {
	if n, ok := types.Unalias(t).(*types.Named); ok {
		return c.named(n)
	}

	return c.TypeScript(t)
}

func (c *Context) named(n *types.Named) ts.Node {
	key := namedKey(n)
	var args []ts.Node
	if targs := n.TypeArgs(); targs != nil {
		for t := range targs.Types() {
			args = append(args, c.TypeScript(t))
		}
	}
	if r, ok := c.config.Replacements[key]; ok && r != nil {
		return r(args)
	}

	return &ts.Reference{Key: key, Args: args, Fallback: c.fallback(n, key)}
}

// fallback is what a named type writes when it isn't transformed.
func (c *Context) fallback(n *types.Named, key string) ts.Node {
	switch {
	case n.Obj().Pkg() == nil: // error
		return ts.Unknown
	case hasMethod(n, "MarshalJSON"):
		return ts.Unknown
	case hasMethod(n, "MarshalText"):
		return ts.String
	}
	if _, ok := n.Underlying().(*types.Struct); ok {
		return ts.Unknown
	}
	if c.inProgress[key] {
		return ts.Unknown
	}
	c.inProgress[key] = true
	defer delete(c.inProgress, key)

	return c.TypeScript(n.Underlying())
}

func hasMethod(n *types.Named, name string) bool {
	obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(n), true, n.Obj().Pkg(), name)
	_, ok := obj.(*types.Func)

	return ok
}

// field is a struct field as encoding/json sees it.
type field struct {
	name   string
	tagged bool
	index  []int
	typ    types.Type
	omit   bool
	quoted bool
	tag    tsTag
}

// tsTag is a field's typescript struct tag:
//
//	typescript:"-"                          leave the field out
//	typescript:"optional"                   name?: T
//	typescript:"readonly"                   readonly name: T
//	typescript:"type=Record<string, number>" a literal TypeScript type
//
// Options are separated by commas, and type= comes last, since the type may
// contain commas: typescript:"optional,type=Record<string, number>".
type tsTag struct {
	hidden   bool
	optional bool
	readonly bool
	literal  string
}

func parseTSTag(tag string) tsTag {
	var t tsTag
	for tag != "" {
		if lit, ok := strings.CutPrefix(tag, "type="); ok {
			t.literal = strings.TrimSpace(lit)

			break
		}
		var opt string
		opt, tag, _ = strings.Cut(tag, ",")
		switch strings.TrimSpace(opt) {
		case "-":
			t.hidden = true
		case "optional":
			t.optional = true
		case "readonly":
			t.readonly = true
		}
	}

	return t
}

// Properties returns the properties of a struct as encoding/json writes
// them: exported fields under their json tag names, embedded structs'
// fields promoted, and fields tagged json:"-" left out. A field is
// optional with omitempty or omitzero, its typescript tag, allOptional, or
// with Config.NullToOptional when its type includes null.
func (c *Context) Properties(s *types.Struct, allOptional bool) []ts.Property {
	fields := jsonFields(s)
	props := make([]ts.Property, 0, len(fields))
	for _, f := range fields {
		if f.tag.hidden {
			continue
		}
		var typ ts.Node
		switch {
		case f.tag.literal != "":
			typ = ts.Raw(f.tag.literal)
		case f.quoted && quotable(f.typ):
			typ = ts.String
		default:
			typ = c.TypeScript(f.typ)
		}
		p := ts.Property{
			Name:     f.name,
			Type:     typ,
			Optional: allOptional || f.omit || f.tag.optional,
			Readonly: f.tag.readonly,
		}
		if c.config.NullToOptional {
			if u, ok := typ.(ts.Union); ok && slices.Contains(u, ts.Node(ts.Null)) {
				p.Optional = true
				p.Type = withoutNull(u)
			}
		}
		props = append(props, p)
	}

	return props
}

func withoutNull(u ts.Union) ts.Node {
	out := ts.Union{}
	for _, n := range u {
		if n != ts.Node(ts.Null) {
			out = append(out, n)
		}
	}
	if len(out) == 1 {
		return out[0]
	}

	return out
}

// quotable reports whether the json ",string" option applies to t: strings,
// numbers and booleans, and pointers to them.
func quotable(t types.Type) bool {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	b, ok := t.Underlying().(*types.Basic)

	return ok && b.Info()&(types.IsBoolean|types.IsNumeric|types.IsString) != 0
}

// jsonFields ports encoding/json's typeFields to go/types: it walks the
// struct breadth first through embedded structs, and resolves fields with
// the same name the way encoding/json does.
//
// Adapted from encoding/json, Copyright 2010 The Go Authors. All rights
// reserved. Use of this source code is governed by a BSD-style license that
// can be found at https://go.dev/LICENSE.
func jsonFields(s *types.Struct) []field {
	// A level's fields are optional when it is reached through an embedded
	// pointer: encoding/json skips them when the pointer is nil.
	type level struct {
		s        *types.Struct
		index    []int
		optional bool
	}
	current := []level{}
	next := []level{{s: s}}
	visited := map[*types.Struct]bool{}
	count := map[*types.Struct]int{}
	nextCount := map[*types.Struct]int{}
	var fields []field

	for len(next) > 0 {
		current, next = next, current[:0]
		count, nextCount = nextCount, map[*types.Struct]int{}
		for _, l := range current {
			if visited[l.s] {
				continue
			}
			visited[l.s] = true
			for i := range l.s.NumFields() {
				sf := l.s.Field(i)
				rawTag := reflect.StructTag(l.s.Tag(i))
				ft := sf.Type()
				if sf.Embedded() {
					t := ft
					if p, ok := types.Unalias(t).(*types.Pointer); ok {
						t = p.Elem()
					}
					_, isStruct := t.Underlying().(*types.Struct)
					if !sf.Exported() && !isStruct {
						continue
					}
				} else if !sf.Exported() {
					continue
				}
				jsonTag := rawTag.Get("json")
				if jsonTag == "-" {
					continue
				}
				name, opts, _ := strings.Cut(jsonTag, ",")
				if !validTagName(name) {
					name = ""
				}
				index := append(slices.Clip(l.index), i)

				t, viaPointer := ft, false
				if p, ok := types.Unalias(t).(*types.Pointer); ok && sf.Embedded() {
					t, viaPointer = p.Elem(), true
				}
				embedded, isStruct := t.Underlying().(*types.Struct)
				if name != "" || !sf.Embedded() || !isStruct {
					f := field{
						name:   name,
						tagged: name != "",
						index:  index,
						typ:    ft,
						omit:   l.optional || hasOpt(opts, "omitempty") || hasOpt(opts, "omitzero"),
						quoted: hasOpt(opts, "string"),
						tag:    parseTSTag(rawTag.Get("typescript")),
					}
					if f.name == "" {
						f.name = sf.Name()
					}
					fields = append(fields, f)
					if count[l.s] > 1 {
						// Two embedded structs at the same depth: both
						// copies of the field annihilate, as in encoding/json.
						fields = append(fields, fields[len(fields)-1])
					}

					continue
				}
				nextCount[embedded]++
				if nextCount[embedded] == 1 {
					next = append(next, level{s: embedded, index: index, optional: l.optional || viaPointer})
				}
			}
		}
	}

	slices.SortStableFunc(fields, func(a, b field) int {
		if c := strings.Compare(a.name, b.name); c != 0 {
			return c
		}
		if len(a.index) != len(b.index) {
			return len(a.index) - len(b.index)
		}
		if a.tagged != b.tagged {
			if a.tagged {
				return -1
			}

			return 1
		}

		return slices.Compare(a.index, b.index)
	})

	out := fields[:0]
	for advance, i := 0, 0; i < len(fields); i += advance {
		fi := fields[i]
		for advance = 1; i+advance < len(fields); advance++ {
			if fields[i+advance].name != fi.name {
				break
			}
		}
		if advance == 1 {
			out = append(out, fi)

			continue
		}
		if dominant, ok := dominantField(fields[i : i+advance]); ok {
			out = append(out, dominant)
		}
	}
	slices.SortFunc(out, func(a, b field) int { return slices.Compare(a.index, b.index) })

	return out
}

func dominantField(fields []field) (field, bool) {
	if len(fields) > 1 && len(fields[0].index) == len(fields[1].index) && fields[0].tagged == fields[1].tagged {
		return field{}, false
	}

	return fields[0], true
}

func hasOpt(opts, name string) bool {
	for opts != "" {
		var opt string
		opt, opts, _ = strings.Cut(opts, ",")
		if opt == name {
			return true
		}
	}

	return false
}

func validTagName(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		switch {
		case strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", c):
		case !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c > 127):
			return false
		}
	}

	return true
}
