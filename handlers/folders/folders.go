// Package folders manages personal and shared folders, members, and folder invites.
package folders

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/models"
	"app/services"
)

type createForm struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

func (f *createForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Kind, rule.In("", models.FolderKindPersonal, models.FolderKindShared)),
	)
}

type memberForm struct {
	UserID int64  `json:"user_id"`
	Role   string `json:"role"`
}

func (f *memberForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.UserID, rule.Required, model.Exists[models.User]()),
		rule.Field(&f.Role, rule.Required, rule.In(models.MemberRoleViewer, models.MemberRoleEditor)),
	)
}

type inviteForm struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

func (f *inviteForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255), model.Unique[models.User]()),
		rule.Field(&f.Role, rule.Required, rule.In(models.MemberRoleViewer, models.MemberRoleEditor)),
	)
}

func Store(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	input, err := r.Validate[createForm]()
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	origin := services.OriginFromRequest(r)
	if input.Kind == models.FolderKindPersonal {
		folder, err := accounts.CreatePersonalFolder(r, svc.Box, current.ID, input.Name)
		if err != nil {
			return web.Fail(err)
		}
		svc.PublishFolderCreated(r, folder, origin)

		return web.RedirectRoute("home")
	}

	folder, err := accounts.CreateSharedFolder(r, svc.Box, current.ID, input.Name)
	if err != nil {
		return web.Fail(err)
	}
	svc.PublishFolderCreated(r, folder, origin)

	return web.Redirect(fmt.Sprintf("/folders/%d", folder.ID))
}

// Destroy soft-deletes a top-level folder so it moves to Trash and disappears from active listings and sync.
func Destroy(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	folderID, err := r.PathInt("folder")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	folder, err := model.Query[models.Folder]().
		WhereEq("id", folderID).
		WhereNull("deleted_at").
		First(r)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}
	if allowed, err := accounts.CanManageFolder(r, current, folder); err != nil {
		return web.Fail(err)
	} else if !allowed {
		return web.Abort(http.StatusForbidden)
	}

	now := date.Now(r)
	if err := model.Update(r, &folder, db.Values{"deleted_at": now}); err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	if err := accounts.RemoveFolderFromEngine(r, svc.Engine, folder.ID); err != nil {
		svc.MarkSyncDirty()
		if !errors.Is(err, accounts.ErrEngineUnavailable) {
			slog.WarnContext(r, "syncthing could not remove a folder", "folder", accounts.FolderKey(folder.ID), "error", err)
		}
	}
	folder.DeletedAt = &now
	svc.PublishFolderDeleted(r, folder, services.OriginFromRequest(r))

	if folder.OwnerID != nil && *folder.OwnerID == current.ID {
		r.Session().Flash("notice", "Moved "+folder.Name+" to Trash.")
		r.Session().Flash("notice_in_trash", true)
	} else {
		r.Session().Flash("notice", "Moved "+folder.Name+" to Trash. The person who made it can restore it.")
	}

	return web.RedirectRoute("home")
}

func StoreMember(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	folderID, err := r.PathInt("folder")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	folder, err := model.Query[models.Folder]().
		WhereEq("id", folderID).
		WhereNull("deleted_at").
		First(r)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}
	if allowed, err := accounts.CanManageFolder(r, current, folder); err != nil {
		return web.Fail(err)
	} else if !allowed {
		return web.Abort(http.StatusForbidden)
	}
	if folder.Kind != models.FolderKindShared {
		return web.Abort(http.StatusNotFound)
	}

	input, err := r.Validate[memberForm]()
	if err != nil {
		return web.Fail(err)
	}

	if err := accounts.SetFolderMember(r, folder.ID, input.UserID, input.Role); err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	if err := accounts.SyncFolderState(r, svc.Box, svc.Engine, folder.ID); err != nil {
		svc.MarkSyncDirty()
		if !errors.Is(err, accounts.ErrEngineUnavailable) {
			slog.WarnContext(r, "syncthing could not update a folder", "folder", accounts.FolderKey(folder.ID), "error", err)
		}
	}
	svc.PublishFolderMemberChanged(r, folder, input.UserID, input.Role, services.OriginFromRequest(r))

	return web.Back()
}

func DestroyMember(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	folderID, err := r.PathInt("folder")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	folder, err := model.Query[models.Folder]().
		WhereEq("id", folderID).
		WhereNull("deleted_at").
		First(r)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}
	if allowed, err := accounts.CanManageFolder(r, current, folder); err != nil {
		return web.Fail(err)
	} else if !allowed {
		return web.Abort(http.StatusForbidden)
	}

	userID, err := r.PathInt("user")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	if _, err := db.Table("folder_members").
		WhereEq("folder_id", folderID).
		WhereEq("user_id", userID).
		Delete(r); err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	if err := accounts.SyncFolderState(r, svc.Box, svc.Engine, folder.ID); err != nil {
		svc.MarkSyncDirty()
		if !errors.Is(err, accounts.ErrEngineUnavailable) {
			slog.WarnContext(r, "syncthing could not update a folder", "folder", accounts.FolderKey(folder.ID), "error", err)
		}
	}
	svc.PublishFolderMemberRemoved(r, folder, userID)

	return web.Back()
}

func StoreInvite(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	folderID, err := r.PathInt("folder")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	folder, err := model.Query[models.Folder]().
		WhereEq("id", folderID).
		WhereNull("deleted_at").
		First(r)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}
	if allowed, err := accounts.CanManageFolder(r, current, folder); err != nil {
		return web.Fail(err)
	} else if !allowed {
		return web.Abort(http.StatusForbidden)
	}
	if folder.Kind != models.FolderKindShared {
		return web.Abort(http.StatusNotFound)
	}

	input, err := r.Validate[inviteForm]()
	if err != nil {
		return web.Fail(err)
	}

	_, token, err := accounts.CreateFolderInvite(r, current.ID, folder.ID, input.Role, input.Email)
	if err != nil {
		return web.Fail(err)
	}

	r.Session().Flash("invite_url", fmt.Sprintf("/invites/%s", token))

	return web.Redirect(fmt.Sprintf("/folders/%d", folder.ID))
}

func DestroyInvite(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	folderID, err := r.PathInt("folder")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	folder, err := model.Query[models.Folder]().
		WhereEq("id", folderID).
		WhereNull("deleted_at").
		First(r)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}
	if allowed, err := accounts.CanManageFolder(r, current, folder); err != nil {
		return web.Fail(err)
	} else if !allowed {
		return web.Abort(http.StatusForbidden)
	}

	inviteID, err := r.PathInt("invite")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	if _, err := db.Table("invites").
		WhereEq("id", inviteID).
		WhereEq("folder_id", folderID).
		Delete(r); err != nil {
		return web.Fail(err)
	}

	return web.Redirect(fmt.Sprintf("/folders/%d", folder.ID))
}
