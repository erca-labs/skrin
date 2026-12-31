package migrations

import (
	"context"

	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/queue"
	"go.laravel.com/schema"
	"go.laravel.com/session"
)

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_sessions_table", Run: session.CreateTable},
	{Name: "0001_01_01_000002_create_cache_table", Run: cache.CreateTables},
	{Name: "0001_01_01_000003_create_jobs_table", Run: queue.CreateTables},
	{Name: "2026_12_25_190000_create_invites_table", Run: createInvitesTable},
	{Name: "2026_12_25_190001_create_folders_table", Run: createFoldersTable},
	{Name: "2026_12_25_200000_create_trash_items_table", Run: createTrashItemsTable},
	{Name: "2026_12_25_210000_create_shares_table", Run: createSharesTable},
	{Name: "2026_12_25_220000_create_devices_tables", Run: createDevicesTables},
	{Name: "2026_12_25_230000_add_folder_to_invites", Run: addFolderToInvites},
	{Name: "2026_12_25_235000_add_deleted_at_to_folders", Run: addDeletedAtToFolders},
	{Name: "2026_12_26_140000_add_oauth_to_users", Run: addOAuthToUsers},
	{Name: "2026_12_26_150000_create_settings_table", Run: createSettingsTable},
	{Name: "2026_12_27_000000_add_byte_limits_to_shares", Run: addByteLimitsToShares},
	{Name: "2026_12_27_120000_create_reset_links_table", Run: createResetLinksTable},
	{Name: "2026_12_27_180000_add_blocked_at_to_users", Run: addBlockedAtToUsers},
	{Name: "2026_12_27_190000_add_removed_at_to_users", Run: addRemovedAtToUsers},
	{Name: "2026_12_27_200000_create_alerts_table", Run: createAlertsTable},
}

func createUsersTable(ctx context.Context) error {
	return schema.Create(ctx, "users", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("email").Unique()
		table.String("password")
		table.String("role").Default("member")
		table.RememberToken()
		table.Timestamps()
	})
}

func createInvitesTable(ctx context.Context) error {
	return schema.Create(ctx, "invites", func(table *schema.Blueprint) {
		table.ID()
		table.String("email")
		table.String("token_hash").Unique()
		table.ForeignID("invited_by").References("users").CascadeOnDelete()
		table.Timestamp("expires_at")
		table.Timestamp("accepted_at").Nullable()
		table.Timestamps()
	})
}

func createFoldersTable(ctx context.Context) error {
	if err := schema.Create(ctx, "folders", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("owner_id").Nullable().References("users").CascadeOnDelete()
		table.String("kind")
		table.String("name")
		table.String("disk_path").Unique()
		table.Timestamps()
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "folder_members", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("folder_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("role")
		table.Timestamps()
		table.Unique("folder_id", "user_id")
	})
}

func createTrashItemsTable(ctx context.Context) error {
	return schema.Create(ctx, "trash_items", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("folder_id").Constrained().CascadeOnDelete()
		table.ForeignID("deleted_by").References("users").CascadeOnDelete()
		table.String("original_path")
		table.String("name")
		table.String("kind")
		table.BigInteger("size").Default(0)
		table.String("trash_key").Unique()
		table.Timestamp("deleted_at")
		table.Timestamps()
	})
}

func createSharesTable(ctx context.Context) error {
	return schema.Create(ctx, "shares", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("folder_id").Constrained().CascadeOnDelete()
		table.ForeignID("created_by").References("users").CascadeOnDelete()
		table.String("path")
		table.String("name")
		table.String("kind")
		table.String("mode")
		table.String("slug").Unique()
		table.String("password_hash").Nullable()
		table.Timestamp("expires_at").Nullable()
		table.BigInteger("download_count").Default(0)
		table.BigInteger("upload_count").Default(0)
		table.Timestamps()
	})
}

func createDevicesTables(ctx context.Context) error {
	if err := schema.Create(ctx, "devices", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.String("kind").Default("mac")
		table.String("engine_device_id").Unique()
		table.String("token_hash").Unique()
		table.Timestamp("last_seen_at").Nullable()
		table.Boolean("paused").Default(false)
		table.Timestamps()
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "pairing_tokens", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("token_hash").Unique()
		table.String("device_name")
		table.Timestamp("expires_at")
		table.Timestamp("used_at").Nullable()
		table.Timestamps()
	})
}

func addFolderToInvites(ctx context.Context) error {
	return schema.Alter(ctx, "invites", func(table *schema.Blueprint) {
		table.ForeignID("folder_id").Nullable().Constrained().CascadeOnDelete()
		table.String("folder_role").Nullable()
	})
}

func addDeletedAtToFolders(ctx context.Context) error {
	return schema.Alter(ctx, "folders", func(table *schema.Blueprint) {
		table.Timestamp("deleted_at").Nullable()
	})
}

func addOAuthToUsers(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("password").Nullable().Change()
		table.String("provider").Nullable()
		table.String("provider_id").Nullable()
		table.Unique("provider", "provider_id")
	})
}

func createSettingsTable(ctx context.Context) error {
	return schema.Create(ctx, "settings", func(table *schema.Blueprint) {
		table.ID()
		table.String("key").Unique()
		table.Text("value")
		table.Timestamps()
	})
}

func addByteLimitsToShares(ctx context.Context) error {
	return schema.Alter(ctx, "shares", func(table *schema.Blueprint) {
		table.BigInteger("max_bytes").Default(0)
		table.BigInteger("uploaded_bytes").Default(0)
	})
}

// createResetLinksTable holds single-use links that let someone set a new
// password. Only a hash of each link's token is stored.
func createResetLinksTable(ctx context.Context) error {
	return schema.Create(ctx, "reset_links", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
		table.String("token_hash").Unique()
		table.Timestamp("expires_at")
		table.Timestamp("used_at").Nullable()
		table.Timestamps()
	})
}

// addBlockedAtToUsers marks accounts the owner has blocked. The column is
// nullable, so the version before it, which doesn't know it, keeps working.
func addBlockedAtToUsers(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.Timestamp("blocked_at").Nullable()
	})
}

// addRemovedAtToUsers marks accounts the owner has removed, which wait 30 days
// before they're deleted. They're blocked too, so a version that doesn't know
// the column still keeps them out.
func addRemovedAtToUsers(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.Timestamp("removed_at").Nullable()
	})
}

// createAlertsTable holds the problems the owner is told about: when each
// started and was solved, and whether its messages went out. It's a new
// table, so the version before, which doesn't know it, keeps working.
func createAlertsTable(ctx context.Context) error {
	return schema.Create(ctx, "alerts", func(table *schema.Blueprint) {
		table.ID()
		table.String("key").Index()
		table.String("kind")
		table.String("reason").Default("")
		table.BigInteger("amount").Default(0)
		table.Timestamp("first_seen_at")
		table.Timestamp("opened_at").Nullable()
		table.Timestamp("solved_at").Nullable()
		table.String("start_delivery")
		table.String("solve_delivery").Default("")
		table.Integer("attempts").Default(0)
		table.Timestamp("next_attempt_at").Nullable()
		table.Timestamps()
	})
}
