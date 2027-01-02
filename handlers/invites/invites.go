// Package invites handles family member invite links.
package invites

import (
	"errors"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	passkeys "github.com/WendellAdriel/laravel-go-passkeys"

	"app/accounts"
	"app/handlers/oauth"
	"app/models"
	"app/services"
)

type form struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (f *form) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Password, rule.Required, rule.Min(accounts.MinPassword).Message("Use at least :min characters."), hash.Password),
	)
}

func Show(r *web.Request) *web.Response {
	token := r.PathValue("token")
	invite, err := accounts.FindActiveInvite(r, token)
	if errors.Is(err, accounts.ErrInvalidInvite) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	folderName := ""
	if invite.FolderID != nil {
		if folder, err := model.Query[models.Folder]().Find(r, *invite.FolderID); err == nil {
			folderName = folder.Name
		}
	}

	authError, _ := r.Session().Value[string]("auth_error")
	if authError != "" {
		r.Session().Forget("auth_error")
	}

	props := inertia.Props{
		"token":       token,
		"email":       invite.Email,
		"folderName":  folderName,
		"minPassword": accounts.MinPassword,
		"authError":   authError,
	}
	for k, v := range oauth.Props(r) {
		props[k] = v
	}

	return inertia.Render("Invite", props)
}

func Store(r *web.Request) *web.Response {
	token := r.PathValue("token")
	input, err := r.Validate[form]()
	if err != nil {
		return web.Fail(err)
	}

	invite, _ := accounts.FindActiveInvite(r, token)
	user, err := accounts.AcceptInvite(r, services.From(r).Box, token, input.Name, input.Password)
	if errors.Is(err, accounts.ErrInvalidInvite) {
		return web.Abort(http.StatusNotFound)
	}
	if errors.Is(err, accounts.ErrEmailTaken) {
		return web.Fail(&web.InputError{
			Fields: validation.Errors{{Field: "name", Messages: []string{"An account with this email already exists. Sign in instead."}}},
		})
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}
	passkeys.MarkConfirmed(r)

	if invite.FolderID != nil {
		if folder, err := model.Query[models.Folder]().Find(r, *invite.FolderID); err == nil {
			role := models.MemberRoleViewer
			if invite.FolderRole != nil && *invite.FolderRole != "" {
				role = *invite.FolderRole
			}
			services.From(r).PublishFolderMemberChanged(r, folder, user.ID, role, "")
		} else {
			services.From(r).NotifyAgentUsers(user.ID)
		}
		return web.Redirect("/folders/" + itoa(*invite.FolderID))
	}

	return web.Redirect("/")
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}

	return string(buf[i:])
}
