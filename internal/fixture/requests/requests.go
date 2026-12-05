// Package requests refers to types in other packages, and declares a User
// of its own, so the module writer has to alias an import.
package requests

import (
	"github.com/reusserdesign/laravel-go-typescript-transformer/internal/fixture/enums"
	"github.com/reusserdesign/laravel-go-typescript-transformer/internal/fixture/models"
)

// User clashes with models.User.
//
//typescript:transform
type User struct {
	Model models.User `json:"model"`
	Plan  enums.Plan  `json:"plan"`
}
