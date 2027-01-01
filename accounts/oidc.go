package accounts

import (
	"context"
	"errors"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/internal/oidc"
	"app/internal/storage"
	"app/models"
)

var (
	// ErrOIDCEmailMissing is returned when an OIDC provider sends no email address.
	ErrOIDCEmailMissing = errors.New("the provider did not return an email address")
	// ErrOIDCEmailNotVerified is returned when trying to link an existing account with an unverified email.
	ErrOIDCEmailNotVerified = errors.New("your email address is not verified by the provider")
	// ErrOIDCSignupDisabled is returned when a new user tries to sign in via OIDC while signup is turned off.
	ErrOIDCSignupDisabled = errors.New("new account sign-up is disabled; ask the server owner for an invite")
	// ErrOIDCInviteMismatch is returned when an OIDC login's email does not match the invite's email.
	ErrOIDCInviteMismatch = errors.New("this invite link is for a different email address")
	// ErrOIDCAccountConflict is returned when an email is already linked to a different OIDC subject.
	ErrOIDCAccountConflict = errors.New("an account with this email is already linked to another sign-in")
)

// OIDCResult holds the signed-in user and an optional folder ID to open after accepting an invite.
type OIDCResult struct {
	User           *models.User
	InviteFolderID *int64
}

// AuthenticateOIDC signs in a returning OIDC user, links an existing account
// by verified email, creates the first owner on an empty instance, or creates
// a new member account when signup is enabled or a valid invite is presented.
func AuthenticateOIDC(
	ctx context.Context,
	box *storage.Box,
	profile *oidc.Profile,
	allowSignup bool,
	inviteToken string,
) (OIDCResult, error) {
	provider := oidc.ProviderKey
	email := normalizeEmail(profile.Email)
	displayName := resolveOIDCName(profile, email)

	return db.TransactionValue(ctx, func(ctx context.Context) (OIDCResult, error) {
		var invite *models.Invite
		if strings.TrimSpace(inviteToken) != "" {
			found, err := FindActiveInvite(ctx, inviteToken)
			if err != nil {
				return OIDCResult{}, err
			}
			invite = &found
		}

		// 1. Returning user matched by (provider, provider_id).
		linked, err := model.Query[models.User]().
			WhereEq("provider", provider).
			WhereEq("provider_id", profile.ID).
			First(ctx)
		if err == nil {
			if err := CheckNotBlocked(&linked); err != nil {
				return OIDCResult{}, err
			}
			folderID, err := applyInviteIfMatching(ctx, invite, &linked, email)
			if err != nil {
				return OIDCResult{}, err
			}

			return OIDCResult{User: &linked, InviteFolderID: folderID}, nil
		}
		if _, ok := errors.AsType[*db.NotFoundError](err); !ok {
			return OIDCResult{}, err
		}

		// 2. Existing user matched by verified email address.
		if email != "" {
			existing, err := model.Query[models.User]().WhereEq("email", email).First(ctx)
			if err == nil {
				if profile.VerifiedEmail() == "" {
					return OIDCResult{}, ErrOIDCEmailNotVerified
				}
				// A blocked account isn't linked to a new sign-in either.
				if err := CheckNotBlocked(&existing); err != nil {
					return OIDCResult{}, err
				}
				if existing.Provider == nil || existing.ProviderID == nil {
					if err := model.Update(ctx, &existing, db.Values{
						"provider":    provider,
						"provider_id": profile.ID,
					}); err != nil {
						return OIDCResult{}, err
					}
					existing.Provider = &provider
					existing.ProviderID = &profile.ID
				} else if *existing.Provider != provider || *existing.ProviderID != profile.ID {
					return OIDCResult{}, ErrOIDCAccountConflict
				}
				folderID, err := applyInviteIfMatching(ctx, invite, &existing, email)
				if err != nil {
					return OIDCResult{}, err
				}

				return OIDCResult{User: &existing, InviteFolderID: folderID}, nil
			}
			if _, ok := errors.AsType[*db.NotFoundError](err); !ok {
				return OIDCResult{}, err
			}
		}

		// 3. Brand-new instance: the first OIDC sign-in becomes the owner.
		hasOwner, err := HasOwner(ctx)
		if err != nil {
			return OIDCResult{}, err
		}
		if !hasOwner {
			if email == "" {
				return OIDCResult{}, ErrOIDCEmailMissing
			}
			user := models.User{
				Name:       displayName,
				Email:      email,
				Password:   nil,
				Role:       models.UserRoleOwner,
				Provider:   &provider,
				ProviderID: &profile.ID,
			}
			if err := createUser(ctx, box, &user); err != nil {
				return OIDCResult{}, err
			}
			if err := createPersonalFolder(ctx, box, user.ID); err != nil {
				return OIDCResult{}, err
			}

			return OIDCResult{User: &user}, nil
		}

		// 4. New account via a valid invite link (allowed even when open signup is off).
		if invite != nil {
			if email != "" && normalizeEmail(invite.Email) != email {
				return OIDCResult{}, ErrOIDCInviteMismatch
			}
			user := models.User{
				Name:       displayName,
				Email:      invite.Email,
				Password:   nil,
				Role:       models.UserRoleMember,
				Provider:   &provider,
				ProviderID: &profile.ID,
			}
			if err := createUser(ctx, box, &user); err != nil {
				return OIDCResult{}, err
			}
			if err := model.Update(ctx, invite, db.Values{"accepted_at": date.Now(ctx)}); err != nil {
				return OIDCResult{}, err
			}
			if err := createPersonalFolder(ctx, box, user.ID); err != nil {
				return OIDCResult{}, err
			}
			if invite.FolderID != nil {
				role := models.MemberRoleViewer
				if invite.FolderRole != nil && *invite.FolderRole == models.MemberRoleEditor {
					role = models.MemberRoleEditor
				}
				if err := SetFolderMember(ctx, *invite.FolderID, user.ID, role); err != nil {
					return OIDCResult{}, err
				}
			}

			return OIDCResult{User: &user, InviteFolderID: invite.FolderID}, nil
		}

		// 5. Open signup via OIDC (enabled by default for Pocket ID households).
		if !allowSignup {
			return OIDCResult{}, ErrOIDCSignupDisabled
		}
		if email == "" {
			return OIDCResult{}, ErrOIDCEmailMissing
		}

		user := models.User{
			Name:       displayName,
			Email:      email,
			Password:   nil,
			Role:       models.UserRoleMember,
			Provider:   &provider,
			ProviderID: &profile.ID,
		}
		if err := createUser(ctx, box, &user); err != nil {
			return OIDCResult{}, err
		}
		if err := createPersonalFolder(ctx, box, user.ID); err != nil {
			return OIDCResult{}, err
		}

		return OIDCResult{User: &user}, nil
	})
}

func applyInviteIfMatching(ctx context.Context, invite *models.Invite, user *models.User, email string) (*int64, error) {
	if invite == nil {
		return nil, nil
	}
	userEmail := normalizeEmail(user.Email)
	if userEmail != normalizeEmail(invite.Email) && (email == "" || email != normalizeEmail(invite.Email)) {
		return nil, ErrOIDCInviteMismatch
	}
	if err := model.Update(ctx, invite, db.Values{"accepted_at": date.Now(ctx)}); err != nil {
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

	return invite.FolderID, nil
}

func resolveOIDCName(profile *oidc.Profile, email string) string {
	if name := strings.TrimSpace(profile.Name); name != "" {
		return name
	}
	if nick := strings.TrimSpace(profile.Nickname); nick != "" {
		return nick
	}
	if local, _, ok := strings.Cut(email, "@"); ok && local != "" {
		return local
	}

	return "Member"
}
