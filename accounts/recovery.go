package accounts

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/models"
)

const (
	// ResetLinkTTL is how long a reset link the owner makes stays valid.
	ResetLinkTTL = 24 * time.Hour
	// ConsoleResetLinkTTL is how long the owner:reset command's link stays valid.
	ConsoleResetLinkTTL = time.Hour
	// ConfirmWindow is how recently someone without a password must have
	// confirmed who they are, with a passkey or single sign-on, before they
	// change their email or set a password.
	ConfirmWindow = 15 * time.Minute
)

var (
	// ErrInvalidResetLink is returned for a reset link that is unknown,
	// expired, revoked, or already used.
	ErrInvalidResetLink = errors.New("this reset link is invalid or expired")
	// ErrNoOwner is returned by the owner:reset command before setup.
	ErrNoOwner = errors.New("this server has no owner yet: open it in a browser to set it up")
)

// ActiveResetLink is an unused, unexpired reset link with whose it is.
type ActiveResetLink struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	ExpiresAt time.Time `json:"expires_at"`
}

// CreateResetLink makes a single-use link for userID that lasts ttl, and
// revokes any earlier unused link of theirs. The plaintext token is returned
// once and only its SHA-256 hash is stored.
func CreateResetLink(ctx context.Context, userID int64, createdBy *int64, ttl time.Duration) (models.ResetLink, string, error) {
	token, err := generateToken()
	if err != nil {
		return models.ResetLink{}, "", err
	}

	link, err := db.TransactionValue(ctx, func(ctx context.Context) (models.ResetLink, error) {
		if err := RevokeResetLinksOf(ctx, userID); err != nil {
			return models.ResetLink{}, err
		}

		link := models.ResetLink{
			UserID:    userID,
			CreatedBy: createdBy,
			TokenHash: HashToken(token),
			ExpiresAt: date.Now(ctx).Add(ttl),
		}
		if err := model.Create(ctx, &link); err != nil {
			return models.ResetLink{}, err
		}

		return link, nil
	})
	if err != nil {
		return models.ResetLink{}, "", err
	}

	return link, token, nil
}

// CreateOwnerResetLink makes a reset link for the server's owner, for the
// owner:reset console command.
func CreateOwnerResetLink(ctx context.Context) (models.User, string, error) {
	owner, err := model.Query[models.User]().WhereEq("role", models.UserRoleOwner).WhereNull("removed_at").OrderBy("id").First(ctx)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return models.User{}, "", ErrNoOwner
		}

		return models.User{}, "", err
	}

	_, token, err := CreateResetLink(ctx, owner.ID, nil, ConsoleResetLinkTTL)

	return owner, token, err
}

// FindActiveResetLink looks up an unused, unexpired reset link by its
// plaintext token, with the user it belongs to.
func FindActiveResetLink(ctx context.Context, token string) (models.ResetLink, models.User, error) {
	if strings.TrimSpace(token) == "" {
		return models.ResetLink{}, models.User{}, ErrInvalidResetLink
	}

	link, err := model.Query[models.ResetLink]().WhereEq("token_hash", HashToken(token)).First(ctx)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return models.ResetLink{}, models.User{}, ErrInvalidResetLink
		}

		return models.ResetLink{}, models.User{}, err
	}
	if link.UsedAt != nil || !link.ExpiresAt.After(date.Now(ctx)) {
		return models.ResetLink{}, models.User{}, ErrInvalidResetLink
	}

	user, err := model.Query[models.User]().Find(ctx, link.UserID)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return models.ResetLink{}, models.User{}, ErrInvalidResetLink
		}

		return models.ResetLink{}, models.User{}, err
	}
	if user.IsBlocked() {
		return models.ResetLink{}, models.User{}, ErrInvalidResetLink
	}

	return link, user, nil
}

// ResetPassword uses up the reset link for token and sets its user's new
// password. Marking the link used is one conditional update, so of two
// requests at once only one gets through. It also revokes the user's other
// reset links, rotates their remember token, and deletes all their sessions,
// so every device they were signed in on has to sign in again.
func ResetPassword(ctx context.Context, token, password string) (*models.User, error) {
	hashed, err := hash.Make(ctx, password)
	if err != nil {
		return nil, err
	}

	return db.TransactionValue(ctx, func(ctx context.Context) (*models.User, error) {
		link, user, err := FindActiveResetLink(ctx, token)
		if err != nil {
			return nil, err
		}

		now := date.Now(ctx)
		used, err := db.Table("reset_links").
			WhereEq("id", link.ID).
			WhereNull("used_at").
			Update(ctx, db.Values{"used_at": now, "updated_at": now})
		if err != nil {
			return nil, err
		}
		if used != 1 {
			return nil, ErrInvalidResetLink
		}

		remember := newRememberToken()
		if err := model.Update(ctx, &user, db.Values{"password": hashed, "remember_token": remember}); err != nil {
			return nil, err
		}
		user.Password = &hashed
		user.RememberToken = &remember

		if err := RevokeResetLinksOf(ctx, user.ID); err != nil {
			return nil, err
		}
		if err := DestroySessionsOf(ctx, user.ID); err != nil {
			return nil, err
		}

		return &user, nil
	})
}

// RevokeResetLinksOf deletes every unused reset link of userID, such as after
// they change their password.
func RevokeResetLinksOf(ctx context.Context, userID int64) error {
	_, err := db.Table("reset_links").WhereEq("user_id", userID).WhereNull("used_at").Delete(ctx)

	return err
}

// RevokeResetLink deletes one unused reset link. It reports whether there was
// one to delete.
func RevokeResetLink(ctx context.Context, id int64) (bool, error) {
	deleted, err := db.Table("reset_links").WhereEq("id", id).WhereNull("used_at").Delete(ctx)

	return deleted > 0, err
}

// ListActiveResetLinks returns every unused, unexpired reset link, soonest
// to expire first.
func ListActiveResetLinks(ctx context.Context) ([]ActiveResetLink, error) {
	links, err := model.Query[models.ResetLink]().WhereNull("used_at").OrderBy("expires_at").Get(ctx)
	if err != nil {
		return nil, err
	}

	now := date.Now(ctx)
	result := make([]ActiveResetLink, 0, len(links))
	for _, link := range links {
		if !link.ExpiresAt.After(now) {
			continue
		}
		user, err := model.Query[models.User]().Find(ctx, link.UserID)
		if err != nil {
			if _, ok := errors.AsType[*db.NotFoundError](err); ok {
				continue
			}

			return nil, err
		}
		result = append(result, ActiveResetLink{
			ID:        link.ID,
			UserID:    user.ID,
			Name:      user.Name,
			Email:     user.Email,
			ExpiresAt: link.ExpiresAt,
		})
	}

	return result, nil
}

// RotateRememberToken gives the user a new remember token, so every remember
// cookie they hold stops signing them in.
func RotateRememberToken(ctx context.Context, user *models.User) error {
	token := newRememberToken()
	if err := model.Update(ctx, user, db.Values{"remember_token": token}); err != nil {
		return err
	}
	user.RememberToken = &token

	return nil
}

// ChangeEmail sets the user's email, normalised, unless another account has it.
func ChangeEmail(ctx context.Context, user *models.User, email string) error {
	email = normalizeEmail(email)
	if email == user.Email {
		return nil
	}

	taken, err := model.Query[models.User]().WhereEq("email", email).Where("id", "<>", user.ID).Exists(ctx)
	if err != nil {
		return err
	}
	if taken {
		return ErrEmailTaken
	}
	if err := model.Update(ctx, user, db.Values{"email": email}); err != nil {
		return err
	}
	user.Email = email

	return nil
}

func newRememberToken() string {
	return rand.Text() + rand.Text()
}
