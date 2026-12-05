package transformer

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Program is a set of loaded Go packages, ready to transform. Loading
// type-checks the packages, which takes a while, so a Program may be
// transformed several times, with different configurations.
type Program struct {
	dir        string
	mainModule string
	packages   []*packages.Package
	byPath     map[string]*packages.Package
	docs       map[*types.TypeName]Directive
}

// Load loads and type-checks the packages that patterns match, such as
// "./..." or "app/models", from dir. It needs the go command, as go list
// does.
func Load(ctx context.Context, dir string, patterns ...string) (*Program, error) {
	if len(patterns) == 0 {
		return &Program{dir: dir, byPath: map[string]*packages.Package{}, docs: map[*types.TypeName]Directive{}}, nil
	}
	pkgs, err := packages.Load(&packages.Config{
		Context: ctx,
		Dir:     dir,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
			packages.NeedImports | packages.NeedTypes | packages.NeedTypesInfo |
			packages.NeedSyntax | packages.NeedModule,
	}, patterns...)
	if err != nil {
		return nil, fmt.Errorf("typescript: loading packages: %w", err)
	}
	var errs []error
	for _, pkg := range pkgs {
		for _, e := range pkg.Errors {
			errs = append(errs, fmt.Errorf("%s: %s", pkg.PkgPath, e.Msg))
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("typescript: loading packages: %w", errors.Join(errs...))
	}
	p := &Program{dir: dir, byPath: map[string]*packages.Package{}, docs: map[*types.TypeName]Directive{}}
	for _, pkg := range pkgs {
		if pkg.Types == nil || p.byPath[pkg.PkgPath] != nil {
			continue
		}
		p.packages = append(p.packages, pkg)
		p.byPath[pkg.PkgPath] = pkg
		if pkg.Module != nil && pkg.Module.Main && p.mainModule == "" {
			p.mainModule = pkg.Module.Path
		}
		p.readDirectives(pkg)
	}
	slices.SortFunc(p.packages, func(a, b *packages.Package) int { return strings.Compare(a.PkgPath, b.PkgPath) })

	return p, nil
}

// MainModule returns the path of the main module, such as app.
func (p *Program) MainModule() string { return p.mainModule }

func (p *Program) readDirectives(pkg *packages.Package) {
	for _, file := range pkg.Syntax {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				ts := spec.(*ast.TypeSpec)
				obj, ok := pkg.TypesInfo.Defs[ts.Name].(*types.TypeName)
				if !ok {
					continue
				}
				d := parseDirectives(gen.Doc)
				d.merge(parseDirectives(ts.Doc))
				if d != (Directive{}) {
					p.docs[obj] = d
				}
			}
		}
	}
}

// Directive is what a type's //typescript: comments ask for, the way the
// #[TypeScript], #[Hidden] and #[Optional] attributes do in PHP.
//
//	//typescript:transform                      transform the type
//	//typescript:transform name=UserResource    under another name
//	//typescript:transform location=Data.Users  in another namespace
//	//typescript:hidden                         never transform it
//	//typescript:optional                       make every property optional
//
// A comment on a parenthesized type ( ... ) block applies to each type in it.
type Directive struct {
	Transform bool
	Hidden    bool
	Optional  bool
	Name      string
	Location  string
}

func (d *Directive) merge(o Directive) {
	d.Transform = d.Transform || o.Transform
	d.Hidden = d.Hidden || o.Hidden
	d.Optional = d.Optional || o.Optional
	if o.Name != "" {
		d.Name = o.Name
	}
	if o.Location != "" {
		d.Location = o.Location
	}
}

func parseDirectives(doc *ast.CommentGroup) Directive {
	var d Directive
	if doc == nil {
		return d
	}
	for _, c := range doc.List {
		text, ok := strings.CutPrefix(c.Text, "//typescript:")
		if !ok {
			continue
		}
		fields := strings.Fields(text)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "transform":
			d.Transform = true
			for _, f := range fields[1:] {
				key, value, _ := strings.Cut(f, "=")
				switch key {
				case "name":
					d.Name = value
				case "location":
					d.Location = value
				}
			}
		case "hidden":
			d.Hidden = true
		case "optional":
			d.Optional = true
		}
	}

	return d
}

// Type is a Go type declared in a loaded package, as transformers see it.
type Type struct {
	// Object is the type's name in its package.
	Object *types.TypeName
	// Named is the declared type. For a generic type, it is the origin,
	// with its type parameters.
	Named *types.Named
	// Directive is what the type's //typescript: comments ask for.
	Directive Directive
	// Registered reports whether Config.Types registered the type.
	Registered bool

	enumValues []any
	program    *Program
}

// Key returns the type's [TypeKey], such as "app/models.User".
func (t *Type) Key() string { return objectKey(t.Object) }

// Name returns the type's Go name.
func (t *Type) Name() string { return t.Object.Name() }

// Marked reports whether the type asks to be transformed: it has a
// //typescript:transform comment or was registered.
func (t *Type) Marked() bool { return t.Directive.Transform || t.Registered }

// Struct returns the type's struct, or nil when its underlying type is not
// a struct.
func (t *Type) Struct() *types.Struct {
	s, _ := t.Named.Underlying().(*types.Struct)

	return s
}

func objectKey(obj *types.TypeName) string {
	if obj.Pkg() == nil {
		return obj.Name()
	}

	return obj.Pkg().Path() + "." + obj.Name()
}

func namedKey(n *types.Named) string {
	return objectKey(n.Origin().Obj())
}

// candidates returns the types to try to transform: every named type the
// loaded packages declare, sorted by key. Transformers decide which of them
// to transform, by default the marked and registered ones.
func (p *Program) candidates(registered map[string]Registration) ([]*Type, error) {
	var out []*Type
	seen := map[string]bool{}
	for _, pkg := range p.packages {
		scope := pkg.Types.Scope()
		for _, name := range scope.Names() {
			obj, ok := scope.Lookup(name).(*types.TypeName)
			if !ok || obj.IsAlias() {
				continue
			}
			named, ok := obj.Type().(*types.Named)
			if !ok {
				continue
			}
			t := &Type{Object: obj, Named: named, Directive: p.docs[obj], program: p}
			if r, ok := registered[t.Key()]; ok {
				t.Registered = true
				t.enumValues = r.values
			}
			seen[t.Key()] = true
			out = append(out, t)
		}
	}
	var missing []string
	for key := range registered {
		if !seen[key] {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)

		return nil, fmt.Errorf("typescript: registered types not found: %s", strings.Join(missing, ", "))
	}
	slices.SortFunc(out, func(a, b *Type) int { return strings.Compare(a.Key(), b.Key()) })

	return out, nil
}

// constants returns the constants of type t declared in its package, in
// source order.
func (p *Program) constants(t *types.Named) []*types.Const {
	pkg := t.Obj().Pkg()
	if pkg == nil {
		return nil
	}
	var out []*types.Const
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		c, ok := scope.Lookup(name).(*types.Const)
		if !ok || !types.Identical(c.Type(), t) {
			continue
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b *types.Const) int { return int(a.Pos() - b.Pos()) })

	return out
}
