// Package ts holds the TypeScript nodes that transformers build and writers
// write, after spatie/typescript-transformer's TypeScriptNodes. A node writes
// itself through a [Context], which indents nested blocks and resolves
// [Reference] nodes to the names that the writer gave the types they point
// to.
package ts

import (
	"regexp"
	"strconv"
	"strings"
)

// Node is a piece of TypeScript: a type, a property or a declaration.
type Node interface {
	// Write returns the node's TypeScript.
	Write(c *Context) string
}

// Parent is implemented by nodes that contain other nodes, so [Walk] can
// visit them. Every composite node in this package implements it.
type Parent interface {
	Children() []Node
}

// Resolver names the type that a [Reference] points to. It returns false
// when the type was not transformed.
type Resolver func(key string) (name string, ok bool)

// Context carries what nodes need while they are written: how deep the
// current block is indented, and how references resolve.
type Context struct {
	// Indent is the current indentation depth, in steps of [IndentString].
	Indent int
	// Resolve names referenced types. A nil Resolve leaves every reference
	// unresolved, so each writes its fallback.
	Resolve Resolver
}

// IndentString is one step of indentation.
const IndentString = "    "

func (c *Context) pad(extra int) string {
	return strings.Repeat(IndentString, c.Indent+extra)
}

// Write writes n with an empty context, which resolves no references.
func Write(n Node) string {
	return n.Write(&Context{})
}

// Walk calls visit for n and then for every node beneath it, depth first.
func Walk(n Node, visit func(Node)) {
	if n == nil {
		return
	}
	visit(n)
	if p, ok := n.(Parent); ok {
		for _, child := range p.Children() {
			Walk(child, visit)
		}
	}
}

// Keyword is a built-in TypeScript type written as is.
type Keyword string

// The TypeScript keyword types.
const (
	String    Keyword = "string"
	Number    Keyword = "number"
	Boolean   Keyword = "boolean"
	Any       Keyword = "any"
	Unknown   Keyword = "unknown"
	Null      Keyword = "null"
	Undefined Keyword = "undefined"
	Never     Keyword = "never"
	Void      Keyword = "void"
	Object    Keyword = "object"
)

// Write implements [Node].
func (k Keyword) Write(*Context) string { return string(k) }

// Raw is TypeScript written exactly as given, such as a literal type from a
// struct tag or a replacement.
type Raw string

// Write implements [Node].
func (r Raw) Write(*Context) string { return string(r) }

// Identifier is a name, such as a type parameter.
type Identifier string

// Write implements [Node].
func (i Identifier) Write(*Context) string { return string(i) }

// Literal is a literal type: a string, a number or a boolean.
type Literal struct {
	Value any
}

// Write implements [Node].
func (l Literal) Write(*Context) string {
	return Quote(l.Value)
}

// Quote writes v as a TypeScript literal: strings in single quotes,
// numbers and booleans as they are, and nil as null.
func Quote(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case string:
		return "'" + literalEscaper.Replace(v) + "'"
	case bool:
		return strconv.FormatBool(v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case uint64:
		return strconv.FormatUint(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64)
	case interface{ String() string }:
		return Quote(v.String())
	default:
		return "unknown"
	}
}

var literalEscaper = strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\n", `\n`, "\r", `\r`, "\t", `\t`)

var identifierPattern = regexp.MustCompile(`^[a-zA-Z_$][a-zA-Z0-9_$]*$`)

// IsIdentifier reports whether name may be written without quotes as a
// property name.
func IsIdentifier(name string) bool {
	return identifierPattern.MatchString(name)
}

// Array is an array of its element type, written T[].
type Array struct {
	Of Node
}

// Write implements [Node].
func (a Array) Write(c *Context) string {
	if a.Of == nil {
		return "Array<any>"
	}
	inner := a.Of.Write(c)
	switch a.Of.(type) {
	case Union, Intersection:
		inner = "(" + inner + ")"
	}
	if r, ok := a.Of.(*Reference); ok && r.isCompound(c) {
		inner = "(" + inner + ")"
	}

	return inner + "[]"
}

// Children implements [Parent].
func (a Array) Children() []Node { return []Node{a.Of} }

// Tuple is a fixed list of types, written [A, B].
type Tuple []Node

// Write implements [Node].
func (t Tuple) Write(c *Context) string {
	return "[" + join(c, t, ", ") + "]"
}

// Children implements [Parent].
func (t Tuple) Children() []Node { return t }

// Union is a union of types, written A | B. Writing it drops repeated
// members.
type Union []Node

// Write implements [Node].
func (u Union) Write(c *Context) string {
	return joinUnique(c, u, " | ")
}

// Children implements [Parent].
func (u Union) Children() []Node { return u }

// Intersection is an intersection of types, written A & B.
type Intersection []Node

// Write implements [Node].
func (i Intersection) Write(c *Context) string {
	return joinUnique(c, i, " & ")
}

// Children implements [Parent].
func (i Intersection) Children() []Node { return i }

// Generic is a generic type with its arguments, such as Record<string, T>.
type Generic struct {
	Type Node
	Args []Node
}

// Write implements [Node].
func (g Generic) Write(c *Context) string {
	return g.Type.Write(c) + "<" + join(c, g.Args, ", ") + ">"
}

// Children implements [Parent].
func (g Generic) Children() []Node { return append([]Node{g.Type}, g.Args...) }

// Record returns Record<key, value>.
func Record(key, value Node) Generic {
	return Generic{Type: Identifier("Record"), Args: []Node{key, value}}
}

// Nullable returns n | null.
func Nullable(n Node) Node {
	if u, ok := n.(Union); ok {
		return append(append(Union{}, u...), Null)
	}

	return Union{n, Null}
}

// Property is a property of an object or interface.
type Property struct {
	Name     string
	Type     Node
	Optional bool
	Readonly bool
}

// Write implements [Node].
func (p Property) Write(c *Context) string {
	var b strings.Builder
	if p.Readonly {
		b.WriteString("readonly ")
	}
	if IsIdentifier(p.Name) {
		b.WriteString(p.Name)
	} else {
		b.WriteString(Quote(p.Name))
	}
	if p.Optional {
		b.WriteByte('?')
	}
	b.WriteString(": ")
	b.WriteString(p.Type.Write(c))

	return b.String()
}

// Children implements [Parent].
func (p Property) Children() []Node { return []Node{p.Type} }

// ObjectLiteral is an object type with properties, written over several
// lines. Without properties it is written object.
type ObjectLiteral []Property

// Write implements [Node].
func (o ObjectLiteral) Write(c *Context) string {
	if len(o) == 0 {
		return "object"
	}

	return "{\n" + properties(c, o) + c.pad(0) + "}"
}

// Children implements [Parent].
func (o ObjectLiteral) Children() []Node {
	nodes := make([]Node, len(o))
	for i, p := range o {
		nodes[i] = p
	}

	return nodes
}

func properties(c *Context, props []Property) string {
	var b strings.Builder
	c.Indent++
	for _, p := range props {
		b.WriteString(c.pad(0) + p.Write(c) + ";\n")
	}
	c.Indent--

	return b.String()
}

// Alias declares a type alias, written type Name<T> = Type;.
type Alias struct {
	Name       string
	TypeParams []string
	Type       Node
}

// Write implements [Node].
func (a Alias) Write(c *Context) string {
	return "type " + a.Name + typeParams(a.TypeParams) + " = " + a.Type.Write(c) + ";"
}

// Children implements [Parent].
func (a Alias) Children() []Node { return []Node{a.Type} }

// Interface declares an interface with properties.
type Interface struct {
	Name       string
	TypeParams []string
	Properties []Property
}

// Write implements [Node].
func (i Interface) Write(c *Context) string {
	head := "interface " + i.Name + typeParams(i.TypeParams) + " {"
	if len(i.Properties) == 0 {
		return head + "}"
	}

	return head + "\n" + properties(c, i.Properties) + c.pad(0) + "}"
}

// Children implements [Parent].
func (i Interface) Children() []Node { return ObjectLiteral(i.Properties).Children() }

// EnumCase is a case of an [Enum]. A nil Value writes the case without an
// initializer.
type EnumCase struct {
	Name  string
	Value any
}

// Enum declares a native TypeScript enum.
type Enum struct {
	Name  string
	Cases []EnumCase
}

// Write implements [Node].
func (e Enum) Write(c *Context) string {
	var b strings.Builder
	b.WriteString("enum " + e.Name + " {\n")
	for _, cs := range e.Cases {
		name := cs.Name
		if !IsIdentifier(name) {
			name = Quote(name)
		}
		b.WriteString(c.pad(1) + name)
		if cs.Value != nil {
			b.WriteString(" = " + Quote(cs.Value))
		}
		b.WriteString(",\n")
	}
	b.WriteString(c.pad(0) + "}")

	return b.String()
}

// Reference points to another transformed type by its key, such as
// "app/models.User". The writer names it: models.User in a namespace file,
// or User with an import in a module. A type that was not transformed writes
// Fallback instead, or unknown without one.
type Reference struct {
	Key      string
	Args     []Node
	Fallback Node
}

// Write implements [Node].
func (r *Reference) Write(c *Context) string {
	if c.Resolve != nil {
		if name, ok := c.Resolve(r.Key); ok {
			if len(r.Args) == 0 {
				return name
			}

			return name + "<" + join(c, r.Args, ", ") + ">"
		}
	}
	if r.Fallback == nil {
		return string(Unknown)
	}

	return r.Fallback.Write(c)
}

func (r *Reference) isCompound(c *Context) bool {
	if c.Resolve != nil {
		if _, ok := c.Resolve(r.Key); ok {
			return false
		}
	}
	switch r.Fallback.(type) {
	case Union, Intersection:
		return true
	}

	return false
}

// Children implements [Parent]. The fallback is left out: walking finds
// the references a declaration needs, and a fallback only matters when the
// referenced type is missing.
func (r *Reference) Children() []Node { return r.Args }

func typeParams(params []string) string {
	if len(params) == 0 {
		return ""
	}

	return "<" + strings.Join(params, ", ") + ">"
}

func join(c *Context, nodes []Node, sep string) string {
	parts := make([]string, len(nodes))
	for i, n := range nodes {
		parts[i] = n.Write(c)
	}

	return strings.Join(parts, sep)
}

func joinUnique(c *Context, nodes []Node, sep string) string {
	parts := make([]string, 0, len(nodes))
	seen := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		s := n.Write(c)
		if seen[s] {
			continue
		}
		seen[s] = true
		parts = append(parts, s)
	}

	return strings.Join(parts, sep)
}
