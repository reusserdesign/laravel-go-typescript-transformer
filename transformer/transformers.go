package transformer

import (
	"encoding/json"
	"fmt"
	"go/constant"
	"go/types"
	"reflect"

	"github.com/reusserdesign/laravel-go-typescript-transformer/ts"
)

// Transformed is a type ready to write: a TypeScript declaration with the
// name and location it is written under.
type Transformed struct {
	// Key identifies the type, as [TypeKey] does. References to the key
	// resolve to this type.
	Key string
	// Name is the declared TypeScript name.
	Name string
	// Location is the namespace segments, or the module directory, that
	// the type is written in.
	Location []string
	// Node is the declaration, such as a [ts.Alias], [ts.Interface] or
	// [ts.Enum].
	Node ts.Node
	// Export writes the declaration with export.
	Export bool
	// OnlyIfReferenced leaves the type out unless another written type
	// refers to it, as for the types [LaravelTypes] provides.
	OnlyIfReferenced bool
}

// Transformer turns a Go type into TypeScript. Transform returns nil when it
// doesn't transform the type, and the next transformer is tried.
type Transformer interface {
	Transform(c *Context, t *Type) (*Transformed, error)
}

// TransformerFunc adapts a function to a [Transformer].
type TransformerFunc func(c *Context, t *Type) (*Transformed, error)

// Transform implements [Transformer].
func (f TransformerFunc) Transform(c *Context, t *Type) (*Transformed, error) { return f(c, t) }

// DefaultTransformers returns the transformers used when Config.Transformers
// is nil: enums, then structs, both for marked and registered types.
func DefaultTransformers(nativeEnums bool) []Transformer {
	return []Transformer{EnumTransformer{Native: nativeEnums}, StructTransformer{}}
}

// Marked selects marked and registered types: the default filter.
func Marked(t *Type) bool { return t.Marked() }

// All selects every type, for a transformer's Filter.
func All(*Type) bool { return true }

// StructTransformer transforms struct types into object types with their
// JSON properties, after the PHP ClassTransformer and
// AttributedClassTransformer:
//
//	export type User = {
//	    id: number;
//	    email_verified_at: string | null;
//	};
//
// Generic structs keep their type parameters: export type Page<T> = { ... }.
type StructTransformer struct {
	// Filter selects the types to transform. Nil means [Marked].
	Filter func(*Type) bool
	// Interface writes interface declarations instead of type aliases.
	Interface bool
}

// Transform implements [Transformer].
func (s StructTransformer) Transform(c *Context, t *Type) (*Transformed, error) {
	filter := s.Filter
	if filter == nil {
		filter = Marked
	}
	st := t.Struct()
	if st == nil || !filter(t) {
		return nil, nil
	}
	props := c.Properties(st, t.Directive.Optional)
	params := typeParams(t.Named)
	var node ts.Node = ts.Alias{Name: c.Name, TypeParams: params, Type: ts.ObjectLiteral(props)}
	if s.Interface {
		node = ts.Interface{Name: c.Name, TypeParams: params, Properties: props}
	}

	return &Transformed{Key: t.Key(), Name: c.Name, Location: c.Location, Node: node, Export: true}, nil
}

func typeParams(n *types.Named) []string {
	tp := n.TypeParams()
	if tp == nil {
		return nil
	}
	out := make([]string, tp.Len())
	for i := range tp.Len() {
		out[i] = tp.At(i).Obj().Name()
	}

	return out
}

// EnumTransformer transforms enums, after the PHP EnumTransformer. Go has
// no enum declaration, so an enum is a named string or number type with
// constants of the type in its package:
//
//	type Plan string
//
//	const (
//		Free Plan = "free"
//		Pro  Plan = "pro"
//	)
//
// becomes export type Plan = 'free' | 'pro'; or, with Native,
// export enum Plan { Free = 'free', Pro = 'pro' }. The cases follow the
// constants' source order.
//
// A type with a MarshalJSON or MarshalText method marshals as something the
// constants don't show, so it is only transformed when registered with
// [Enum], which carries the marshaled values.
type EnumTransformer struct {
	// Native writes TypeScript enums instead of unions.
	Native bool
	// Filter selects the types to transform. Nil means [Marked].
	Filter func(*Type) bool
}

// Transform implements [Transformer].
func (e EnumTransformer) Transform(c *Context, t *Type) (*Transformed, error) {
	filter := e.Filter
	if filter == nil {
		filter = Marked
	}
	if !filter(t) {
		return nil, nil
	}
	b, ok := t.Named.Underlying().(*types.Basic)
	if !ok || b.Info()&(types.IsString|types.IsNumeric) == 0 || b.Info()&types.IsComplex != 0 {
		return nil, nil
	}
	cases, err := enumCases(t)
	if err != nil {
		return nil, err
	}
	if len(cases) == 0 {
		return nil, nil
	}
	var node ts.Node
	if e.Native {
		node = ts.Enum{Name: c.Name, Cases: cases}
	} else {
		union := make(ts.Union, len(cases))
		for i, cs := range cases {
			union[i] = ts.Literal{Value: cs.Value}
		}
		node = ts.Alias{Name: c.Name, Type: union}
	}

	return &Transformed{Key: t.Key(), Name: c.Name, Location: c.Location, Node: node, Export: true}, nil
}

func enumCases(t *Type) ([]ts.EnumCase, error) {
	consts := t.program.constants(t.Named)
	if t.enumValues == nil {
		if hasMethod(t.Named, "MarshalJSON") || hasMethod(t.Named, "MarshalText") {
			return nil, nil
		}
		cases := make([]ts.EnumCase, 0, len(consts))
		for _, c := range consts {
			cases = append(cases, ts.EnumCase{Name: c.Name(), Value: constValue(c.Val())})
		}

		return cases, nil
	}
	cases := make([]ts.EnumCase, 0, len(t.enumValues))
	for _, v := range t.enumValues {
		data, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("typescript: marshaling %s value %v: %w", t.Key(), v, err)
		}
		var value any
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		cases = append(cases, ts.EnumCase{Name: caseName(v, consts), Value: value})
	}

	return cases, nil
}

// caseName names a registered value after the constant with its value, or
// else its String method.
func caseName(v any, consts []*types.Const) string {
	rv := reflect.ValueOf(v)
	for _, c := range consts {
		if constEquals(c.Val(), rv) {
			return c.Name()
		}
	}
	if s, ok := v.(fmt.Stringer); ok {
		return s.String()
	}

	return fmt.Sprint(v)
}

func constEquals(c constant.Value, rv reflect.Value) bool {
	switch rv.Kind() {
	case reflect.String:
		return c.Kind() == constant.String && constant.StringVal(c) == rv.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		i, exact := constant.Int64Val(constant.ToInt(c))
		return exact && i == rv.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		u, exact := constant.Uint64Val(constant.ToInt(c))
		return exact && u == rv.Uint()
	case reflect.Float32, reflect.Float64:
		f, _ := constant.Float64Val(constant.ToFloat(c))
		return f == rv.Float()
	}

	return false
}

func constValue(v constant.Value) any {
	switch v.Kind() {
	case constant.String:
		return constant.StringVal(v)
	case constant.Int:
		if i, ok := constant.Int64Val(v); ok {
			return i
		}
		if u, ok := constant.Uint64Val(v); ok {
			return u
		}
	case constant.Float:
		f, _ := constant.Float64Val(v)
		return f
	}

	return v.ExactString()
}
