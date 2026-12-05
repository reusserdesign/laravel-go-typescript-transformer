// Package enums holds the enum fixtures.
package enums

import "strings"

// Plan is a string enum.
//
//typescript:transform
type Plan string

// The plans, out of alphabetical order to check that source order is kept.
const (
	Pro  Plan = "pro"
	Free Plan = "free"
)

// Level is an int enum.
//
//typescript:transform
type Level int

// The levels.
const (
	Low Level = iota + 1
	High
)

// Status marshals as text, so only a registration knows its values.
//
//typescript:transform
type Status int

// The statuses.
const (
	Active Status = iota
	Inactive
)

func (s Status) String() string {
	return [...]string{"Active", "Inactive"}[s]
}

// MarshalText implements encoding.TextMarshaler.
func (s Status) MarshalText() ([]byte, error) {
	return []byte(strings.ToLower(s.String())), nil
}

// Quote holds a value that needs escaping.
//
//typescript:transform
type Quote string

// Apostrophe needs escaping in TypeScript.
const Apostrophe Quote = "it's"

// Unmarked is an enum without a directive.
type Unmarked string

// Unmarked values.
const UnmarkedValue Unmarked = "value"

// Empty has no constants.
//
//typescript:transform
type Empty string
