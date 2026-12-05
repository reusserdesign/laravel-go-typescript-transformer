package transformer

import (
	"go/ast"
	"slices"
	"testing"
)

// The cases of the PHP ResolveRelativePathActionTest.
func TestRelativePath(t *testing.T) {
	tests := []struct{ from, to, want string }{
		{"c.ts", "c.ts", ""},
		{"a/b/c.ts", "a/b/c.ts", ""},
		{"a/b/c.ts", "a/d/e.ts", "../d/e"},
		{"a/b/c/d.ts", "a/d/e.ts", "../../d/e"},
		{"a/b/c.ts", "a/d/e/f.ts", "../d/e/f"},
		{"a/b/c/d.ts", "a/b/e/d.ts", "../e/d"},
		{"a/b.ts", "a/index.ts", ""},
		{"a/b/index.ts", "a/b/index.ts", ""},
		{"a/b/index.ts", "a/d/index.ts", "../d"},
		{"a/b/index.ts", "a/d/e.ts", "../d/e"},
		{"a.ts", "b.ts", "./b"},
		{"a/b.ts", "a/c.ts", "./c"},
		{"a/b", "a/c/d.ts", "../c/d"},
		{"types/models/index.ts", "types/index.ts", "../"},
		{"types/index.ts", "types/models/index.ts", "./models"},
		{"types/a/index.d.ts", "types/b/index.d.ts", "../b"},
	}
	for _, tt := range tests {
		if got := relativePath(tt.from, tt.to); got != tt.want {
			t.Errorf("relativePath(%q, %q) = %q, want %q", tt.from, tt.to, got, tt.want)
		}
	}
}

func TestDefaultLocate(t *testing.T) {
	tests := []struct {
		pkg, module string
		want        []string
	}{
		{"app/models", "app", []string{"models"}},
		{"app/http/requests", "app", []string{"http", "requests"}},
		{"app", "app", nil},
		{"github.com/acme/my-lib/v2", "app", []string{"github_com", "acme", "my_lib", "v2"}},
		{"app/2fa", "app", []string{"_2fa"}},
		{"models", "", []string{"models"}},
	}
	for _, tt := range tests {
		if got := DefaultLocate(tt.pkg, tt.module); !slices.Equal(got, tt.want) {
			t.Errorf("DefaultLocate(%q, %q) = %q, want %q", tt.pkg, tt.module, got, tt.want)
		}
	}
}

func TestParseDirectives(t *testing.T) {
	doc := &ast.CommentGroup{List: []*ast.Comment{
		{Text: "// User is a user."},
		{Text: "//typescript:transform name=Person location=Data.Users"},
		{Text: "//typescript:optional"},
		{Text: "//typescript:"},
		{Text: "// typescript:hidden is prose, not a directive"},
	}}
	got := parseDirectives(doc)
	want := Directive{Transform: true, Optional: true, Name: "Person", Location: "Data.Users"}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if d := parseDirectives(&ast.CommentGroup{List: []*ast.Comment{{Text: "//typescript:hidden"}}}); !d.Hidden {
		t.Errorf("hidden not parsed: %+v", d)
	}
	if d := parseDirectives(nil); d != (Directive{}) {
		t.Errorf("nil doc gave %+v", d)
	}
}

func TestParseTSTag(t *testing.T) {
	tests := map[string]tsTag{
		"-":                                 {hidden: true},
		"optional,readonly":                 {optional: true, readonly: true},
		"type=Record<string, number>":       {literal: "Record<string, number>"},
		"optional,type=Map<string, number>": {optional: true, literal: "Map<string, number>"},
		"":                                  {},
	}
	for tag, want := range tests {
		if got := parseTSTag(tag); got != want {
			t.Errorf("parseTSTag(%q) = %+v, want %+v", tag, got, want)
		}
	}
}

func TestDeclarationPath(t *testing.T) {
	for in, want := range map[string]string{"": "types.d.ts", "generated.d.ts": "generated.d.ts", "generated.ts": "generated.d.ts", "dir/types": "dir/types.d.ts"} {
		if got := declarationPath(in); got != want {
			t.Errorf("declarationPath(%q) = %q, want %q", in, got, want)
		}
	}
}
