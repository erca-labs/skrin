// Package people serves the People tab under Admin: everyone with an account,
// invites waiting for an answer, reset links, and blocking, removing, or
// bringing back someone.
package people

import (
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/internal/realtime"
	"app/internal/storage"
	"app/models"
	"app/services"
)

type inviteForm struct {
	Email string `json:"email"`
}

func (f *inviteForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255),
			model.Unique[models.User]().Message("This email already has an account here, or had one that was removed less than 30 days ago.")),
	)
}

// Index lists everyone with an account and the invites nobody has answered.
// Storage comes from the cached folder sizes, so the page never waits for a
// walk of the disk, and each folder counts once, for the person who owns it.
func Index(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	svc := services.From(r)

	list, err := accounts.ListPeople(r, svc.Box)
	if err != nil {
		return web.Fail(err)
	}
	invites, err := accounts.ListPendingInvites(r)
	if err != nil {
		return web.Fail(err)
	}

	links, err := accounts.ListActiveResetLinks(r)
	if err != nil {
		return web.Fail(err)
	}

	var all []string
	for _, roots := range list.Roots {
		all = append(all, roots...)
	}

	notice, _ := r.Session().Pull[string]("notice")
	inviteURL, _ := r.Session().Pull[string]("invite_url")
	inviteFor, _ := r.Session().Pull[string]("invite_for")
	resetURL, _ := r.Session().Pull[string]("reset_url")
	resetFor, _ := r.Session().Pull[string]("reset_for")

	return inertia.Render("People", inertia.Props{
		"user":    current,
		"people":  list.People,
		"removed": list.Removed,
		"invites": invites,
		"storage": svc.StatsProp(all, func(counted map[string]storage.FolderStats) map[int64]int64 {
			used := make(map[int64]int64, len(list.Roots))
			for _, person := range list.People {
				used[person.ID] = 0
			}
			for id, roots := range list.Roots {
				for _, root := range roots {
					used[id] += counted[root].Bytes()
				}
			}

			return used
		}),
		"notice":     notice,
		"inviteUrl":  inviteURL,
		"inviteFor":  inviteFor,
		"resetLinks": links,
		"resetUrl":   resetURL,
		"resetFor":   resetFor,
	})
}

// StoreInvite makes an invite to the server without a folder, shown once.
func StoreInvite(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	input, err := r.Validate[inviteForm]()
	if err != nil {
		return web.Fail(err)
	}

	invite, token, err := accounts.CreateInvite(r, current.ID, input.Email)
	if err != nil {
		return web.Fail(err)
	}

	r.Session().Flash("invite_url", "/invites/"+token)
	r.Session().Flash("invite_for", invite.Email)

	return web.RedirectRoute("people")
}

// DestroyInvite cancels an invite nobody has accepted, with or without a folder.
func DestroyInvite(r *web.Request) *web.Response {
	id, err := r.PathInt("invite")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	cancelled, err := accounts.CancelInvite(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if !cancelled {
		return web.Abort(http.StatusNotFound)
	}

	return web.RedirectRoute("people")
}

type resetLinkForm struct {
	UserID int64 `json:"user_id"`
}

func (f *resetLinkForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.UserID, rule.Required))
}

// StoreResetLink makes a single-use reset link for a member, shown once.
func StoreResetLink(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	input, err := r.Validate[resetLinkForm]()
	if err != nil {
		return web.Fail(err)
	}
	member, err := model.Query[models.User]().WhereNull("removed_at").Find(r, input.UserID)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.Fail(&web.InputError{Fields: validation.Errors{{Field: "user_id", Messages: []string{"Choose someone on this server."}}}})
		}

		return web.Fail(err)
	}
	if member.ID == current.ID {
		return web.Fail(&web.InputError{Fields: validation.Errors{{Field: "user_id", Messages: []string{"Change your own password in Account."}}}})
	}
	if member.IsBlocked() {
		return web.Fail(&web.InputError{Fields: validation.Errors{{Field: "user_id", Messages: []string{member.Name + " is blocked. Unblock them first."}}}})
	}

	_, token, err := accounts.CreateResetLink(r, member.ID, &current.ID, accounts.ResetLinkTTL)
	if err != nil {
		return web.Fail(err)
	}

	r.Session().Flash("reset_url", "/reset/"+token)
	r.Session().Flash("reset_for", member.Name)

	return web.RedirectRoute("people")
}

// DestroyResetLink revokes a reset link before it's used.
func DestroyResetLink(r *web.Request) *web.Response {
	id, err := r.PathInt("link")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	revoked, err := accounts.RevokeResetLink(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if !revoked {
		return web.Abort(http.StatusNotFound)
	}

	return web.RedirectRoute("people")
}

// Block stops someone from signing in or syncing until they're unblocked.
func Block(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	person, err := accounts.Block(r, models.CurrentUser(r), id)
	if res := refused(err); res != nil {
		return res
	}
	syncPeople(r)
	services.From(r).PublishUserRevoked(r, person.ID, realtime.ReasonAccountBlocked)

	r.Session().Flash("notice", "Blocked "+person.Name+". They're signed out everywhere, their devices stopped syncing, and their links are paused.")

	return web.RedirectRoute("people")
}

// Unblock lets someone in again. Their devices and links work as before.
func Unblock(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	person, err := accounts.Unblock(r, id)
	if res := refused(err); res != nil {
		return res
	}
	syncPeople(r)

	r.Session().Flash("notice", "Unblocked "+person.Name+". They can sign in again, and their devices sync again.")

	return web.RedirectRoute("people")
}

// Destroy removes someone. They're locked out now, and their account and
// private files are deleted for good after 30 days unless Restore undoes it.
func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	person, err := accounts.Remove(r, models.CurrentUser(r), id)
	if res := refused(err); res != nil {
		return res
	}
	syncPeople(r)
	services.From(r).PublishUserRevoked(r, person.ID, realtime.ReasonAccountRemoved)

	r.Session().Flash("notice", "Removed "+person.Name+". You can undo this for 30 days.")

	return web.RedirectRoute("people")
}

// Restore undoes removing someone.
func Restore(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	person, err := accounts.UndoRemove(r, id)
	if res := refused(err); res != nil {
		return res
	}
	syncPeople(r)

	if person.IsBlocked() {
		r.Session().Flash("notice", person.Name+" is back, but still blocked like before.")
	} else {
		r.Session().Flash("notice", person.Name+" is back, with their files, devices, and links.")
	}

	return web.RedirectRoute("people")
}

func refused(err error) *web.Response {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*db.NotFoundError](err); ok {
		return web.Abort(http.StatusNotFound)
	}
	switch {
	case errors.Is(err, accounts.ErrLastOwner):
		return web.Fail(&web.InputError{Fields: validation.Errors{{Field: "person", Messages: []string{"You're the only owner, so this account can't be blocked or removed."}}}})
	case errors.Is(err, accounts.ErrSelf):
		return web.Fail(&web.InputError{Fields: validation.Errors{{Field: "person", Messages: []string{"You can't block or remove your own account."}}}})
	}

	return web.Fail(err)
}

// syncPeople updates Syncthing for the change. If Syncthing is down or
// refuses, the regular reconcile finishes it.
func syncPeople(r *web.Request) {
	svc := services.From(r)
	if !svc.Engine.Ping(r) {
		svc.MarkSyncDirty()
		return
	}
	if err := accounts.SyncPeopleChange(r, svc.Box, svc.Engine); err != nil {
		svc.MarkSyncDirty()
		slog.WarnContext(r, "syncthing could not follow a change of people", "error", err)
	}
}
