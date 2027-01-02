// Package shares manages authenticated creation, listing, and revocation of share and drop links.
package shares

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/internal/storage"
	uploadstore "app/internal/uploads"
	"app/models"
	"app/services"
)

type createForm struct {
	Path        string `json:"path"`
	Mode        string `json:"mode"`
	Password    string `json:"password"`
	ExpiresDays string `json:"expires_days"`
	MaxBytes    string `json:"max_bytes"`
}

func (f *createForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Mode, rule.Required, rule.In(models.ShareModeView, models.ShareModeDrop)),
		rule.Field(&f.Password, rule.Max(200)),
		rule.Field(&f.ExpiresDays, rule.In("", "1", "7", "30")),
		rule.Field(&f.MaxBytes, rule.Max(40)),
	)
}

type shareView struct {
	ID            int64  `json:"id"`
	FolderID      int64  `json:"folder_id"`
	FolderName    string `json:"folder_name"`
	Path          string `json:"path"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Mode          string `json:"mode"`
	URL           string `json:"url"`
	HasPassword   bool   `json:"has_password"`
	ExpiresAt     string `json:"expires_at"`
	DownloadCount int64  `json:"download_count"`
	UploadCount   int64  `json:"upload_count"`
	MaxBytes      int64  `json:"max_bytes"`
	UploadedBytes int64  `json:"uploaded_bytes"`
}

func Index(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	accessible, err := accounts.ListAccessibleFolders(r, current)
	if err != nil {
		return web.Fail(err)
	}

	folderIDs := make([]int64, 0, len(accessible))
	folderNames := make(map[int64]string, len(accessible))
	for _, a := range accessible {
		folderIDs = append(folderIDs, a.Folder.ID)
		folderNames[a.Folder.ID] = a.Folder.Name
	}

	views := make([]shareView, 0)
	if len(folderIDs) > 0 {
		items, err := model.Query[models.Share]().
			WhereIn("folder_id", folderIDs).
			OrderByDesc("id").
			Get(r)
		if err != nil {
			return web.Fail(err)
		}

		now := date.Now(r)
		for _, s := range items {
			if s.IsExpired(now) {
				continue
			}
			exp := ""
			if s.ExpiresAt != nil {
				exp = s.ExpiresAt.UTC().Format(time.RFC3339)
			}
			views = append(views, shareView{
				ID:            s.ID,
				FolderID:      s.FolderID,
				FolderName:    folderNames[s.FolderID],
				Path:          s.Path,
				Name:          s.Name,
				Kind:          s.Kind,
				Mode:          s.Mode,
				URL:           "/s/" + s.Slug,
				HasPassword:   s.HasPassword(),
				ExpiresAt:     exp,
				DownloadCount: s.DownloadCount,
				UploadCount:   s.UploadCount,
				MaxBytes:      s.EffectiveDropMaxBytes(),
				UploadedBytes: s.UploadedBytes,
			})
		}
	}

	newURL, _ := r.Session().Value[string]("share_url")
	if newURL != "" {
		r.Session().Forget("share_url")
	}

	return inertia.Render("Shares", inertia.Props{
		"user":         current,
		"shares":       views,
		"newShareUrl":  newURL,
		"publicShares": services.From(r).PublicShares,
	})
}

func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("folder")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	current := models.CurrentUser(r)
	access, err := accounts.FindAccessibleFolder(r, current, id)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, accounts.ErrForbidden) {
			return web.Abort(http.StatusForbidden)
		}

		return web.Fail(err)
	}

	input, err := r.Validate[createForm]()
	if err != nil {
		return web.Fail(err)
	}
	if input.Mode == models.ShareModeDrop && !access.CanEdit() {
		return web.Abort(http.StatusForbidden)
	}

	box := services.From(r).Box
	root, err := box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	rel := storage.CleanRel(input.Path)
	if storage.HasHiddenPart(rel) {
		return web.Abort(http.StatusNotFound)
	}
	target, err := box.Resolve(root, rel)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	info, err := os.Lstat(target)
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		return web.Abort(http.StatusNotFound)
	}

	kind := models.EntryKindFile
	name := path.Base(rel)
	if info.IsDir() {
		kind = models.EntryKindDir
		if rel == "" {
			name = access.Folder.Name
		}
	} else if input.Mode == models.ShareModeDrop {
		return web.Fail(&web.InputError{
			Fields: validation.Errors{{Field: "mode", Messages: []string{"Upload-only drop links require a folder."}}},
		})
	}

	var passwordHash *string
	if pw := strings.TrimSpace(input.Password); pw != "" {
		if len(pw) < 6 {
			return web.Fail(&web.InputError{
				Fields: validation.Errors{{Field: "password", Messages: []string{"Use at least 6 characters for a share password."}}},
			})
		}
		hashed, err := hash.Make(r, pw)
		if err != nil {
			return web.Fail(err)
		}
		passwordHash = &hashed
	}

	var expiresAt *time.Time
	if input.ExpiresDays != "" {
		days, err := strconv.Atoi(input.ExpiresDays)
		if err == nil && days > 0 {
			exp := date.Now(r).Add(time.Duration(days) * 24 * time.Hour)
			expiresAt = &exp
		}
	}

	var maxBytes int64
	if input.Mode == models.ShareModeDrop {
		maxBytes = models.DefaultDropMaxBytes
		if raw := strings.TrimSpace(input.MaxBytes); raw != "" {
			parsed, err := uploadstore.ParseByteSize(raw)
			if err != nil || parsed <= 0 || parsed > models.MaxDropMaxBytes {
				return web.Fail(&web.InputError{
					Fields: validation.Errors{{Field: "max_bytes", Messages: []string{"Choose a size limit up to 50 GB."}}},
				})
			}
			maxBytes = parsed
		}
	}

	slug, err := newSlug()
	if err != nil {
		return web.Fail(err)
	}

	share := models.Share{
		FolderID:     access.Folder.ID,
		CreatedBy:    current.ID,
		Path:         rel,
		Name:         name,
		Kind:         kind,
		Mode:         input.Mode,
		Slug:         slug,
		PasswordHash: passwordHash,
		ExpiresAt:    expiresAt,
		MaxBytes:     maxBytes,
	}
	if err := model.Create(r, &share); err != nil {
		return web.Fail(err)
	}
	services.From(r).PublishShareCreated(r, access.Folder, share, services.OriginFromRequest(r))

	r.Session().Flash("share_url", "/s/"+slug)

	return web.RedirectRoute("shares")
}

func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("share")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	share, err := model.Query[models.Share]().Find(r, id)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}

	folder, err := model.Query[models.Folder]().Find(r, share.FolderID)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}

	allowed, err := canRevoke(r, models.CurrentUser(r), share, folder)
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		return web.Abort(http.StatusForbidden)
	}

	if err := model.Delete(r, &share); err != nil {
		return web.Fail(err)
	}
	services.From(r).PublishShareRemoved(r, folder, share.ID, services.OriginFromRequest(r))

	return web.RedirectRoute("shares")
}

func canRevoke(r *web.Request, current *models.User, share models.Share, folder models.Folder) (bool, error) {
	if current.IsOwner() {
		return true, nil
	}
	if folder.OwnerID != nil && *folder.OwnerID == current.ID {
		return true, nil
	}
	if folder.Kind == models.FolderKindPersonal {
		return false, nil
	}

	member, err := model.Query[models.FolderMember]().
		WhereEq("folder_id", folder.ID).
		WhereEq("user_id", current.ID).
		First(r)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return false, nil
		}

		return false, err
	}

	return share.CreatedBy == current.ID || member.Role == models.MemberRoleEditor, nil
}

func newSlug() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(buf), nil
}
