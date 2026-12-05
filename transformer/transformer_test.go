package transformer_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/reusserdesign/laravel-go-typescript-transformer/internal/fixture/enums"
	"github.com/reusserdesign/laravel-go-typescript-transformer/internal/fixture/models"
	"github.com/reusserdesign/laravel-go-typescript-transformer/transformer"
	"github.com/reusserdesign/laravel-go-typescript-transformer/ts"
)

const fixture = "github.com/reusserdesign/laravel-go-typescript-transformer/internal/fixture/"

func assertContains(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("output is missing\n%s\n\noutput:\n%s", want, got)
		}
	}
}

func assertMissing(t *testing.T, got string, unwanted ...string) {
	t.Helper()
	for _, s := range unwanted {
		if strings.Contains(got, s) {
			t.Errorf("output has %q:\n%s", s, got)
		}
	}
}

func TestGlobalNamespaceWriterWritesOneDeclarationFile(t *testing.T) {
	files, _ := run(t, transformer.Config{Writer: transformer.GlobalNamespaceWriter{Path: "generated.d.ts"}})
	if len(files) != 1 {
		t.Fatalf("got files %v", slices.Collect(mapsKeys(files)))
	}
	want := `declare namespace Data {
    namespace Users {
        export type UserResource = {
            bio: string;
        };
    }
}
declare namespace enums {
    export type Level = 1 | 2;
    export type Plan = 'pro' | 'free';
    export type Quote = 'it\'s';
}
declare namespace models {
    export type Feed = {
        kind?: string;
        posts: unknown | null;
        untouched: unknown;
        id: number;
        tags: models.Settings[];
        tree: Record<string, unknown>;
        raw: string;
        count: string;
        readonly score: number;
        extra: Record<Uppercase<string>, string>;
        inline: {
            a: number;
        };
        Opt?: string;
        matrix: number[][];
        anything: any;
        err: unknown;
        plans: Record<enums.Plan, number>;
        pages: models.Page<models.User>;
        status: string;
        nested: (models.Settings | null)[];
        'hyphen-name': string;
        fixed: string[];
        numbers: Record<number, boolean>;
    };
    export type First = {
        a: string;
    };
    export type Options = {
        a?: string;
        b?: number | null;
    };
    export type Page<T> = {
        items: T[];
        total: number;
    };
    export type Post = {
        id: number;
        created_at: string;
        updated_at: string;
        title: string;
        tags: string[];
        meta: Record<string, any>;
        author?: models.User | null;
    };
    export type Second = {
        b: models.First;
    };
    export type Settings = {
        theme: string;
    };
    export type User = {
        id: number;
        name: string;
        email_verified_at: string | null;
        plan: enums.Plan;
        settings: models.Settings;
        balance: string;
        posts?: models.Post[];
        created_at: string;
    };
}
declare namespace requests {
    export type User = {
        model: models.User;
        plan: enums.Plan;
    };
}
`
	if got := files["generated.d.ts"]; got != want {
		t.Errorf("got\n%s", got)
	}
}

func mapsKeys(m map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func TestModuleWriterImportsAcrossModules(t *testing.T) {
	files, _ := run(t, transformer.Config{Writer: transformer.ModuleWriter{}, Providers: []transformer.Provider{transformer.LaravelTypes}})
	keys := slices.Sorted(mapsKeys(files))
	want := []string{"types/Data/Users/index.ts", "types/Laravel/index.ts", "types/enums/index.ts", "types/models/index.ts", "types/requests/index.ts"}
	if !slices.Equal(keys, want) {
		t.Fatalf("got files %v, want %v", keys, want)
	}
	if got, want := files["types/requests/index.ts"], `import { type User as UserImport } from '../models';
import { type Plan } from '../enums';
export type User = {
    model: UserImport;
    plan: Plan;
};
`; got != want {
		t.Errorf("got\n%s", got)
	}
	models := files["types/models/index.ts"]
	assertContains(t, models,
		"import { type Paginator } from '../Laravel';\nimport { type Plan } from '../enums';\n",
		"    posts: Paginator<Post> | null;\n",
		"    pages: Page<User>;\n",
		"export type User = {\n",
	)
	assertMissing(t, files["types/Laravel/index.ts"], "SimplePaginator", "CursorPaginator")
}

func TestModuleWriterWithADotPathWritesIntoTheOutputDirectory(t *testing.T) {
	files, _ := run(t, transformer.Config{Writer: transformer.ModuleWriter{Path: ".", ModuleFilename: "index.d.ts"}})
	if _, ok := files["models/index.d.ts"]; !ok {
		t.Fatalf("got files %v", slices.Sorted(mapsKeys(files)))
	}
	assertContains(t, files["requests/index.d.ts"], "from '../models';")
}

func TestModuleWriterImportsNativeEnumsAsValues(t *testing.T) {
	files, _ := run(t, transformer.Config{Writer: transformer.ModuleWriter{}, NativeEnums: true})
	assertContains(t, files["types/requests/index.ts"], "import { Plan } from '../enums';")
	assertContains(t, files["types/enums/index.ts"], "export enum Plan {\n    Pro = 'pro',\n    Free = 'free',\n}\n")
}

func TestFlatModuleWriterRejectsTwoTypesWithTheSameName(t *testing.T) {
	_, err := program(t).Transform(context.Background(), transformer.Config{
		OutputDirectory: t.TempDir(),
		Writer:          transformer.FlatModuleWriter{},
	})
	if err == nil || !strings.Contains(err.Error(), "are both written as User") {
		t.Fatalf("got %v", err)
	}
}

func TestFlatModuleWriterWritesBareNames(t *testing.T) {
	files, _ := run(t, transformer.Config{
		Writer: transformer.FlatModuleWriter{Path: "types.ts"},
		Types:  []any{models.User{}},
		Transformers: []transformer.Transformer{
			transformer.EnumTransformer{},
			transformer.StructTransformer{Filter: func(t *transformer.Type) bool {
				return t.Marked() && !strings.HasSuffix(t.Key(), "requests.User")
			}},
		},
	})
	got := files["types.ts"]
	assertContains(t, got, "export type User = {", "    plan: Plan;\n", "export type Plan = 'pro' | 'free';\n", "    pages: Page<User>;\n")
	if strings.Index(got, "export type Feed") > strings.Index(got, "export type User") {
		t.Error("types are not sorted by name")
	}
}

func TestNativeEnums(t *testing.T) {
	files, _ := run(t, transformer.Config{NativeEnums: true})
	assertContains(t, files["types.d.ts"],
		"    export enum Level {\n        Low = 1,\n        High = 2,\n    }\n",
		"    export enum Quote {\n        Apostrophe = 'it\\'s',\n    }\n",
	)
}

func TestRegisteredEnumUsesMarshaledValues(t *testing.T) {
	files, _ := run(t, transformer.Config{Types: []any{transformer.Enum(enums.Active, enums.Inactive)}})
	got := files["types.d.ts"]
	assertContains(t, got, "    export type Status = 'active' | 'inactive';\n", "        status: enums.Status;\n")

	files, _ = run(t, transformer.Config{NativeEnums: true, Types: []any{transformer.Enum(enums.Active, enums.Inactive)}})
	assertContains(t, files["types.d.ts"], "    export enum Status {\n        Active = 'active',\n        Inactive = 'inactive',\n    }\n")
}

func TestUnmarkedTypesAreLeftOut(t *testing.T) {
	files, _ := run(t, transformer.Config{})
	assertMissing(t, files["types.d.ts"], "Unmarked", "Untouched =", "Timestamps", "Secret", "Empty", "Profile")
}

func TestRegisteringATypeTransformsIt(t *testing.T) {
	files, _ := run(t, transformer.Config{Types: []any{models.Untouched{}, &models.Timestamps{}, enums.Unmarked("")}})
	got := files["types.d.ts"]
	assertContains(t, got,
		"    export type Untouched = {\n        x: number;\n    };\n",
		"        untouched: models.Untouched;\n",
		"    export type Timestamps = {\n",
		"    export type Unmarked = 'value';\n",
	)
}

func TestHiddenBeatsRegistration(t *testing.T) {
	files, _ := run(t, transformer.Config{Types: []any{models.Secret{}}})
	assertMissing(t, files["types.d.ts"], "Secret")
}

func TestAllTransformsUnmarkedTypes(t *testing.T) {
	files, _ := run(t, transformer.Config{Transformers: []transformer.Transformer{
		transformer.EnumTransformer{Filter: transformer.All},
		transformer.StructTransformer{Filter: transformer.All},
	}})
	got := files["types.d.ts"]
	assertContains(t, got, "export type Unmarked = 'value';", "export type Untouched = {", "export type Conflict = {\n        Name: string;\n    };")
	assertMissing(t, got, "Secret")
}

func TestStructsAsInterfaces(t *testing.T) {
	files, _ := run(t, transformer.Config{Transformers: []transformer.Transformer{transformer.StructTransformer{Interface: true}}})
	assertContains(t, files["types.d.ts"], "    export interface Page<T> {\n        items: T[];\n        total: number;\n    }\n")
}

func TestNullToOptional(t *testing.T) {
	files, _ := run(t, transformer.Config{NullToOptional: true})
	assertContains(t, files["types.d.ts"],
		"        email_verified_at?: string;\n",
		"        author?: models.User;\n",
		"        nested: (models.Settings | null)[];\n",
	)
}

func TestReplacements(t *testing.T) {
	replacements := transformer.DefaultReplacements()
	replacements["time.Time"] = transformer.Raw("Date")
	replacements[transformer.TypeKey(models.ID(0))] = transformer.As(ts.Literal{Value: "id"})
	replacements[fixture+"models.Page"] = func(args []ts.Node) ts.Node {
		return ts.Generic{Type: ts.Identifier("Array"), Args: args}
	}
	files, _ := run(t, transformer.Config{Replacements: replacements})
	assertContains(t, files["types.d.ts"],
		"        created_at: Date;\n",
		"        email_verified_at: Date | null;\n",
		"        id: 'id';\n",
		"        pages: Array<models.User>;\n",
	)
}

func TestWithoutReplacementsTypesFallBack(t *testing.T) {
	_, result := run(t, transformer.Config{Replacements: map[string]transformer.Replacement{}})
	if !slices.Contains(result.Missing, "time.Time") {
		t.Errorf("time.Time not missing: %v", result.Missing)
	}
}

func TestMissingReferencesAreReported(t *testing.T) {
	_, result := run(t, transformer.Config{})
	want := []string{fixture + "models.Tree", fixture + "models.Untouched", "go.laravel.com/pagination.Paginator"}
	if !slices.Equal(result.Missing, want) {
		t.Errorf("got %v, want %v", result.Missing, want)
	}
}

func TestLaravelTypesAreWrittenWhenReferenced(t *testing.T) {
	files, _ := run(t, transformer.Config{Providers: []transformer.Provider{transformer.LaravelTypes}})
	got := files["types.d.ts"]
	assertContains(t, got,
		"declare namespace Laravel {\n    export type Paginator<T> = {\n        current_page: number;\n        data: T[];\n",
		"        posts: Laravel.Paginator<models.Post> | null;\n",
	)
	assertMissing(t, got, "CursorPaginator", "SimplePaginator")

	files, _ = run(t, transformer.Config{Providers: []transformer.Provider{transformer.LaravelTypes}, Types: []any{models.Untouched{}}, Paths: nil,
		Transformers: []transformer.Transformer{transformer.StructTransformer{Filter: func(t *transformer.Type) bool { return t.Name() == "Settings" }}}})
	assertMissing(t, files["types.d.ts"], "Laravel")
}

func TestCustomTransformersRunFirst(t *testing.T) {
	custom := transformer.TransformerFunc(func(c *transformer.Context, t *transformer.Type) (*transformer.Transformed, error) {
		if t.Name() != "Settings" {
			return nil, nil
		}

		return &transformer.Transformed{
			Key: t.Key(), Name: c.Name, Location: c.Location, Export: true,
			Node: ts.Alias{Name: c.Name, Type: ts.Record(ts.String, c.TypeScript(t.Struct().Field(0).Type()))},
		}, nil
	})
	files, _ := run(t, transformer.Config{Transformers: append([]transformer.Transformer{custom}, transformer.DefaultTransformers(false)...)})
	assertContains(t, files["types.d.ts"], "    export type Settings = Record<string, string>;\n")
}

func TestTransformerErrorsStopTheRun(t *testing.T) {
	failing := transformer.TransformerFunc(func(*transformer.Context, *transformer.Type) (*transformer.Transformed, error) {
		return nil, errors.New("boom")
	})
	_, err := program(t).Transform(context.Background(), transformer.Config{OutputDirectory: t.TempDir(), Transformers: []transformer.Transformer{failing}})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("got %v", err)
	}
}

func TestCustomProviders(t *testing.T) {
	provider := transformer.ProviderFunc(func(*transformer.Context) ([]*transformer.Transformed, error) {
		return []*transformer.Transformed{{Key: "custom.Shared", Name: "Shared", Location: []string{"custom"}, Export: true, Node: ts.Alias{Name: "Shared", Type: ts.String}}}, nil
	})
	files, _ := run(t, transformer.Config{Providers: []transformer.Provider{provider}})
	assertContains(t, files["types.d.ts"], "declare namespace custom {\n    export type Shared = string;\n}\n")

	failing := transformer.ProviderFunc(func(*transformer.Context) ([]*transformer.Transformed, error) { return nil, errors.New("no") })
	if _, err := program(t).Transform(context.Background(), transformer.Config{OutputDirectory: t.TempDir(), Providers: []transformer.Provider{failing}}); err == nil {
		t.Fatal("provider error ignored")
	}
}

func TestRootLocationIsWrittenWithoutANamespace(t *testing.T) {
	files, _ := run(t, transformer.Config{
		NativeEnums: true,
		Locate:      func(string, string) []string { return nil },
		Transformers: []transformer.Transformer{transformer.EnumTransformer{Native: true}, transformer.StructTransformer{Filter: func(t *transformer.Type) bool {
			return t.Name() == "Settings"
		}}},
	})
	got := files["types.d.ts"]
	assertContains(t, got, "type Settings = {\n    theme: string;\n};\n", "declare enum Plan {\n")
	assertMissing(t, got, "export ", "namespace")
}

func TestRegisteringAMissingTypeFails(t *testing.T) {
	_, err := program(t).Transform(context.Background(), transformer.Config{OutputDirectory: t.TempDir(), Types: []any{transformer.Enum[ts.Keyword]()}})
	if err == nil || !strings.Contains(err.Error(), "registered types not found") {
		t.Fatalf("got %v", err)
	}
	_, err = program(t).Transform(context.Background(), transformer.Config{OutputDirectory: t.TempDir(), Types: []any{42}})
	if err == nil || !strings.Contains(err.Error(), "can't register int") {
		t.Fatalf("got %v", err)
	}
}

func TestTypeKey(t *testing.T) {
	tests := []struct {
		v    any
		want string
	}{
		{models.User{}, fixture + "models.User"},
		{models.Page[int]{}, fixture + "models.Page"},
		{ts.String, "github.com/reusserdesign/laravel-go-typescript-transformer/ts.Keyword"},
		{0, "int"},
	}
	for _, tt := range tests {
		if got := transformer.TypeKey(tt.v); got != tt.want {
			t.Errorf("TypeKey(%T) = %q, want %q", tt.v, got, tt.want)
		}
	}
	if transformer.TypeKey(nil) != "" {
		t.Error("TypeKey(nil) is not empty")
	}
}

func TestManifestSkipsUnchangedFilesAndDeletesStaleOnes(t *testing.T) {
	dir := t.TempDir()
	cfg := transformer.Config{OutputDirectory: dir, Manifest: true, Writer: transformer.ModuleWriter{}}
	_, first := run(t, cfg)
	if len(first.Written) != 4 {
		t.Fatalf("first run wrote %v", first.Written)
	}
	if _, err := os.Stat(filepath.Join(dir, transformer.ManifestFile)); err != nil {
		t.Fatal(err)
	}
	_, second := run(t, cfg)
	if len(second.Written) != 0 || len(second.Deleted) != 0 {
		t.Fatalf("second run wrote %v and deleted %v", second.Written, second.Deleted)
	}

	// A deleted file is written again.
	if err := os.Remove(filepath.Join(dir, "types", "enums", "index.ts")); err != nil {
		t.Fatal(err)
	}
	_, third := run(t, cfg)
	if len(third.Written) != 1 {
		t.Fatalf("third run wrote %v", third.Written)
	}

	// Leaving the requests package out deletes its module.
	cfg.Transformers = []transformer.Transformer{transformer.EnumTransformer{}, transformer.StructTransformer{Filter: func(t *transformer.Type) bool {
		return t.Marked() && !strings.Contains(t.Key(), "requests.")
	}}}
	_, fourth := run(t, cfg)
	if want := filepath.Join(dir, "types", "requests", "index.ts"); !slices.Equal(fourth.Deleted, []string{want}) {
		t.Fatalf("fourth run deleted %v", fourth.Deleted)
	}
	if _, err := os.Stat(filepath.Join(dir, "types", "requests", "index.ts")); !os.IsNotExist(err) {
		t.Fatalf("stale module kept: %v", err)
	}
}

func TestWithoutManifestEveryFileIsWritten(t *testing.T) {
	dir := t.TempDir()
	run(t, transformer.Config{OutputDirectory: dir})
	_, again := run(t, transformer.Config{OutputDirectory: dir})
	if len(again.Written) != 1 {
		t.Fatalf("wrote %v", again.Written)
	}
	if _, err := os.Stat(filepath.Join(dir, transformer.ManifestFile)); !os.IsNotExist(err) {
		t.Fatal("manifest written without Manifest")
	}
}

func TestFormatterGetsTheWrittenFiles(t *testing.T) {
	var got []string
	formatter := transformer.FormatterFunc(func(_ context.Context, files []string) error {
		got = files
		return nil
	})
	_, result := run(t, transformer.Config{Formatter: formatter, Writer: transformer.ModuleWriter{}})
	if !slices.Equal(got, result.Written) || len(got) != 4 {
		t.Fatalf("formatted %v, wrote %v", got, result.Written)
	}
}

func TestCommandFormatterRunsTheCommand(t *testing.T) {
	dir := t.TempDir()
	formatter := transformer.CommandFormatter{Command: []string{"sh", "-c", `for f in "$@"; do echo "// formatted" >> "$f"; done`, "sh"}}
	files, _ := run(t, transformer.Config{OutputDirectory: dir, Formatter: formatter})
	if !strings.HasSuffix(files["types.d.ts"], "// formatted\n") {
		t.Fatalf("not formatted:\n%s", files["types.d.ts"])
	}

	failing := transformer.CommandFormatter{Command: []string{"sh", "-c", "echo broken >&2; exit 3"}}
	_, err := program(t).Transform(context.Background(), transformer.Config{OutputDirectory: t.TempDir(), Formatter: failing})
	if err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("got %v", err)
	}
	if err := (transformer.CommandFormatter{}).Format(context.Background(), []string{"x"}); err != nil {
		t.Fatal(err)
	}
}

func TestBuiltInFormatters(t *testing.T) {
	if got := transformer.PrettierFormatter().Command; !slices.Equal(got, []string{"npx", "--yes", "prettier", "--write"}) {
		t.Errorf("prettier: %v", got)
	}
	if got := transformer.EslintFormatter().Command; !slices.Equal(got, []string{"npx", "--yes", "eslint", "--fix", "--no-ignore"}) {
		t.Errorf("eslint: %v", got)
	}
}

func TestTransformLoadsRegisteredPackages(t *testing.T) {
	dir := t.TempDir()
	result, err := transformer.Transform(context.Background(), transformer.Config{
		Dir:             "..",
		OutputDirectory: dir,
		Types:           []any{models.Settings{}},
		Locate:          locate,
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "types.d.ts"))
	if err != nil {
		t.Fatal(err)
	}
	// The registered type's package is loaded, so its marked types are
	// transformed too.
	assertContains(t, string(data), "declare namespace models {\n", "    export type Settings = {\n", "    export type User = {\n")
	assertMissing(t, string(data), "namespace requests")
	if len(result.Transformed) == 0 {
		t.Fatal("nothing transformed")
	}
}

func TestLoadReportsBrokenPackages(t *testing.T) {
	dir := t.TempDir()
	write := func(name, contents string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module broken\n\ngo 1.27\n")
	write("broken.go", "package broken\n\nvar x int = \"no\"\n")
	_, err := transformer.Load(context.Background(), dir, "./...")
	if err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("got %v", err)
	}
}

func TestLoadWithoutPatternsLoadsNothing(t *testing.T) {
	p, err := transformer.Load(context.Background(), ".")
	if err != nil {
		t.Fatal(err)
	}
	items, _, err := p.Collect(transformer.Config{})
	if err != nil || len(items) != 0 {
		t.Fatalf("got %v, %v", items, err)
	}
}

func TestMainModule(t *testing.T) {
	if got := program(t).MainModule(); got != "github.com/reusserdesign/laravel-go-typescript-transformer" {
		t.Errorf("got %q", got)
	}
}

func TestDefaultLocationIsRelativeToTheMainModule(t *testing.T) {
	items, _, err := program(t).Collect(transformer.Config{Types: []any{models.User{}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Name == "User" && strings.HasSuffix(item.Key, "models.User") {
			if !slices.Equal(item.Location, []string{"internal", "fixture", "models"}) {
				t.Errorf("got %v", item.Location)
			}

			return
		}
	}
	t.Fatal("User not collected")
}
