// Package models holds model fixtures, shaped like Laravel for Go models.
package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/pagination"

	"github.com/reusserdesign/laravel-go-typescript-transformer/internal/fixture/enums"
)

// User is a model.
//
//typescript:transform
type User struct {
	model.Model

	ID              int64             `json:"id"`
	Name            string            `json:"name"`
	EmailVerifiedAt *time.Time        `json:"email_verified_at"`
	Password        string            `json:"-"`
	Plan            enums.Plan        `json:"plan"`
	Settings        db.JSON[Settings] `json:"settings"`
	Balance         numeric.Decimal   `json:"balance"`
	Posts           []Post            `json:"posts,omitzero" model:"has_many"`
	CreatedAt       time.Time         `json:"created_at"`
	internal        string
}

// Settings is stored in a JSON column.
//
//typescript:transform
type Settings struct {
	Theme string `json:"theme"`
}

// Timestamps is embedded and not transformed itself.
type Timestamps struct {
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Post embeds Timestamps.
//
//typescript:transform
type Post struct {
	model.Model

	ID int64 `json:"id"`
	Timestamps
	Title  string         `json:"title"`
	Tags   []string       `json:"tags"`
	Meta   map[string]any `json:"meta"`
	Author *User          `json:"author,omitempty" model:"belongs_to"`
}

// Page is generic.
//
//typescript:transform
type Page[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

// Profile is renamed and moved.
//
//typescript:transform name=UserResource location=Data.Users
type Profile struct {
	Bio string `json:"bio"`
}

// Secret is hidden even though it is marked.
//
//typescript:hidden
//typescript:transform
type Secret struct {
	Token string `json:"token"`
}

// Untouched is not marked.
type Untouched struct {
	X int `json:"x"`
}

// ID is a named number that is not transformed.
type ID int64

// Tags is a named slice of a transformed type.
type Tags []Settings

// Tree refers to itself.
type Tree map[string]Tree

// Base is embedded through a pointer.
type Base struct {
	Kind string `json:"kind"`
}

// Conflict and Other both have Name at the same depth.
type Conflict struct {
	Name string
}

// Other has Name too.
type Other struct {
	Name string
}

// Feed covers the remaining field rules.
//
//typescript:transform
type Feed struct {
	*Base
	Conflict
	Other
	Posts     *pagination.Paginator[Post] `json:"posts"`
	Untouched Untouched                   `json:"untouched"`
	ID        ID                          `json:"id"`
	Tags      Tags                        `json:"tags"`
	Tree      Tree                        `json:"tree"`
	Raw       []byte                      `json:"raw"`
	Count     int64                       `json:"count,string"`
	Score     float64                     `json:"score" typescript:"readonly"`
	Extra     map[string]string           `json:"extra" typescript:"type=Record<Uppercase<string>, string>"`
	Inline    struct {
		A int `json:"a"`
	} `json:"inline"`
	Skip     string             `typescript:"-"`
	Opt      string             `typescript:"optional"`
	Matrix   [][]float64        `json:"matrix"`
	Anything any                `json:"anything"`
	Err      error              `json:"err"`
	Plans    map[enums.Plan]int `json:"plans"`
	Pages    Page[User]         `json:"pages"`
	Status   enums.Status       `json:"status"`
	Nested   []*Settings        `json:"nested"`
	Hyphen   string             `json:"hyphen-name"`
	Func     func()             `json:"-"`
	Fixed    [2]string          `json:"fixed"`
	Numbers  map[int]bool       `json:"numbers"`
}

// Options makes every property optional.
//
//typescript:transform
//typescript:optional
type Options struct {
	A string `json:"a"`
	B *int   `json:"b"`
}

// Grouped types share the directive of their block.
//
//typescript:transform
type (
	// First is in a block.
	First struct {
		A string `json:"a"`
	}
	// Second is in a block.
	Second struct {
		B First `json:"b"`
	}
)
