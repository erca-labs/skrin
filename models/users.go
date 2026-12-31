package models

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/model"
)

// Users finds accounts for signing in and leaves out blocked ones. Session
// cookies and remember cookies both go through Find on every request, so a
// blocked account is signed out on its next request.
type Users struct {
	auth.ModelUsers[User]
}

func (Users) Find(ctx context.Context, id string) (*User, error) {
	user, err := model.Query[User]().WhereNull("blocked_at").Find(ctx, id)

	return auth.Found(&user, err)
}

func (Users) FindForLogin(ctx context.Context, email string) (*User, error) {
	user, err := model.Query[User]().WhereNull("blocked_at").WhereEq("email", email).First(ctx)

	return auth.Found(&user, err)
}

func (u Users) FindByEmail(ctx context.Context, email string) (*User, error) {
	return u.FindForLogin(ctx, email)
}
