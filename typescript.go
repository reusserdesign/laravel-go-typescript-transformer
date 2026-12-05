// Package typescript transforms Go types into TypeScript definitions in a
// Laravel for Go application, after spatie/laravel-typescript-transformer.
//
// Install it in bootstrap/app.go:
//
//	Packages: []laravel.Package{typescript.New()},
//
// mark the types to transform with a //typescript:transform comment, the
// way the #[TypeScript] attribute marks PHP classes:
//
//	//typescript:transform
//	type User struct {
//		ID   int64  `json:"id"`
//		Name string `json:"name"`
//	}
//
// and run laravel typescript:transform to write resources/types/generated.d.ts:
//
//	declare namespace models {
//	    export type User = {
//	        id: number;
//	        name: string;
//	    };
//	}
//
// The transforming itself lives in the transformer subpackage, which doesn't
// need an application.
package typescript

import (
	"context"
	"errors"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"github.com/reusserdesign/laravel-go-typescript-transformer/transformer"
)

// Config is the package's settings: what to transform and where to write it.
// It is the transformer package's Config, filled from the environment.
type Config = transformer.Config

// TypeScript is the package.
type TypeScript struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package. Each configure function changes the settings read
// from the environment, such as registering types or replacements:
//
//	typescript.New(func(cfg *typescript.Config) {
//		cfg.Types = append(cfg.Types, models.User{}, transformer.Enum(models.Active, models.Inactive))
//		cfg.Replacements["github.com/shopspring/decimal.Decimal"] = transformer.Raw("string")
//	})
func New(configure ...func(cfg *Config)) *TypeScript {
	return &TypeScript{configure: configure}
}

// From returns the TypeScript package that ctx's application installed.
func From(ctx context.Context) *TypeScript {
	return laravel.ServicesOf[*TypeScript](ctx)
}

// Config returns the settings.
func (t *TypeScript) Config() Config {
	return t.config
}

// Transform transforms the configured types and writes them, as
// typescript:transform does.
func (t *TypeScript) Transform(ctx context.Context) (*transformer.Result, error) {
	return transformer.Transform(ctx, t.config)
}

// Register installs the package: its settings, its service and the
// typescript:transform command.
func (t *TypeScript) Register(app *laravel.Registrar) error {
	cfg := configFromEnv(app.Env(), app.Config())
	for _, change := range t.configure {
		change(&cfg)
	}
	t.config = cfg
	app.Services(t)
	app.Commands(&Transform{typescript: t})

	return nil
}

// configFromEnv reads the settings:
//
//	TYPESCRIPT_TRANSFORMER_PATHS             ./...
//	TYPESCRIPT_TRANSFORMER_OUTPUT_DIRECTORY  resources/types
//	TYPESCRIPT_TRANSFORMER_WRITER            global, flat or module
//	TYPESCRIPT_TRANSFORMER_OUTPUT_FILE       generated.d.ts (global), generated.ts (flat)
//	TYPESCRIPT_TRANSFORMER_FORMATTER         prettier, eslint or empty
//	TYPESCRIPT_TRANSFORMER_NATIVE_ENUMS      false
//	TYPESCRIPT_TRANSFORMER_NULL_TO_OPTIONAL  false
//	TYPESCRIPT_TRANSFORMER_MANIFEST          true
func configFromEnv(env *config.Env, app *config.Config) Config {
	paths := env.List("TYPESCRIPT_TRANSFORMER_PATHS")
	if len(paths) == 0 {
		paths = []string{"./..."}
	}
	file := env.String("TYPESCRIPT_TRANSFORMER_OUTPUT_FILE", "")
	writer := env.Value("TYPESCRIPT_TRANSFORMER_WRITER", transformer.Writer(transformer.GlobalNamespaceWriter{Path: or(file, "generated.d.ts")}),
		func(value string) (transformer.Writer, error) {
			switch strings.ToLower(strings.TrimSpace(value)) {
			case "global", "":
				return transformer.GlobalNamespaceWriter{Path: or(file, "generated.d.ts")}, nil
			case "flat":
				return transformer.FlatModuleWriter{Path: or(file, "generated.ts")}, nil
			case "module":
				return transformer.ModuleWriter{Path: "."}, nil
			}

			return nil, errors.New("isn't global, flat or module")
		})
	formatter := env.Value("TYPESCRIPT_TRANSFORMER_FORMATTER", transformer.Formatter(nil),
		func(value string) (transformer.Formatter, error) {
			switch strings.ToLower(strings.TrimSpace(value)) {
			case "", "none":
				return nil, nil
			case "prettier":
				return transformer.PrettierFormatter(), nil
			case "eslint":
				return transformer.EslintFormatter(), nil
			}

			return nil, errors.New("isn't prettier, eslint or empty")
		})
	if f, ok := formatter.(transformer.CommandFormatter); ok {
		f.Dir = app.App.BasePath
		formatter = f
	}

	return Config{
		Dir:             app.App.BasePath,
		Paths:           paths,
		OutputDirectory: env.String("TYPESCRIPT_TRANSFORMER_OUTPUT_DIRECTORY", "resources/types"),
		Writer:          writer,
		Formatter:       formatter,
		Providers:       []transformer.Provider{transformer.LaravelTypes},
		Replacements:    transformer.DefaultReplacements(),
		NativeEnums:     env.Bool("TYPESCRIPT_TRANSFORMER_NATIVE_ENUMS", false),
		NullToOptional:  env.Bool("TYPESCRIPT_TRANSFORMER_NULL_TO_OPTIONAL", false),
		Manifest:        env.Bool("TYPESCRIPT_TRANSFORMER_MANIFEST", true),
	}
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}

	return s
}
