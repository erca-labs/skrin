package accounts

import (
	"context"
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/internal/nameorder"
	"app/models"
)

// ErrForbidden is returned when a user lacks access or write permission for a folder.
var ErrForbidden = errors.New("forbidden")

// AccessibleFolder is a folder together with the user's effective role on it.
type AccessibleFolder struct {
	Folder models.Folder
	Role   string
}

func (a AccessibleFolder) CanEdit() bool {
	return a.Role == models.MemberRoleEditor
}

// FindAccessibleFolder loads a folder and resolves the user's effective role.
// Missing folders return *db.NotFoundError; unauthorized access returns ErrForbidden.
func FindAccessibleFolder(ctx context.Context, user *models.User, folderID int64) (AccessibleFolder, error) {
	folder, err := model.Query[models.Folder]().
		WhereEq("id", folderID).
		WhereNull("deleted_at").
		First(ctx)
	if err != nil {
		return AccessibleFolder{}, err
	}

	if folder.Kind == models.FolderKindPersonal {
		if folder.OwnerID == nil || *folder.OwnerID != user.ID {
			return AccessibleFolder{}, ErrForbidden
		}

		return AccessibleFolder{Folder: folder, Role: models.MemberRoleEditor}, nil
	}

	member, err := model.Query[models.FolderMember]().
		WhereEq("folder_id", folder.ID).
		WhereEq("user_id", user.ID).
		First(ctx)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return AccessibleFolder{}, ErrForbidden
		}

		return AccessibleFolder{}, err
	}

	return AccessibleFolder{Folder: folder, Role: member.Role}, nil
}

// CanManageFolder reports whether user may manage the people in folder and
// move it to Trash: its own owner, and the server's owner for shared folders
// they're in. Someone else's private folder, or a shared one the server's
// owner isn't in, is none of their business.
func CanManageFolder(ctx context.Context, user *models.User, folder models.Folder) (bool, error) {
	if folder.OwnerID != nil && *folder.OwnerID == user.ID {
		return true, nil
	}
	if !user.IsOwner() || folder.Kind != models.FolderKindShared {
		return false, nil
	}

	return model.Query[models.FolderMember]().
		WhereEq("folder_id", folder.ID).
		WhereEq("user_id", user.ID).
		Exists(ctx)
}

// ListAccessibleFolders returns the user's private folder followed by shared folders they belong to.
func ListAccessibleFolders(ctx context.Context, user *models.User) ([]AccessibleFolder, error) {
	personal, err := model.Query[models.Folder]().
		WhereEq("owner_id", user.ID).
		WhereEq("kind", models.FolderKindPersonal).
		WhereNull("deleted_at").
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	sortFolders(personal)

	memberships, err := model.Query[models.FolderMember]().
		WhereEq("user_id", user.ID).
		Get(ctx)
	if err != nil {
		return nil, err
	}

	roleByFolder := make(map[int64]string, len(memberships))
	folderIDs := make([]int64, 0, len(memberships))
	for _, m := range memberships {
		roleByFolder[m.FolderID] = m.Role
		folderIDs = append(folderIDs, m.FolderID)
	}

	result := make([]AccessibleFolder, 0, len(personal)+len(folderIDs))
	for _, f := range personal {
		result = append(result, AccessibleFolder{Folder: f, Role: models.MemberRoleEditor})
	}

	if len(folderIDs) > 0 {
		shared, err := model.Query[models.Folder]().
			WhereIn("id", folderIDs).
			WhereNull("deleted_at").
			OrderBy("id").
			Get(ctx)
		if err != nil {
			return nil, err
		}
		sortFolders(shared)
		for _, f := range shared {
			result = append(result, AccessibleFolder{Folder: f, Role: roleByFolder[f.ID]})
		}
	}

	return result, nil
}

func sortFolders(folders []models.Folder) {
	nameorder.Sort(folders, func(folder models.Folder) string { return folder.Name })
}

// SharedFoldersWithEditors returns the subset of shared folderIDs that have at least one Editor member.
func SharedFoldersWithEditors(ctx context.Context, folderIDs []int64) (map[int64]bool, error) {
	hasEditor := make(map[int64]bool)
	if len(folderIDs) == 0 {
		return hasEditor, nil
	}

	editors, err := model.Query[models.FolderMember]().
		WhereIn("folder_id", folderIDs).
		WhereEq("role", models.MemberRoleEditor).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, m := range editors {
		hasEditor[m.FolderID] = true
	}

	return hasEditor, nil
}
