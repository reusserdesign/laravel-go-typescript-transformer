package ts_test

import (
	"testing"

	"github.com/reusserdesign/laravel-go-typescript-transformer/ts"
)

func TestNodesWrite(t *testing.T) {
	resolve := func(key string) (string, bool) {
		if key == "app/models.User" {
			return "models.User", true
		}

		return "", false
	}
	user := &ts.Reference{Key: "app/models.User"}
	missing := &ts.Reference{Key: "app/models.Missing"}
	tests := []struct {
		name string
		node ts.Node
		want string
	}{
		{"keyword", ts.String, "string"},
		{"raw", ts.Raw("Uppercase<string>"), "Uppercase<string>"},
		{"string literal", ts.Literal{Value: "it's\n"}, `'it\'s\n'`},
		{"int literal", ts.Literal{Value: int64(3)}, "3"},
		{"float literal", ts.Literal{Value: 1.5}, "1.5"},
		{"bool literal", ts.Literal{Value: true}, "true"},
		{"nil literal", ts.Literal{}, "null"},
		{"array", ts.Array{Of: ts.Number}, "number[]"},
		{"array without element", ts.Array{}, "Array<any>"},
		{"array of union", ts.Array{Of: ts.Union{ts.String, ts.Null}}, "(string | null)[]"},
		{"array of intersection", ts.Array{Of: ts.Intersection{user, ts.Object}}, "(models.User & object)[]"},
		{"array of fallback union", ts.Array{Of: &ts.Reference{Key: "x.Y", Fallback: ts.Union{ts.String, ts.Null}}}, "(string | null)[]"},
		{"tuple", ts.Tuple{ts.String, ts.Number}, "[string, number]"},
		{"union drops repeats", ts.Union{ts.String, ts.String, ts.Null}, "string | null"},
		{"generic", ts.Generic{Type: ts.Identifier("Map"), Args: []ts.Node{ts.String, user}}, "Map<string, models.User>"},
		{"record", ts.Record(ts.String, ts.Any), "Record<string, any>"},
		{"nullable", ts.Nullable(ts.Union{ts.String, ts.Number}), "string | number | null"},
		{"reference", user, "models.User"},
		{"reference with args", &ts.Reference{Key: "app/models.User", Args: []ts.Node{ts.String}}, "models.User<string>"},
		{"missing reference", missing, "unknown"},
		{"missing reference with fallback", &ts.Reference{Key: "x", Fallback: ts.Number}, "number"},
		{"empty object", ts.ObjectLiteral{}, "object"},
		{"property quoting", ts.Property{Name: "hyphen-name", Type: ts.String, Optional: true, Readonly: true}, "readonly 'hyphen-name'?: string"},
		{"alias", ts.Alias{Name: "Page", TypeParams: []string{"T", "U"}, Type: ts.Array{Of: ts.Identifier("T")}}, "type Page<T, U> = T[];"},
		{"object", ts.Alias{Name: "User", Type: ts.ObjectLiteral{
			{Name: "id", Type: ts.Number},
			{Name: "inner", Type: ts.ObjectLiteral{{Name: "a", Type: ts.String}}},
		}}, "type User = {\n    id: number;\n    inner: {\n        a: string;\n    };\n};"},
		{"interface", ts.Interface{Name: "User", Properties: []ts.Property{{Name: "id", Type: ts.Number}}}, "interface User {\n    id: number;\n}"},
		{"empty interface", ts.Interface{Name: "Empty"}, "interface Empty {}"},
		{"enum", ts.Enum{Name: "Plan", Cases: []ts.EnumCase{
			{Name: "Free", Value: "free"},
			{Name: "Two", Value: int64(2)},
			{Name: "Bare"},
			{Name: "not-ident", Value: "x"},
		}}, "enum Plan {\n    Free = 'free',\n    Two = 2,\n    Bare,\n    'not-ident' = 'x',\n}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.node.Write(&ts.Context{Resolve: resolve}); got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestWriteWithoutResolverWritesFallbacks(t *testing.T) {
	if got := ts.Write(&ts.Reference{Key: "app/models.User", Fallback: ts.Object}); got != "object" {
		t.Errorf("got %q", got)
	}
}

func TestIndentFollowsTheContext(t *testing.T) {
	obj := ts.ObjectLiteral{{Name: "a", Type: ts.String}}
	if got := obj.Write(&ts.Context{Indent: 1}); got != "{\n        a: string;\n    }" {
		t.Errorf("got %q", got)
	}
}

func TestWalkVisitsEveryNode(t *testing.T) {
	ref := &ts.Reference{Key: "k", Args: []ts.Node{ts.Boolean}, Fallback: ts.Never}
	node := ts.Alias{Name: "A", Type: ts.ObjectLiteral{
		{Name: "a", Type: ts.Array{Of: ts.Union{ref, ts.Tuple{ts.Number}}}},
		{Name: "b", Type: ts.Generic{Type: ts.Identifier("Record"), Args: []ts.Node{ts.String, ts.Intersection{ts.Any}}}},
	}}
	seen := map[ts.Node]bool{}
	ts.Walk(node, func(n ts.Node) {
		if _, ok := n.(ts.Keyword); ok {
			seen[n] = true
		}
		if n == ts.Node(ref) {
			seen[n] = true
		}
	})
	for _, want := range []ts.Node{ts.Boolean, ts.Number, ts.String, ts.Any, ref} {
		if !seen[want] {
			t.Errorf("Walk missed %v", want)
		}
	}
	if seen[ts.Never] {
		t.Error("Walk visited a reference's fallback")
	}
	ts.Walk(nil, func(ts.Node) { t.Error("visited nil") })
}

func TestIsIdentifier(t *testing.T) {
	for name, want := range map[string]bool{"id": true, "_a$1": true, "1a": false, "a-b": false, "": false} {
		if got := ts.IsIdentifier(name); got != want {
			t.Errorf("IsIdentifier(%q) = %v", name, got)
		}
	}
}
