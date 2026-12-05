package transformer

import "github.com/reusserdesign/laravel-go-typescript-transformer/ts"

// Provider adds transformed types that don't come from Go source, after the
// PHP TransformedProvider.
type Provider interface {
	Provide(c *Context) ([]*Transformed, error)
}

// ProviderFunc adapts a function to a [Provider].
type ProviderFunc func(c *Context) ([]*Transformed, error)

// Provide implements [Provider].
func (f ProviderFunc) Provide(c *Context) ([]*Transformed, error) { return f(c) }

// LaravelTypes provides the TypeScript for Laravel for Go's paginators, as
// the PHP package provides LengthAwarePaginator and CursorPaginator, under
// the Laravel location: Laravel.Paginator<T>, Laravel.SimplePaginator<T> and
// Laravel.CursorPaginator<T>. Each matches the JSON its Go type marshals
// to, and is written only when a transformed type refers to it, such as a
// field of type *pagination.Paginator[models.Post].
var LaravelTypes Provider = ProviderFunc(func(*Context) ([]*Transformed, error) {
	nullableString := ts.Union{ts.String, ts.Null}
	nullableNumber := ts.Union{ts.Number, ts.Null}
	data := ts.Property{Name: "data", Type: ts.Array{Of: ts.Identifier("T")}}
	provided := func(name string, props ...ts.Property) *Transformed {
		return &Transformed{
			Key:              "go.laravel.com/pagination." + name,
			Name:             name,
			Location:         []string{"Laravel"},
			Node:             ts.Alias{Name: name, TypeParams: []string{"T"}, Type: ts.ObjectLiteral(props)},
			Export:           true,
			OnlyIfReferenced: true,
		}
	}

	return []*Transformed{
		provided("Paginator",
			ts.Property{Name: "current_page", Type: ts.Number},
			data,
			ts.Property{Name: "first_page_url", Type: ts.String},
			ts.Property{Name: "from", Type: nullableNumber},
			ts.Property{Name: "last_page", Type: ts.Number},
			ts.Property{Name: "last_page_url", Type: ts.String},
			ts.Property{Name: "links", Type: ts.Array{Of: ts.ObjectLiteral{
				{Name: "url", Type: nullableString},
				{Name: "label", Type: ts.String},
				{Name: "page", Type: nullableNumber, Optional: true},
				{Name: "active", Type: ts.Boolean},
			}}},
			ts.Property{Name: "next_page_url", Type: nullableString},
			ts.Property{Name: "path", Type: ts.String},
			ts.Property{Name: "per_page", Type: ts.Number},
			ts.Property{Name: "prev_page_url", Type: nullableString},
			ts.Property{Name: "to", Type: nullableNumber},
			ts.Property{Name: "total", Type: ts.Number},
		),
		provided("SimplePaginator",
			ts.Property{Name: "current_page", Type: ts.Number},
			ts.Property{Name: "current_page_url", Type: ts.String},
			data,
			ts.Property{Name: "first_page_url", Type: ts.String},
			ts.Property{Name: "from", Type: nullableNumber},
			ts.Property{Name: "next_page_url", Type: nullableString},
			ts.Property{Name: "path", Type: ts.String},
			ts.Property{Name: "per_page", Type: ts.Number},
			ts.Property{Name: "prev_page_url", Type: nullableString},
			ts.Property{Name: "to", Type: nullableNumber},
		),
		provided("CursorPaginator",
			data,
			ts.Property{Name: "path", Type: ts.String},
			ts.Property{Name: "per_page", Type: ts.Number},
			ts.Property{Name: "next_cursor", Type: nullableString},
			ts.Property{Name: "next_page_url", Type: nullableString},
			ts.Property{Name: "prev_cursor", Type: nullableString},
			ts.Property{Name: "prev_page_url", Type: nullableString},
		),
	}, nil
})
