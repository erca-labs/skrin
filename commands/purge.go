package commands

import (
	"context"
	"fmt"
	"log/slog"

	"go.laravel.com/console"
	"go.laravel.com/date"

	"app/accounts"
	"app/internal/uploads"
	"app/services"
)

// PurgeTrash permanently removes Trash items, soft-deleted folders, and removed
// people older than 30 days.
type PurgeTrash struct{}

func (*PurgeTrash) Name() string { return "trash:purge" }
func (*PurgeTrash) Description() string {
	return "Permanently delete Trash items, folders, and removed people older than 30 days"
}

func (*PurgeTrash) Run(ctx context.Context, c *console.Console) error {
	svc := services.From(ctx)
	res, err := accounts.PurgeExpiredTrash(ctx, svc.Box, svc.Engine, accounts.TrashRetention)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.Stdout(), "Purged %d expired item(s) and %d expired folder(s) from Trash.\n", res.Items, res.Folders)
	if res.Items+res.Folders > 0 {
		slog.InfoContext(ctx, "Purged the Trash.", "items", res.Items, "folders", res.Folders)
	}

	people, err := accounts.PurgeRemovedPeople(ctx, svc.Box, svc.Engine)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.Stdout(), "Deleted %d removed account(s).\n", people)
	if people > 0 {
		slog.InfoContext(ctx, "Deleted removed accounts.", "accounts", people)
	}
	return nil
}

// PurgeUploads removes abandoned tus uploads and orphaned staging files older than 7 days.
type PurgeUploads struct{}

func (*PurgeUploads) Name() string { return "uploads:purge" }
func (*PurgeUploads) Description() string {
	return "Delete abandoned uploads and orphaned staging files older than 7 days"
}

func (*PurgeUploads) Run(ctx context.Context, c *console.Console) error {
	svc := services.From(ctx)
	res, err := svc.Uploads.PurgeExpired(date.Now(ctx), uploads.DefaultRetention)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.Stdout(), "Purged %d abandoned upload(s) and %d orphaned file(s).\n", res.Uploads, res.Orphans)
	if res.Uploads+res.Orphans > 0 {
		slog.InfoContext(ctx, "Purged abandoned uploads.", "uploads", res.Uploads, "orphans", res.Orphans)
	}
	return nil
}

// PurgeThumbnails deletes cached thumbnails and previews of files that have
// changed, moved, or gone, and left-over temporary files.
type PurgeThumbnails struct{}

func (*PurgeThumbnails) Name() string { return "thumbnails:purge" }
func (*PurgeThumbnails) Description() string {
	return "Delete cached thumbnails and previews of files that have changed or gone"
}

func (*PurgeThumbnails) Run(ctx context.Context, c *console.Console) error {
	n, err := services.From(ctx).Box.CleanThumbnails(date.Now(ctx))
	if err != nil {
		return err
	}
	fmt.Fprintf(c.Stdout(), "Deleted %d cached picture(s).\n", n)
	if n > 0 {
		slog.InfoContext(ctx, "Deleted cached pictures.", "pictures", n)
	}
	return nil
}
