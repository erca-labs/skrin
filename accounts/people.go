package accounts

import (
	"context"
	"errors"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/internal/engine"
	"app/internal/storage"
	"app/models"
)

// BlockedMessage is what a blocked person reads once they have proved who
// they are, and never before, so it doesn't tell strangers which emails have
// accounts.
const BlockedMessage = "Your account is blocked. Ask the owner of this server to unblock it."

// RemovalGrace is how long the owner can undo removing someone. After that
// their account and private files are deleted for good.
const RemovalGrace = 30 * 24 * time.Hour

var (
	// ErrAccountBlocked is returned when a blocked account tries to sign in.
	ErrAccountBlocked = errors.New("this account is blocked")
	// ErrLastOwner is returned for blocking or removing the server's last owner.
	ErrLastOwner = errors.New("the last owner can't be blocked or removed")
	// ErrSelf is returned for an owner blocking or removing themselves.
	ErrSelf = errors.New("you can't block or remove yourself")
)

// Person is one account as the owner sees it on the People page.
type Person struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Email     string     `json:"email"`
	Role      string     `json:"role"`
	BlockedAt *time.Time `json:"blocked_at"`
	// PrivateFolders and SharedFolders count the folders they own that
	// aren't in Trash. A shared folder nobody else is in counts as private.
	PrivateFolders int `json:"private_folders"`
	SharedFolders  int `json:"shared_folders"`
	Devices        int `json:"devices"`
}

// RemovedPerson is someone the owner removed and can still bring back. It says
// how many private folders wait to be deleted, never what they're called.
type RemovedPerson struct {
	ID             int64     `json:"id"`
	Name           string    `json:"name"`
	Email          string    `json:"email"`
	DeletedForGood time.Time `json:"deleted_for_good_at"`
	PrivateFolders int       `json:"private_folders"`
}

// PeopleList is what the People page shows.
type PeopleList struct {
	// People are the accounts in use, owners first and then by name.
	People []Person
	// Removed are the accounts that can still be brought back, by name.
	Removed []RemovedPerson
	// Roots are the disk roots of the folders each person owns, by their ID,
	// for counting what they store. For someone removed, only the private ones.
	Roots map[int64][]string
}

// PendingInvite is an invite that nobody has answered yet.
type PendingInvite struct {
	ID         int64     `json:"id"`
	Email      string    `json:"email"`
	FolderName *string   `json:"folder_name"`
	InvitedBy  string    `json:"invited_by"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// ListPeople returns every account, with those the owner removed apart.
func ListPeople(ctx context.Context, box *storage.Box) (PeopleList, error) {
	users, err := model.Query[models.User]().OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return PeopleList{}, err
	}
	folders, err := model.Query[models.Folder]().WhereNull("deleted_at").WhereNotNull("owner_id").Get(ctx)
	if err != nil {
		return PeopleList{}, err
	}
	members, err := model.Query[models.FolderMember]().Get(ctx)
	if err != nil {
		return PeopleList{}, err
	}
	devices, err := model.Query[models.Device]().Get(ctx)
	if err != nil {
		return PeopleList{}, err
	}

	removed := make(map[int64]bool)
	for _, user := range users {
		removed[user.ID] = user.IsRemoved()
	}
	membersOf := make(map[int64][]int64)
	for _, member := range members {
		membersOf[member.FolderID] = append(membersOf[member.FolderID], member.UserID)
	}

	list := PeopleList{People: []Person{}, Removed: []RemovedPerson{}, Roots: make(map[int64][]string, len(users))}
	private := make(map[int64]int, len(users))
	shared := make(map[int64]int, len(users))
	for _, folder := range folders {
		owner := *folder.OwnerID
		isShared := folder.Kind == models.FolderKindShared &&
			slices.ContainsFunc(membersOf[folder.ID], func(id int64) bool { return id != owner })
		if isShared {
			shared[owner]++
		} else {
			private[owner]++
		}
		if isShared && removed[owner] {
			continue
		}
		if root, err := box.FolderRoot(folder.DiskPath); err == nil {
			list.Roots[owner] = append(list.Roots[owner], root)
		}
	}
	deviceCount := make(map[int64]int, len(users))
	for _, device := range devices {
		deviceCount[device.UserID]++
	}

	for _, owners := range []bool{true, false} {
		for _, user := range users {
			if user.IsOwner() != owners || user.IsRemoved() {
				continue
			}
			list.People = append(list.People, Person{
				ID:             user.ID,
				Name:           user.Name,
				Email:          user.Email,
				Role:           user.Role,
				BlockedAt:      user.BlockedAt,
				PrivateFolders: private[user.ID],
				SharedFolders:  shared[user.ID],
				Devices:        deviceCount[user.ID],
			})
		}
	}
	for _, user := range users {
		if user.IsRemoved() {
			list.Removed = append(list.Removed, RemovedPerson{
				ID:             user.ID,
				Name:           user.Name,
				Email:          user.Email,
				DeletedForGood: user.RemovedAt.Add(RemovalGrace),
				PrivateFolders: private[user.ID],
			})
		}
	}

	return list, nil
}

// ListPendingInvites returns the invites nobody has accepted yet that still
// work, soonest to expire first.
func ListPendingInvites(ctx context.Context) ([]PendingInvite, error) {
	invites, err := model.Query[models.Invite]().
		WhereNull("accepted_at").
		Where("expires_at", ">", date.Now(ctx)).
		OrderBy("expires_at").
		Get(ctx)
	if err != nil {
		return nil, err
	}

	result := make([]PendingInvite, 0, len(invites))
	for _, invite := range invites {
		pending := PendingInvite{ID: invite.ID, Email: invite.Email, ExpiresAt: invite.ExpiresAt}
		if inviter, err := model.Query[models.User]().Find(ctx, invite.InvitedBy); err == nil {
			pending.InvitedBy = inviter.Name
		}
		if invite.FolderID != nil {
			if folder, err := model.Query[models.Folder]().Find(ctx, *invite.FolderID); err == nil {
				pending.FolderName = &folder.Name
			}
		}
		result = append(result, pending)
	}

	return result, nil
}

// CancelInvite deletes an invite nobody has accepted. It reports whether
// there was one.
func CancelInvite(ctx context.Context, id int64) (bool, error) {
	deleted, err := db.Table("invites").WhereEq("id", id).WhereNull("accepted_at").Delete(ctx)

	return deleted > 0, err
}

// findManaged loads the account that actor wants to block or remove, and
// refuses when that would leave the server without an owner who can sign in,
// or when it's actor's own.
func findManaged(ctx context.Context, actor *models.User, targetID int64) (models.User, error) {
	target, err := model.Query[models.User]().WhereNull("removed_at").Find(ctx, targetID)
	if err != nil {
		return models.User{}, err
	}
	if target.IsOwner() {
		others, err := model.Query[models.User]().
			WhereEq("role", models.UserRoleOwner).
			WhereNull("blocked_at").
			Where("id", "<>", target.ID).
			Exists(ctx)
		if err != nil {
			return models.User{}, err
		}
		if !others {
			return models.User{}, ErrLastOwner
		}
	}
	if target.ID == actor.ID {
		return models.User{}, ErrSelf
	}

	return target, nil
}

// Block stops every way into the account: it ends the person's sessions and
// remember cookies, revokes their reset links and pairing codes, and marks
// them blocked, which the sign-in paths, the device API, and their share
// links and invites check. Their devices leave Syncthing once the caller
// reconciles it. Blocking someone who is blocked already changes nothing.
func Block(ctx context.Context, actor *models.User, targetID int64) (models.User, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) (models.User, error) {
		target, err := findManaged(ctx, actor, targetID)
		if err != nil {
			return models.User{}, err
		}
		if target.IsBlocked() {
			return target, nil
		}

		if err := lockOut(ctx, &target, date.Now(ctx)); err != nil {
			return models.User{}, err
		}

		return target, nil
	})
}

// lockOut marks target blocked and ends everything that would let them in.
func lockOut(ctx context.Context, target *models.User, now time.Time) error {
	if err := model.Update(ctx, target, db.Values{"blocked_at": now, "remember_token": newRememberToken()}); err != nil {
		return err
	}
	target.BlockedAt = &now
	if err := DestroySessionsOf(ctx, target.ID); err != nil {
		return err
	}
	if err := RevokeResetLinksOf(ctx, target.ID); err != nil {
		return err
	}
	_, err := db.Table("pairing_tokens").WhereEq("user_id", target.ID).WhereNull("used_at").Delete(ctx)

	return err
}

// Unblock lets a blocked person in again. Their devices come back once the
// caller reconciles Syncthing, without pairing again.
func Unblock(ctx context.Context, targetID int64) (models.User, error) {
	target, err := model.Query[models.User]().WhereNull("removed_at").Find(ctx, targetID)
	if err != nil {
		return models.User{}, err
	}
	if !target.IsBlocked() {
		return target, nil
	}
	if err := model.Update(ctx, &target, db.Values{"blocked_at": nil}); err != nil {
		return models.User{}, err
	}
	target.BlockedAt = nil

	return target, nil
}

// Remove locks someone out like Block does and cancels the invites they sent.
// Everything else stays as it was for RemovalGrace, so UndoRemove can bring
// all of it back: nobody, the owner included, gets into their private folders,
// and the others in their shared folders keep them. PurgeRemovedPeople then
// deletes the account.
func Remove(ctx context.Context, actor *models.User, targetID int64) (models.User, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) (models.User, error) {
		target, err := findManaged(ctx, actor, targetID)
		if err != nil {
			return models.User{}, err
		}

		now := date.Now(ctx)
		if !target.IsBlocked() {
			if err := lockOut(ctx, &target, now); err != nil {
				return models.User{}, err
			}
		}
		if _, err := db.Table("invites").WhereEq("invited_by", target.ID).WhereNull("accepted_at").Delete(ctx); err != nil {
			return models.User{}, err
		}
		if err := model.Update(ctx, &target, db.Values{"removed_at": now}); err != nil {
			return models.User{}, err
		}
		target.RemovedAt = &now

		return target, nil
	})
}

// UndoRemove brings back someone removed less than RemovalGrace ago, with
// their files, devices, and links. If they were blocked before they were
// removed, they still are.
func UndoRemove(ctx context.Context, targetID int64) (models.User, error) {
	target, err := model.Query[models.User]().
		WhereNotNull("removed_at").
		Where("removed_at", ">", date.Now(ctx).Add(-RemovalGrace)).
		Find(ctx, targetID)
	if err != nil {
		return models.User{}, err
	}

	values := db.Values{"removed_at": nil}
	if target.BlockedAt != nil && target.BlockedAt.Equal(*target.RemovedAt) {
		values["blocked_at"] = nil
	}
	if err := model.Update(ctx, &target, values); err != nil {
		return models.User{}, err
	}

	return model.Query[models.User]().Find(ctx, target.ID)
}

// PurgeRemovedPeople deletes the accounts removed more than RemovalGrace ago,
// and returns how many. Each one's private folders are deleted from disk, and
// so are shared ones that nobody else is in. Their other shared folders pass
// to someone who is in them already.
func PurgeRemovedPeople(ctx context.Context, box *storage.Box, eng engine.SyncEngine) (int, error) {
	expired, err := model.Query[models.User]().
		WhereNotNull("removed_at").
		Where("removed_at", "<=", date.Now(ctx).Add(-RemovalGrace)).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return 0, err
	}
	for i := range expired {
		if err := purgePerson(ctx, box, eng, &expired[i]); err != nil {
			return i, err
		}
	}

	return len(expired), nil
}

func purgePerson(ctx context.Context, box *storage.Box, eng engine.SyncEngine, target *models.User) error {
	owned, err := model.Query[models.Folder]().WhereEq("owner_id", target.ID).Get(ctx)
	if err != nil {
		return err
	}
	heirs := make(map[int64]int64)
	for i := range owned {
		heir, found, err := heirOf(ctx, owned[i])
		if err != nil {
			return err
		}
		if found {
			heirs[owned[i].ID] = heir
			continue
		}
		if err := deleteFolderForGood(ctx, box, eng, &owned[i]); err != nil {
			return err
		}
	}

	// The database's cascades would delete rows that should stay, so whatever
	// belongs to a folder that lives on passes to its new owner first.
	return db.Transaction(ctx, func(ctx context.Context) error {
		for folderID, heir := range heirs {
			if _, err := db.Table("folders").WhereEq("id", folderID).Update(ctx, db.Values{"owner_id": heir}); err != nil {
				return err
			}
			if err := SetFolderMember(ctx, folderID, heir, models.MemberRoleEditor); err != nil {
				return err
			}
		}
		items, err := model.Query[models.TrashItem]().WhereEq("deleted_by", target.ID).Get(ctx)
		if err != nil {
			return err
		}
		for i := range items {
			folder, err := model.Query[models.Folder]().Find(ctx, items[i].FolderID)
			if err != nil {
				return err
			}
			if err := model.Update(ctx, &items[i], db.Values{"deleted_by": folder.OwnerID}); err != nil {
				return err
			}
		}
		for table, column := range map[string]string{
			"shares":         "created_by",
			"invites":        "invited_by",
			"folder_members": "user_id",
			"devices":        "user_id",
			"pairing_tokens": "user_id",
			"reset_links":    "user_id",
			"passkeys":       "user_id",
			"sessions":       "user_id",
		} {
			if _, err := db.Table(table).WhereEq(column, target.ID).Delete(ctx); err != nil {
				return err
			}
		}

		return model.Delete(ctx, target)
	})
}

// heirOf picks who takes over a shared folder from its owner, among the others
// in it: someone who can sign in before someone blocked or removed, then an
// editor before a viewer, then whoever has been in it longest. A private
// folder never has one.
func heirOf(ctx context.Context, folder models.Folder) (int64, bool, error) {
	if folder.Kind != models.FolderKindShared {
		return 0, false, nil
	}
	members, err := model.Query[models.FolderMember]().
		WhereEq("folder_id", folder.ID).
		Where("user_id", "<>", *folder.OwnerID).
		OrderBy("id").
		Get(ctx)
	if err != nil || len(members) == 0 {
		return 0, false, err
	}

	rank := make(map[int64]int, len(members))
	for _, member := range members {
		user, err := model.Query[models.User]().Find(ctx, member.UserID)
		if err != nil {
			return 0, false, err
		}
		switch {
		case user.IsRemoved():
			rank[member.UserID] = 4
		case user.IsBlocked():
			rank[member.UserID] = 2
		}
		if member.Role != models.MemberRoleEditor {
			rank[member.UserID]++
		}
	}
	heir := slices.MinFunc(members, func(a, b models.FolderMember) int {
		return rank[a.UserID] - rank[b.UserID]
	})

	return heir.UserID, true, nil
}

// SyncPeopleChange brings Syncthing in line after someone is blocked,
// unblocked, removed, or brought back. When that fails, the caller marks sync dirty and the
// regular reconcile finishes the job.
func SyncPeopleChange(ctx context.Context, box *storage.Box, eng engine.SyncEngine) error {
	return ReconcileEngine(ctx, box, eng)
}

// blockedUserIDs returns the IDs of the accounts that are blocked.
func blockedUserIDs(ctx context.Context) (map[int64]bool, error) {
	blocked, err := model.Query[models.User]().WhereNotNull("blocked_at").Get(ctx)
	if err != nil {
		return nil, err
	}
	ids := make(map[int64]bool, len(blocked))
	for _, user := range blocked {
		ids[user.ID] = true
	}

	return ids, nil
}

// syncedDevices returns the devices that may sync: those of accounts that
// aren't blocked. With userIDs, only theirs.
func syncedDevices(ctx context.Context, userIDs []int64) ([]models.Device, error) {
	query := model.Query[models.Device]()
	if userIDs != nil {
		query = query.WhereIn("user_id", userIDs)
	}
	devices, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}
	blocked, err := blockedUserIDs(ctx)
	if err != nil {
		return nil, err
	}
	kept := devices[:0]
	for _, device := range devices {
		if !blocked[device.UserID] {
			kept = append(kept, device)
		}
	}

	return kept, nil
}

// CheckNotBlocked returns ErrAccountBlocked for a blocked account.
func CheckNotBlocked(user *models.User) error {
	if user != nil && user.IsBlocked() {
		return ErrAccountBlocked
	}

	return nil
}
