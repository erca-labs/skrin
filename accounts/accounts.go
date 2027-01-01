// Package accounts manages household setup, sign-in, invites, and folder access.
package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/internal/storage"
	"app/models"
)

const (
	// MinPassword is the minimum password length for household accounts.
	MinPassword = 10
	// InviteTTL is how long an invite link stays valid.
	InviteTTL = 7 * 24 * time.Hour
)

var (
	// ErrOwnerExists is returned when /setup races against another setup request.
	ErrOwnerExists = errors.New("this box already has an owner")
	// ErrInvalidInvite is returned when an invite token is missing, expired, or already used.
	ErrInvalidInvite = errors.New("this invite link is invalid or expired")
	// ErrEmailTaken is returned when accepting an invite for an existing email.
	ErrEmailTaken = errors.New("an account with this email already exists")
)

// HasOwner reports whether initial setup has been completed.
func HasOwner(ctx context.Context) (bool, error) {
	return model.Query[models.User]().WhereEq("role", models.UserRoleOwner).Exists(ctx)
}

// CreateOwner creates the first household account and its private "My files" folder.
func CreateOwner(ctx context.Context, box *storage.Box, name, email, password string) (*models.User, error) {
	email = normalizeEmail(email)
	hashed, err := hash.Make(ctx, password)
	if err != nil {
		return nil, err
	}

	return db.TransactionValue(ctx, func(ctx context.Context) (*models.User, error) {
		exists, err := HasOwner(ctx)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, ErrOwnerExists
		}

		user := models.User{
			Name:     strings.TrimSpace(name),
			Email:    email,
			Password: &hashed,
			Role:     models.UserRoleOwner,
		}
		if err := createUser(ctx, box, &user); err != nil {
			return nil, err
		}

		if err := createPersonalFolder(ctx, box, user.ID); err != nil {
			return nil, err
		}

		return &user, nil
	})
}

// Authenticate checks an email/password pair with rate limiting per network and email.
func Authenticate(r *web.Request, email, password string) (*models.User, error) {
	email = normalizeEmail(email)
	attempts := "login|" + r.IPNetwork() + "|" + email
	if _, err := rate.Attempt(r, attempts, rate.PerMinute(5)); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return nil, tooMany.On("email", "Too many sign-in attempts. Try again in :seconds seconds.")
		}

		return nil, err
	}

	user, err := model.Query[models.User]().WhereEq("email", email).First(r)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return nil, wrongCredentials()
		}

		return nil, err
	}
	if !user.HasPassword() || !hash.Check(password, *user.Password) {
		return nil, wrongCredentials()
	}
	// Only someone who knows the password learns that the account is blocked.
	if user.IsBlocked() {
		return nil, &web.InputError{
			Fields: validation.Errors{{Field: "email", Messages: []string{BlockedMessage}}},
		}
	}

	return &user, rate.Clear(r, attempts)
}

func wrongCredentials() error {
	return &web.InputError{
		Fields: validation.Errors{{Field: "email", Messages: []string{"Wrong email or password."}}},
	}
}

// CreateInvite creates a single-use invite token for a new user.
// The plaintext token is returned once and only its SHA-256 hash is stored.
func CreateInvite(ctx context.Context, invitedBy int64, email string) (models.Invite, string, error) {
	return createInvite(ctx, invitedBy, email, nil, nil)
}

// CreateFolderInvite creates a single-use invite that automatically grants access to folderID.
func CreateFolderInvite(ctx context.Context, invitedBy, folderID int64, role, email string) (models.Invite, string, error) {
	if role != models.MemberRoleEditor {
		role = models.MemberRoleViewer
	}

	return createInvite(ctx, invitedBy, email, &folderID, &role)
}

func createInvite(ctx context.Context, invitedBy int64, email string, folderID *int64, folderRole *string) (models.Invite, string, error) {
	email = normalizeEmail(email)
	token, err := generateToken()
	if err != nil {
		return models.Invite{}, "", err
	}

	invite := models.Invite{
		Email:      email,
		TokenHash:  HashToken(token),
		InvitedBy:  invitedBy,
		FolderID:   folderID,
		FolderRole: folderRole,
		ExpiresAt:  date.Now(ctx).Add(InviteTTL),
	}
	if err := model.Create(ctx, &invite); err != nil {
		return models.Invite{}, "", err
	}

	return invite, token, nil
}

// FindActiveInvite looks up an unaccepted, unexpired invite by its plaintext token.
func FindActiveInvite(ctx context.Context, token string) (models.Invite, error) {
	if strings.TrimSpace(token) == "" {
		return models.Invite{}, ErrInvalidInvite
	}

	invite, err := model.Query[models.Invite]().WhereEq("token_hash", HashToken(token)).First(ctx)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return models.Invite{}, ErrInvalidInvite
		}

		return models.Invite{}, err
	}
	if invite.IsAccepted() || invite.IsExpired(date.Now(ctx)) {
		return models.Invite{}, ErrInvalidInvite
	}
	// Invites from someone who is blocked wait until they're unblocked.
	blocked, err := model.Query[models.User]().WhereEq("id", invite.InvitedBy).WhereNotNull("blocked_at").Exists(ctx)
	if err != nil {
		return models.Invite{}, err
	}
	if blocked {
		return models.Invite{}, ErrInvalidInvite
	}

	return invite, nil
}

// AcceptInvite atomically consumes the invite, creates the member, and initializes their "My files" directory.
func AcceptInvite(ctx context.Context, box *storage.Box, token, name, password string) (*models.User, error) {
	hashed, err := hash.Make(ctx, password)
	if err != nil {
		return nil, err
	}

	return db.TransactionValue(ctx, func(ctx context.Context) (*models.User, error) {
		invite, err := FindActiveInvite(ctx, token)
		if err != nil {
			return nil, err
		}

		exists, err := model.Query[models.User]().WhereEq("email", invite.Email).Exists(ctx)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, ErrEmailTaken
		}

		user := models.User{
			Name:     strings.TrimSpace(name),
			Email:    invite.Email,
			Password: &hashed,
			Role:     models.UserRoleMember,
		}
		if err := createUser(ctx, box, &user); err != nil {
			return nil, err
		}

		now := date.Now(ctx)
		if err := model.Update(ctx, &invite, db.Values{"accepted_at": now}); err != nil {
			return nil, err
		}

		if err := createPersonalFolder(ctx, box, user.ID); err != nil {
			return nil, err
		}

		if invite.FolderID != nil {
			role := models.MemberRoleViewer
			if invite.FolderRole != nil && *invite.FolderRole == models.MemberRoleEditor {
				role = models.MemberRoleEditor
			}
			if err := SetFolderMember(ctx, *invite.FolderID, user.ID, role); err != nil {
				return nil, err
			}
		}

		return &user, nil
	})
}

// CreatePersonalFolder creates an additional private folder owned by userID.
func CreatePersonalFolder(ctx context.Context, box *storage.Box, userID int64, name string) (models.Folder, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) (models.Folder, error) {
		placeholder := fmt.Sprintf("pending/%d-%d", userID, date.Now(ctx).UnixNano())
		folder := models.Folder{
			OwnerID:  &userID,
			Kind:     models.FolderKindPersonal,
			Name:     strings.TrimSpace(name),
			DiskPath: placeholder,
		}
		if err := createFolder(ctx, box, &folder); err != nil {
			return models.Folder{}, err
		}

		rel, err := box.CreatePersonalFolderDir(userID, folder.ID)
		if err != nil {
			return models.Folder{}, err
		}
		if err := model.Update(ctx, &folder, db.Values{"disk_path": rel}); err != nil {
			return models.Folder{}, err
		}
		folder.DiskPath = rel

		return folder, nil
	})
}

// CreateSharedFolder creates a named shared folder and its plain directory on disk.
func CreateSharedFolder(ctx context.Context, box *storage.Box, ownerID int64, name string) (models.Folder, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) (models.Folder, error) {
		placeholder := fmt.Sprintf("pending/%d-%d", ownerID, date.Now(ctx).UnixNano())
		folder := models.Folder{
			OwnerID:  &ownerID,
			Kind:     models.FolderKindShared,
			Name:     strings.TrimSpace(name),
			DiskPath: placeholder,
		}
		if err := createFolder(ctx, box, &folder); err != nil {
			return models.Folder{}, err
		}

		rel, err := box.CreateSharedDir(folder.ID)
		if err != nil {
			return models.Folder{}, err
		}
		if err := model.Update(ctx, &folder, db.Values{"disk_path": rel}); err != nil {
			return models.Folder{}, err
		}
		folder.DiskPath = rel

		member := models.FolderMember{
			FolderID: folder.ID,
			UserID:   ownerID,
			Role:     models.MemberRoleEditor,
		}
		if err := model.Create(ctx, &member); err != nil {
			return models.Folder{}, err
		}

		return folder, nil
	})
}

// SetFolderMember grants or updates a household member's role (viewer or editor) on a shared folder.
func SetFolderMember(ctx context.Context, folderID, userID int64, role string) error {
	existing, err := model.Query[models.FolderMember]().
		WhereEq("folder_id", folderID).
		WhereEq("user_id", userID).
		First(ctx)
	if err == nil {
		return model.Update(ctx, &existing, db.Values{"role": role})
	}
	if _, ok := errors.AsType[*db.NotFoundError](err); !ok {
		return err
	}

	member := models.FolderMember{
		FolderID: folderID,
		UserID:   userID,
		Role:     role,
	}

	return model.Create(ctx, &member)
}

// HashToken returns the SHA-256 hex digest stored in the database for a plaintext token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}

// createUser saves a new account under an ID that no directory on disk carries.
func createUser(ctx context.Context, box *storage.Box, user *models.User) error {
	used, err := box.UsedIDs()
	if err != nil {
		return err
	}

	return createUnused(ctx, user, func(u *models.User) bool { return used.Users[u.ID] })
}

// createFolder saves a new folder under an ID that no directory on disk
// carries. Macs know folders by ID too, so a reused one could sync old files.
func createFolder(ctx context.Context, box *storage.Box, folder *models.Folder) error {
	used, err := box.UsedIDs()
	if err != nil {
		return err
	}

	return createUnused(ctx, folder, func(f *models.Folder) bool { return used.Folders[f.ID] })
}

// createUnused saves m, and again with the next ID for as long as the one it
// got is used. SQLite never gives a deleted row's ID to a new one.
func createUnused[T any](ctx context.Context, m *T, used func(*T) bool) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		for {
			row := *m
			if err := model.Create(ctx, &row); err != nil {
				return err
			}
			if !used(&row) {
				*m = row

				return nil
			}
			if err := model.Delete(ctx, &row); err != nil {
				return err
			}
		}
	})
}

func createPersonalFolder(ctx context.Context, box *storage.Box, userID int64) error {
	rel, err := box.CreatePersonalDir(userID)
	if err != nil {
		return err
	}

	folder := models.Folder{
		OwnerID:  &userID,
		Kind:     models.FolderKindPersonal,
		Name:     "My files",
		DiskPath: rel,
	}

	return createFolder(ctx, box, &folder)
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func generateToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(buf), nil
}
