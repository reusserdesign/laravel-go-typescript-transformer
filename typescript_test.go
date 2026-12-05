package typescript_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	typescript "github.com/reusserdesign/laravel-go-typescript-transformer"
	"github.com/reusserdesign/laravel-go-typescript-transformer/internal/fixture/enums"
	"github.com/reusserdesign/laravel-go-typescript-transformer/transformer"
)

func newApp(t testing.TB, env map[string]string, configure ...func(cfg *typescript.Config)) *laraveltest.Client {
	t.Helper()
	vars := map[string]string{
		"APP_BASE_PATH":                "",
		"TYPESCRIPT_TRANSFORMER_PATHS": "./internal/fixture/...",
	}
	for k, v := range env {
		vars[k] = v
	}

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{typescript.New(configure...)},
	}, laraveltest.Env(vars))
}

func read(t testing.TB, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestTransformWritesTheGlobalDeclarationFile(t *testing.T) {
	out := t.TempDir()
	client := newApp(t, map[string]string{"TYPESCRIPT_TRANSFORMER_OUTPUT_DIRECTORY": out})

	client.Command("typescript:transform").
		AssertSuccessful().
		AssertErrorOutputContains("Transformed 14 types.").
		AssertErrorOutputContains("internal/fixture/models.Untouched is referenced but not transformed").
		AssertOutputContains("generated.d.ts")

	got := read(t, filepath.Join(out, "generated.d.ts"))
	for _, want := range []string{
		"declare namespace internal {\n    namespace fixture {\n",
		"declare namespace Laravel {\n    export type Paginator<T> = {",
		"posts: Laravel.Paginator<internal.fixture.models.Post> | null;",
		"created_at: string;",
		"settings: internal.fixture.models.Settings;",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if _, err := os.Stat(filepath.Join(out, transformer.ManifestFile)); err != nil {
		t.Errorf("no manifest: %v", err)
	}

	// Nothing changed, so nothing is written again.
	client.Command("typescript:transform").AssertSuccessful().AssertOutputMissing("generated.d.ts")
}

func TestTransformTakesPathAndOutputOptions(t *testing.T) {
	out := t.TempDir()
	client := newApp(t, nil)

	client.CommandArgs([]string{"typescript:transform", "--path", "./internal/fixture/enums", "--output", out}).
		AssertSuccessful().
		AssertErrorOutputContains("Transformed 3 types.")

	got := read(t, filepath.Join(out, "generated.d.ts"))
	if !strings.Contains(got, "export type Plan = 'pro' | 'free';") || strings.Contains(got, "models") {
		t.Errorf("got\n%s", got)
	}
}

func TestTheWriterIsChosenFromTheEnvironment(t *testing.T) {
	out := t.TempDir()
	client := newApp(t, map[string]string{
		"TYPESCRIPT_TRANSFORMER_OUTPUT_DIRECTORY": out,
		"TYPESCRIPT_TRANSFORMER_WRITER":           "module",
		"TYPESCRIPT_TRANSFORMER_NATIVE_ENUMS":     "true",
		"TYPESCRIPT_TRANSFORMER_MANIFEST":         "false",
	})
	client.Command("typescript:transform").AssertSuccessful()

	got := read(t, filepath.Join(out, "internal", "fixture", "enums", "index.ts"))
	if !strings.Contains(got, "export enum Plan {") {
		t.Errorf("got\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(out, transformer.ManifestFile)); !os.IsNotExist(err) {
		t.Error("manifest written with TYPESCRIPT_TRANSFORMER_MANIFEST=false")
	}
}

func TestTheFlatWriterAndOutputFile(t *testing.T) {
	out := t.TempDir()
	client := newApp(t, map[string]string{
		"TYPESCRIPT_TRANSFORMER_OUTPUT_DIRECTORY": out,
		"TYPESCRIPT_TRANSFORMER_WRITER":           "flat",
		"TYPESCRIPT_TRANSFORMER_OUTPUT_FILE":      "api.ts",
		"TYPESCRIPT_TRANSFORMER_PATHS":            "./internal/fixture/enums, ./internal/fixture/models",
		"TYPESCRIPT_TRANSFORMER_NULL_TO_OPTIONAL": "true",
	})
	client.Command("typescript:transform").AssertSuccessful()

	got := read(t, filepath.Join(out, "api.ts"))
	for _, want := range []string{"export type User = {", "    email_verified_at?: string;\n", "    plan: Plan;\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestConfigureFunctionsChangeTheSettings(t *testing.T) {
	out := t.TempDir()
	client := newApp(t, map[string]string{"TYPESCRIPT_TRANSFORMER_OUTPUT_DIRECTORY": out}, func(cfg *typescript.Config) {
		cfg.Paths = []string{"./internal/fixture/models"}
		cfg.Types = append(cfg.Types, transformer.Enum(enums.Active, enums.Inactive))
		cfg.Replacements["time.Time"] = transformer.Raw("Date")
	})
	client.Command("typescript:transform").AssertSuccessful()

	got := read(t, filepath.Join(out, "generated.d.ts"))
	for _, want := range []string{"export type Status = 'active' | 'inactive';", "status: internal.fixture.enums.Status;", "created_at: Date;"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestWatchRunsUntilInterrupted(t *testing.T) {
	out := t.TempDir()
	client := newApp(t, map[string]string{"TYPESCRIPT_TRANSFORMER_OUTPUT_DIRECTORY": out})
	client.Command("typescript:transform --watch", laraveltest.Signal(os.Interrupt)).
		AssertSuccessful().
		AssertErrorOutputContains("Watching for changes...").
		AssertErrorOutputContains("Stopped watching.")
	read(t, filepath.Join(out, "generated.d.ts"))
}

func TestTransformFailsOnErrors(t *testing.T) {
	client := newApp(t, map[string]string{"TYPESCRIPT_TRANSFORMER_OUTPUT_DIRECTORY": t.TempDir()}, func(cfg *typescript.Config) {
		cfg.Writer = transformer.FlatModuleWriter{}
	})
	client.Command("typescript:transform").AssertFailed().AssertErrorOutputContains("are both written as User")
}

func TestTheServiceTransformsToo(t *testing.T) {
	out := t.TempDir()
	client := newApp(t, map[string]string{"TYPESCRIPT_TRANSFORMER_OUTPUT_DIRECTORY": out, "TYPESCRIPT_TRANSFORMER_FORMATTER": "prettier"})
	ts := typescript.From(client.Context())
	cfg := ts.Config()
	if cfg.OutputDirectory != out || cfg.Paths[0] != "./internal/fixture/..." || cfg.Manifest != true {
		t.Fatalf("got %+v", cfg)
	}
	if f, ok := cfg.Formatter.(transformer.CommandFormatter); !ok || f.Command[2] != "prettier" {
		t.Fatalf("formatter %#v", cfg.Formatter)
	}
}

func TestInvalidSettingsStopTheApplication(t *testing.T) {
	for name, value := range map[string]string{
		"TYPESCRIPT_TRANSFORMER_WRITER":    "nested",
		"TYPESCRIPT_TRANSFORMER_FORMATTER": "gofmt",
	} {
		_, err := laravel.New(laravel.Options{
			Config:   laraveltest.Config(),
			Env:      config.NewEnv(map[string]string{name: value}),
			Packages: []laravel.Package{typescript.New()},
		})
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%s: got %v", name, value, err)
		}
	}
}

func TestDefaults(t *testing.T) {
	client := newApp(t, nil)
	cfg := typescript.From(client.Context()).Config()
	if cfg.OutputDirectory != "resources/types" {
		t.Errorf("output directory %q", cfg.OutputDirectory)
	}
	if w, ok := cfg.Writer.(transformer.GlobalNamespaceWriter); !ok || w.Path != "generated.d.ts" {
		t.Errorf("writer %#v", cfg.Writer)
	}
	if cfg.Formatter != nil || cfg.NativeEnums || cfg.NullToOptional {
		t.Errorf("got %+v", cfg)
	}
	if _, ok := cfg.Replacements["time.Time"]; !ok {
		t.Error("default replacements missing")
	}
}
