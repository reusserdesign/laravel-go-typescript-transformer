# TypeScript Transformer for Laravel for Go

Transform Go types into TypeScript definitions in a [Laravel for Go](https://go.laravel.com) application, after [spatie/laravel-typescript-transformer](https://github.com/spatie/laravel-typescript-transformer) and its core, [spatie/typescript-transformer](https://github.com/spatie/typescript-transformer).

This struct...

```go
//typescript:transform
type User struct {
	ID      int64      `json:"id"`
	Name    string     `json:"name"`
	Address *string    `json:"address"`
	Plan    enums.Plan `json:"plan"`
}
```

...and this enum...

```go
//typescript:transform
type Plan string

const (
	Free Plan = "free"
	Pro  Plan = "pro"
)
```

...are written to `resources/types/generated.d.ts` as:

```ts
declare namespace enums {
    export type Plan = 'free' | 'pro';
}
declare namespace models {
    export type User = {
        id: number;
        name: string;
        address: string | null;
        plan: enums.Plan;
    };
}
```

Types are read from source with `go/packages` and `go/types`, and typed the way `encoding/json` marshals them, so the TypeScript matches what your handlers and Inertia pages send.

## Install

```shell
go get github.com/reusserdesign/laravel-go-typescript-transformer
```

In `bootstrap/app.go`, install the package:

```go
import typescript "github.com/reusserdesign/laravel-go-typescript-transformer"

Packages: []laravel.Package{
	typescript.New(),
},
```

Mark the types to transform, then run the command:

```shell
laravel typescript:transform
```

Include the output in `tsconfig.json`, such as `"include": ["resources/js/**/*", "resources/types/**/*"]`. The command reads Go source, so it needs the Go toolchain and runs where you develop, not in a production binary.

## Configuration

| Variable | Default | |
| --- | --- | --- |
| `TYPESCRIPT_TRANSFORMER_PATHS` | `./...` | Package patterns to scan for marked types, separated by commas |
| `TYPESCRIPT_TRANSFORMER_OUTPUT_DIRECTORY` | `resources/types` | Where files are written, relative to `APP_BASE_PATH` |
| `TYPESCRIPT_TRANSFORMER_WRITER` | `global` | `global`, `flat` or `module`: see [Writers](#writers) |
| `TYPESCRIPT_TRANSFORMER_OUTPUT_FILE` | `generated.d.ts` (`generated.ts` for `flat`) | The file the global and flat writers write |
| `TYPESCRIPT_TRANSFORMER_FORMATTER` | none | `prettier` or `eslint`, run with `npx` on the files that changed |
| `TYPESCRIPT_TRANSFORMER_NATIVE_ENUMS` | `false` | Write TypeScript enums rather than unions of the values |
| `TYPESCRIPT_TRANSFORMER_NULL_TO_OPTIONAL` | `false` | Write `name?: string` rather than `name: string \| null` |
| `TYPESCRIPT_TRANSFORMER_MANIFEST` | `true` | Keep `typescript-transformer-manifest.json`, so unchanged files aren't rewritten and files no longer produced are deleted |

Change anything else in code. The configure function gets the settings read from the environment:

```go
import "github.com/reusserdesign/laravel-go-typescript-transformer/transformer"

typescript.New(func(cfg *typescript.Config) {
	cfg.Types = append(cfg.Types, models.User{})
	cfg.Replacements["github.com/shopspring/decimal.Decimal"] = transformer.Raw("string")
	cfg.Transformers = []transformer.Transformer{
		transformer.EnumTransformer{},
		transformer.StructTransformer{Interface: true},
	}
})
```

## Choosing types

A `//typescript:transform` comment on a type marks it, as the `#[TypeScript]` attribute marks a PHP class. Other directives in the type's doc comment:

| Directive | PHP | |
| --- | --- | --- |
| `//typescript:transform` | `#[TypeScript]` | Transform the type |
| `//typescript:transform name=UserResource` | `#[TypeScript(name: ...)]` | Under another name |
| `//typescript:transform location=Data.Users` | `#[TypeScript(location: [...])]` | In another namespace or module |
| `//typescript:hidden` | `#[Hidden]` | Never transform it, even when registered |
| `//typescript:optional` | `#[Optional]` on the class | Make every property optional |

A directive on a parenthesized `type ( ... )` block applies to every type in it.

Types may also be registered explicitly, which loads their packages even when `TYPESCRIPT_TRANSFORMER_PATHS` leaves them out:

```go
cfg.Types = append(cfg.Types, models.User{}, models.Plan(""))
```

A type is placed by its import path relative to the main module, so `app/models.User` is `models.User`, and `app/http/requests.StorePost` is `http.requests.StorePost`. Set `cfg.Locate` to place them differently.

## Typing

| Go | TypeScript |
| --- | --- |
| `bool` | `boolean` |
| integers and floats | `number` |
| `string` | `string` |
| `[]byte` | `string` (base64) |
| `[]T`, `[N]T` | `T[]` |
| `map[K]V` | `Record<K, V>` |
| `*T` | `T \| null` |
| `any` | `any` |
| other interfaces, `error`, functions | `unknown` |
| `struct { ... }` | `{ ... }` |
| a type parameter `T` | `T` |
| `time.Time`, `date.Date`, `numeric.Decimal`, `uuid.UUID` | `string` |
| `time.Duration`, `json.Number` | `number` |
| `db.JSON[T]` | `T` |
| `*pagination.Paginator[T]` and the simple and cursor paginators | `Laravel.Paginator<T> \| null` and friends |
| a transformed type | a reference to it, such as `models.User` |
| any other type with `MarshalText` | `string` |
| any other struct, or type with `MarshalJSON` | `unknown` |
| any other named type | its underlying type |

Struct fields follow `encoding/json`: unexported fields and `json:"-"` are left out, `json` tag names are used, embedded structs' fields are promoted (with the same rules for clashing names), and `json:",string"` writes `string`. `omitempty` and `omitzero` make a property optional, so a model's unloaded relationship, tagged `json:"user,omitzero"`, is `user?: models.User | null`. A struct transforms with its type parameters: `type Page[T any] struct` is `Page<T>`.

A `typescript` struct tag changes one field, as the PHP property attributes do:

```go
type Post struct {
	Secret string            `typescript:"-"`                                     // #[Hidden]
	Draft  string            `json:"draft" typescript:"optional"`                 // #[Optional]
	Slug   string            `json:"slug" typescript:"readonly"`                  // readonly
	Meta   map[string]string `json:"meta" typescript:"type=Record<Uppercase<string>, string>"` // #[LiteralTypeScriptType]
}
```

`type=` comes last, since the type may contain commas.

The command warns about each type a transformed type refers to that is written as `unknown`, so you can mark it or replace it.

## Enums

Go has no enum declaration, so an enum is a named string or number type with constants of that type in its package. Its cases follow the constants' source order: `export type Plan = 'free' | 'pro';`, or with native enums:

```ts
export enum Plan {
    Free = 'free',
    Pro = 'pro',
}
```

A type that marshals itself, such as an `int` type with a `MarshalText` method, can't be read from its constants. Register its values instead, and they are written as they marshal, each named after its constant:

```go
cfg.Types = append(cfg.Types, transformer.Enum(models.Active, models.Inactive))
```

## Replacements

`cfg.Replacements` maps a type's key, its import path and name, to its TypeScript, as `replaceType` does. `transformer.TypeKey(v)` returns the key of a value's type:

```go
cfg.Replacements["time.Time"] = transformer.Raw("Date")
cfg.Replacements[transformer.TypeKey(money.Amount{})] = transformer.As(ts.Number)
cfg.Replacements["app/support.Wrapped"] = transformer.Arg(0) // Wrapped[T] is T
cfg.Replacements["app/support.Pair"] = func(args []ts.Node) ts.Node {
	return ts.Tuple(args)
}
```

The package starts from `transformer.DefaultReplacements()`, the Go counterpart of the Laravel package replacing Carbon with `string`.

## Transformers and providers

Transformers are tried in order until one transforms the type. The defaults are `EnumTransformer` and `StructTransformer`, both for marked and registered types. `Filter: transformer.All` transforms every struct or enum in the scanned packages instead, as the PHP `ClassTransformer` subclasses do, and `StructTransformer{Interface: true}` writes `interface` declarations.

A transformer of your own gets the type and a context that writes Go types as TypeScript:

```go
transformer.TransformerFunc(func(c *transformer.Context, t *transformer.Type) (*transformer.Transformed, error) {
	if !strings.HasSuffix(t.Name(), "Resource") || t.Struct() == nil {
		return nil, nil // try the next transformer
	}

	return &transformer.Transformed{
		Key: t.Key(), Name: c.Name, Location: c.Location, Export: true,
		Node: ts.Alias{Name: c.Name, Type: ts.ObjectLiteral(c.Properties(t.Struct(), true))},
	}, nil
})
```

Providers add types that don't come from Go source, as the PHP transformed providers do. `transformer.LaravelTypes`, installed by default, provides the paginators' types, written only when something refers to them.

## Writers

| `TYPESCRIPT_TRANSFORMER_WRITER` | Writer | |
| --- | --- | --- |
| `global` | `GlobalNamespaceWriter` | One declaration file, with a `declare namespace` for each location. Types refer to each other by qualified name. |
| `flat` | `FlatModuleWriter` | One module exporting every type, without namespaces. Two types with the same name are an error. |
| `module` | `ModuleWriter` | A module for each location, such as `models/index.ts`, importing what it refers to from the others with `import { type User }`, and aliasing clashing names as `UserImport`. |

Native enums in a declaration file are types only. Use the module writer for enums with values at run time.

## Commands

| Command | |
| --- | --- |
| `typescript:transform [--path=./models]... [--output=dir] [--format] [--watch]` | Transform and write. `--path` scans other packages, `--output` writes elsewhere, `--format` runs Prettier when no formatter is configured, and `--watch` transforms again whenever a Go file changes, until Ctrl+C. |

The transforming itself lives in the `transformer` package, which doesn't need an application, so it may also run from `go generate`:

```go
result, err := transformer.Transform(ctx, transformer.Config{
	Paths:           []string{"./models"},
	OutputDirectory: "resources/types",
	Writer:          transformer.GlobalNamespaceWriter{Path: "generated.d.ts"},
	Replacements:    transformer.DefaultReplacements(),
})
```

## Differences from the PHP packages

- Directives in doc comments and `typescript` struct tags stand in for attributes. Types are typed from Go's own types rather than docblocks, so there is nothing like `@var` to add.
- Enums must be marked or registered, like structs: a string type with constants is too common in Go to transform them all. `Filter: transformer.All` brings back the PHP behavior.
- `typescript:install` is left out: there is no service provider to publish, and the package is configured in `bootstrap/app.go`.
- The output is indented and uses semicolons, so it reads well without a formatter. Module imports use `import { type ... }`, which works with `verbatimModuleSyntax`.
- The paginators' types match Laravel for Go's JSON, which is Laravel's `toArray` shape, rather than the PHP package's API resource shape.
- Left out: the controller and route providers (typed route helpers are a job for a Wayfinder port), Laravel Data support, `AdditionalImport` and `%placeholder%` references in literal types, visitor hooks and loggers. `--watch` polls the Go files once a second rather than running a file watcher.

## Testing this package

```shell
go test ./...
```

The tests transform the fixture packages in `internal/fixture`, and run `typescript:transform` in a test application.

## Credits

Ported from [spatie/laravel-typescript-transformer](https://github.com/spatie/laravel-typescript-transformer) and [spatie/typescript-transformer](https://github.com/spatie/typescript-transformer) by Ruben Van Assche and Spatie, both MIT licensed. The JSON field rules are adapted from Go's `encoding/json`, BSD licensed.

## License

MIT. See [LICENSE](LICENSE).
