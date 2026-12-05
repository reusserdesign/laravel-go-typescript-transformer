// Package transformer turns Go types into TypeScript definitions, after
// spatie/typescript-transformer. It loads Go packages with go/packages and
// go/types, collects the types marked with a //typescript:transform comment
// or registered in [Config.Types], runs each through the configured
// transformers, and writes the results with a [Writer]:
//
//	result, err := transformer.Transform(ctx, transformer.Config{
//		Dir:             ".",
//		Paths:           []string{"./..."},
//		OutputDirectory: "resources/types",
//		Writer:          transformer.GlobalNamespaceWriter{Path: "generated.d.ts"},
//	})
//
// The package does not depend on a Laravel application, so it may also run
// from go generate. The parent package wraps it as the typescript:transform
// command.
package transformer

import (
	"reflect"
	"strings"

	"github.com/reusserdesign/laravel-go-typescript-transformer/ts"
)

// Config is what to transform and where to write it.
type Config struct {
	// Dir is the directory packages load from, usually the module root.
	// Empty means the current directory.
	Dir string
	// Paths are the package patterns to scan for types marked with
	// //typescript:transform, such as "./..." or "./models". Without paths,
	// only the types in Types are transformed.
	Paths []string
	// Types registers types explicitly, as values of the type, such as
	// models.User{}, or [Enum] registrations carrying an enum's values.
	// Registered types are transformed as if marked, and their packages are
	// loaded even when Paths leaves them out.
	Types []any
	// OutputDirectory is where the writer's files are written. A relative
	// path is relative to Dir.
	OutputDirectory string
	// Writer lays the transformed types out in files. Nil means a
	// GlobalNamespaceWriter writing types.d.ts.
	Writer Writer
	// Formatter formats the written files, such as [PrettierFormatter].
	// Nil leaves them as written.
	Formatter Formatter
	// Transformers turn types into TypeScript, tried in order until one
	// transforms the type. Nil means [DefaultTransformers].
	Transformers []Transformer
	// Providers add transformed types that don't come from Go source, such
	// as [LaravelTypes].
	Providers []Provider
	// Replacements replace Go types, keyed by [TypeKey] such as "time.Time",
	// wherever they appear. They take precedence over transformed types.
	// Use [DefaultReplacements] to start from the built-in ones.
	Replacements map[string]Replacement
	// NativeEnums makes the default enum transformer write TypeScript enums
	// rather than unions of their values.
	NativeEnums bool
	// NullToOptional writes a property whose type includes null, such as a
	// pointer field, as optional without the null: name?: string.
	NullToOptional bool
	// Manifest keeps typescript-transformer-manifest.json in the output
	// directory, so unchanged files are not rewritten and files the
	// writer no longer produces are deleted.
	Manifest bool
	// Locate returns the location (namespace segments, or the directory of
	// a module) of the types in the package with the given import path.
	// Nil means the import path relative to the main module, split at
	// slashes: app/http/requests is http.requests.
	Locate func(pkgPath, mainModule string) []string
}

// Replacement builds the TypeScript for a replaced Go type. args holds the
// TypeScript of a generic type's type arguments, such as T for db.JSON[T].
type Replacement func(args []ts.Node) ts.Node

// Raw returns a replacement that writes typescript as is.
func Raw(typescript string) Replacement {
	return func([]ts.Node) ts.Node { return ts.Raw(typescript) }
}

// As returns a replacement that writes node.
func As(node ts.Node) Replacement {
	return func([]ts.Node) ts.Node { return node }
}

// Arg returns a replacement that writes the type's i-th type argument, such
// as Arg(0) for db.JSON[T], which marshals as its T.
func Arg(i int) Replacement {
	return func(args []ts.Node) ts.Node {
		if i < len(args) {
			return args[i]
		}

		return ts.Unknown
	}
}

// DefaultReplacements returns the replacements the parent package starts
// from, as the Laravel package replaces Carbon with string: types that
// marshal to JSON as something other than their structure.
func DefaultReplacements() map[string]Replacement {
	return map[string]Replacement{
		"time.Time":                      As(ts.String),
		"time.Duration":                  As(ts.Number),
		"encoding/json.RawMessage":       As(ts.Any),
		"encoding/json.Number":           As(ts.Number),
		"math/big.Int":                   As(ts.Number),
		"go.laravel.com/db.JSON":         Arg(0),
		"go.laravel.com/db.Vector":       As(ts.Array{Of: ts.Number}),
		"go.laravel.com/numeric.Decimal": As(ts.String),
		"go.laravel.com/date.Date":       As(ts.String),
		"github.com/google/uuid.UUID":    As(ts.String),
	}
}

// TypeKey returns the key that names v's type in [Config.Replacements] and
// [ts.Reference]: its package's import path, a dot and its name, without
// type arguments, such as "time.Time" or "go.laravel.com/db.JSON".
func TypeKey(v any) string {
	t := reflect.TypeOf(v)
	if t == nil {
		return ""
	}

	return reflectKey(t)
}

func reflectKey(t reflect.Type) string {
	name := t.Name()
	if i := strings.IndexByte(name, '['); i >= 0 {
		name = name[:i]
	}
	if t.PkgPath() == "" {
		return name
	}

	return t.PkgPath() + "." + name
}

// Registration registers a type with [Config.Types]. [Enum] returns one.
type Registration struct {
	key    string
	pkg    string
	values []any
}

// Enum registers an enum type with its values. The cases are the values as
// they marshal to JSON, so this transforms enums whose values only show at
// run time, such as an int type with a MarshalText method. Each case is
// named after the constant with that value, or else its String method.
func Enum[T any](values ...T) Registration {
	var zero T
	t := reflect.TypeOf(&zero).Elem()
	r := Registration{key: reflectKey(t), pkg: t.PkgPath()}
	for _, v := range values {
		r.values = append(r.values, v)
	}

	return r
}

func registrationOf(v any) (Registration, bool) {
	if r, ok := v.(Registration); ok {
		return r, r.key != ""
	}
	t := reflect.TypeOf(v)
	for t != nil && t.Kind() == reflect.Pointer && t.Name() == "" {
		t = t.Elem()
	}
	if t == nil || t.Name() == "" || t.PkgPath() == "" {
		return Registration{}, false
	}

	return Registration{key: reflectKey(t), pkg: t.PkgPath()}, true
}
