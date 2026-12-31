// Package health watches the server for the owner: it measures what can go
// wrong, keeps the problems in the alerts table, sends their messages, and
// gathers what the Server tab under Admin shows.
package health

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/accounts"
	"app/internal/alerts"
	"app/internal/storage"
	"app/models"
	"app/services"
	"app/settings"
)

// snapshotKey is the setting that carries what the last check learned to the
// web server, which runs in another process.
const snapshotKey = "status_snapshot"

// maxSendsPerCheck keeps one check from spending long on deliveries.
const maxSendsPerCheck = 20

// Snapshot is what the last check found. It holds counts and times only.
type Snapshot struct {
	CheckedAt time.Time `json:"checked_at"`
	// SyncSince is when sync was last seen to start or stop answering.
	SyncUp    bool       `json:"sync_up"`
	SyncSince *time.Time `json:"sync_since,omitempty"`
	// FoldersFailing counts folders that can't sync; FoldersKnown is false
	// when sync couldn't be asked.
	FoldersKnown        bool              `json:"folders_known"`
	FoldersFailing      int               `json:"folders_failing"`
	FoldersFailingSince *time.Time        `json:"folders_failing_since,omitempty"`
	Backup              alerts.BackupMemo `json:"backup"`
	// LastDelivery says how the last message went, in words safe to show.
	LastDelivery *Delivery `json:"last_delivery,omitempty"`
}

// Delivery is the outcome of one sent message.
type Delivery struct {
	At     time.Time `json:"at"`
	OK     bool      `json:"ok"`
	Reason string    `json:"reason,omitempty"`
}

// LoadSnapshot reads what the last check found.
func LoadSnapshot(ctx context.Context) (Snapshot, bool, error) {
	raw, err := settings.ReadValue(ctx, snapshotKey)
	if err != nil || raw == "" {
		return Snapshot{}, false, err
	}
	var s Snapshot
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return Snapshot{}, false, nil
	}

	return s, true, nil
}

func saveSnapshot(ctx context.Context, s Snapshot) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}

	return settings.WriteValue(ctx, snapshotKey, string(raw))
}

// Checker runs one check. Its fields are what tests replace.
type Checker struct {
	Services *services.Services
	Sender   *alerts.Sender
	// Disk and SameDisk look at the disks; nil means the real ones.
	Disk     func(path string) (storage.DiskUsage, bool)
	SameDisk func(a, b string) (bool, bool)
}

// NewChecker returns a checker for the real server.
func NewChecker(svc *services.Services) *Checker {
	return &Checker{Services: svc, Sender: alerts.NewSender()}
}

// AdminLink is the Admin page's address, for messages, or "" when APP_URL isn't set.
func AdminLink(appURL string) string {
	base := strings.TrimRight(strings.TrimSpace(appURL), "/")
	if base == "" {
		return ""
	}

	return base + AdminPath
}

// AdminPath is where the owner sees how the server is doing. /status is the browser's JSON.
const AdminPath = "/admin"

// Check measures everything once at now, updates the problems, and sends
// whatever messages are due.
func (c *Checker) Check(ctx context.Context, now time.Time) error {
	svc := c.Services
	now = now.UTC()
	snap, _, err := LoadSnapshot(ctx)
	if err != nil {
		return err
	}

	readings := []alerts.Reading{}
	readings = append(readings, c.syncReadings(ctx, &snap, now)...)
	readings = append(readings, c.diskReadings()...)
	devices, err := c.deviceReadings(ctx, now)
	if err != nil {
		return err
	}
	readings = append(readings, devices...)
	readings = append(readings, c.backupReading(ctx, &snap, now))

	if err := apply(ctx, readings, now); err != nil {
		return err
	}
	if err := c.deliver(ctx, &snap, now, AdminLink(svc.AppURL)); err != nil {
		return err
	}
	snap.CheckedAt = now

	return saveSnapshot(ctx, snap)
}

func (c *Checker) syncReadings(ctx context.Context, snap *Snapshot, now time.Time) []alerts.Reading {
	svc := c.Services
	if !svc.SyncConfigured || svc.Engine == nil {
		snap.SyncSince, snap.FoldersKnown = nil, false
		return nil
	}
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	up := svc.Engine.Ping(pingCtx)
	cancel()
	if !snap.CheckedAt.IsZero() && up != snap.SyncUp {
		since := now
		snap.SyncSince = &since
	}
	snap.SyncUp = up

	reading := alerts.Reading{Key: "sync", Kind: alerts.KindSync, Condition: alerts.Good, Wait: alerts.SyncDownAfter}
	if !up {
		reading.Condition = alerts.Bad
		snap.FoldersKnown = false
		return []alerts.Reading{reading}
	}

	failing, known := c.failingFolders(ctx)
	if known {
		if failing > 0 && (snap.FoldersFailing == 0 || snap.FoldersFailingSince == nil) {
			since := now
			snap.FoldersFailingSince = &since
		}
		if failing == 0 {
			snap.FoldersFailingSince = nil
		}
		snap.FoldersFailing = failing
	}
	snap.FoldersKnown = known

	return []alerts.Reading{reading}
}

// failingFolders counts Skrin's folders that Syncthing says can't sync. Only
// the count is kept: Syncthing's error texts can hold paths and device IDs.
func (c *Checker) failingFolders(ctx context.Context) (int, bool) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ids, err := c.Services.Engine.ListFolders(ctx)
	if err != nil {
		return 0, false
	}
	failing := 0
	for _, id := range ids {
		if !strings.HasPrefix(id, accounts.FolderKeyPrefix) {
			continue
		}
		folderCtx, done := context.WithTimeout(ctx, 3*time.Second)
		status, err := c.Services.Engine.FolderStatus(folderCtx, id)
		done()
		if err != nil {
			if ctx.Err() != nil {
				return 0, false
			}
			continue
		}
		if status.State == "error" || status.Errors > 0 {
			failing++
		}
	}

	return failing, true
}

// DiskKeys are the problem keys a disk reading can have.
var diskKeys = []string{"disk", "disk:files", "disk:state"}

func (c *Checker) diskReadings() []alerts.Reading {
	svc := c.Services
	reserve := svc.Uploads.MinFreeSpace()
	files, state := svc.Box.Root(), svc.Box.StateRoot()
	usage := func(key, path string) (storage.DiskUsage, bool) {
		look := c.Disk
		if look == nil {
			look = storage.DiskUsageAt
		}
		type result struct {
			u  storage.DiskUsage
			ok bool
		}
		r, done := alerts.Within("statfs:"+path, alerts.LookTimeout, func() result {
			u, ok := look(path)
			return result{u, ok}
		})

		return r.u, done && r.ok
	}
	reading := func(key, reason, path string, reserve int64) alerts.Reading {
		r := alerts.Reading{Key: key, Kind: alerts.KindDisk, Reason: reason}
		if u, ok := usage(key, path); ok {
			r.Condition = alerts.DiskCondition(u.FreeBytes, u.TotalBytes, reserve)
			r.Amount = alerts.DiskLimit(u.TotalBytes, reserve)
		}

		return r
	}

	same, ok := sameDisk(c.SameDisk, files, state)
	if !ok {
		out := make([]alerts.Reading, 0, len(diskKeys))
		for _, key := range diskKeys {
			out = append(out, alerts.Reading{Key: key, Kind: alerts.KindDisk})
		}
		return out
	}
	if same {
		return []alerts.Reading{reading("disk", alerts.DiskBoth, files, reserve)}
	}

	return []alerts.Reading{
		reading("disk:files", alerts.DiskFiles, files, reserve),
		// The upload reserve is about the files disk only.
		reading("disk:state", alerts.DiskState, state, 0),
	}
}

func sameDisk(look func(a, b string) (bool, bool), a, b string) (bool, bool) {
	if a == b {
		return true, true
	}
	if look == nil {
		look = storage.SameDisk
	}
	type result struct{ same, ok bool }
	r, done := alerts.Within("samedisk:"+a+"\x00"+b, alerts.LookTimeout, func() result {
		same, ok := look(a, b)
		return result{same, ok}
	})

	return r.same, done && r.ok
}

// activeDevices returns the devices of people who aren't blocked or removed,
// with their owners.
func activeDevices(ctx context.Context) ([]models.Device, map[int64]models.User, error) {
	users, err := model.Query[models.User]().Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	people := make(map[int64]models.User, len(users))
	for _, u := range users {
		if !u.IsBlocked() && !u.IsRemoved() {
			people[u.ID] = u
		}
	}
	all, err := model.Query[models.Device]().OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	devices := make([]models.Device, 0, len(all))
	for _, d := range all {
		if _, ok := people[d.UserID]; ok {
			devices = append(devices, d)
		}
	}

	return devices, people, nil
}

func lastSeen(d models.Device) time.Time {
	if d.LastSeenAt != nil {
		return *d.LastSeenAt
	}

	return d.CreatedAt
}

func deviceKey(id int64) string { return "device:" + strconv.FormatInt(id, 10) }

func (c *Checker) deviceReadings(ctx context.Context, now time.Time) ([]alerts.Reading, error) {
	devices, _, err := activeDevices(ctx)
	if err != nil {
		return nil, err
	}
	connected := map[string]bool{}
	if c.Services.SyncConfigured && c.Services.Engine != nil {
		connCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		if conns, err := c.Services.Engine.Connections(connCtx); err == nil {
			for id, conn := range conns {
				connected[id] = conn.Connected
			}
		}
		cancel()
	}

	out := make([]alerts.Reading, 0, len(devices))
	for _, d := range devices {
		r := alerts.Reading{Key: deviceKey(d.ID), Kind: alerts.KindDevice, Condition: alerts.Good}
		if !connected[d.EngineDeviceID] && now.Sub(lastSeen(d)) > alerts.DeviceAwayAfter {
			r.Condition = alerts.Bad
		}
		out = append(out, r)
	}

	return out, nil
}

func (c *Checker) backupReading(ctx context.Context, snap *Snapshot, now time.Time) alerts.Reading {
	path := alerts.BackupPath(c.Services.Box.StateRoot())
	type result struct {
		info fs.FileInfo
		err  error
	}
	r, done := alerts.Within("stat:"+path, alerts.LookTimeout, func() result {
		info, err := alerts.StatBackup(path)
		return result{info, err}
	})
	if !done {
		r.err = errors.New("the backup folder didn't answer in time")
	}

	return alerts.BackupReading(&snap.Backup, r.info, r.err, func() (bool, error) {
		checkCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		return alerts.CheckBackup(checkCtx, path)
	}, now)
}

// apply steps every open problem with its reading, and closes those whose
// thing is gone without a message.
func apply(ctx context.Context, readings []alerts.Reading, now time.Time) error {
	rows, err := model.Query[models.Alert]().WhereNull("solved_at").OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	current := make(map[string]models.Alert, len(rows))
	for _, row := range rows {
		current[row.Key] = row
	}

	seen := make(map[string]bool, len(readings))
	for _, r := range readings {
		seen[r.Key] = true
		var before *alerts.Problem
		if row, ok := current[r.Key]; ok {
			p := toProblem(row)
			before = &p
		}
		after, change := alerts.Step(before, r, now)
		if err := store(ctx, after, change); err != nil {
			return err
		}
	}
	for key, row := range current {
		if seen[key] {
			continue
		}
		after, change := alerts.Retire(toProblem(row), now)
		if err := store(ctx, after, change); err != nil {
			return err
		}
	}

	return nil
}

func (c *Checker) deliver(ctx context.Context, snap *Snapshot, now time.Time, link string) error {
	hook, err := settings.LoadWebhook(ctx)
	if err != nil {
		return nil
	}
	if !hook.Active() {
		// Open problems wait and go out once messages are on. One that's solved
		// meanwhile is old news by then, so its message is dropped.
		_, err := db.Table("alerts").WhereEq("solve_delivery", string(alerts.Queued)).
			Update(ctx, db.Values{"solve_delivery": string(alerts.Skipped), "updated_at": now})
		return err
	}
	rows, err := model.Query[models.Alert]().
		WhereEq("start_delivery", string(alerts.Queued)).
		OrWhereEq("solve_delivery", string(alerts.Queued)).
		OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}

	sent := 0
	for _, row := range rows {
		p := toProblem(row)
		for sent < maxSendsPerCheck {
			state, due := alerts.Due(p, now)
			if !due {
				break
			}
			sendErr := c.Sender.Send(ctx, hook.Address, hook.Format, alerts.MessageFor(p, state, now, link))
			sent++
			if sendErr != nil {
				p = alerts.Failed(p, now)
				snap.LastDelivery = &Delivery{At: now, Reason: safeReason(sendErr)}
				if err := store(ctx, p, alerts.Updated); err != nil {
					return err
				}
				// The address is probably down: try the rest at the next check.
				return nil
			}
			p = alerts.Delivered(p, state)
			snap.LastDelivery = &Delivery{At: now, OK: true}
			if err := store(ctx, p, alerts.Updated); err != nil {
				return err
			}
		}
	}

	return nil
}

// safeReason keeps only Skrin's own words about a failed delivery.
func safeReason(err error) string {
	var d *alerts.DeliveryError
	if errors.As(err, &d) {
		return d.Reason
	}

	return "Could not reach the address."
}

func toProblem(a models.Alert) alerts.Problem {
	return alerts.Problem{
		ID:            a.ID,
		Key:           a.Key,
		Kind:          alerts.Kind(a.Kind),
		Reason:        a.Reason,
		Amount:        a.Amount,
		FirstSeenAt:   a.FirstSeenAt,
		OpenedAt:      a.OpenedAt,
		SolvedAt:      a.SolvedAt,
		Start:         alerts.Delivery(a.StartDelivery),
		Solve:         alerts.Delivery(a.SolveDelivery),
		Attempts:      a.Attempts,
		NextAttemptAt: a.NextAttemptAt,
	}
}

func store(ctx context.Context, p alerts.Problem, change alerts.Change) error {
	switch change {
	case alerts.Created:
		row := models.Alert{
			Key: p.Key, Kind: string(p.Kind), Reason: p.Reason, Amount: p.Amount,
			FirstSeenAt: p.FirstSeenAt, OpenedAt: p.OpenedAt, SolvedAt: p.SolvedAt,
			StartDelivery: string(p.Start), SolveDelivery: string(p.Solve),
			Attempts: p.Attempts, NextAttemptAt: p.NextAttemptAt,
		}
		return model.Create(ctx, &row)
	case alerts.Updated:
		_, err := db.Table("alerts").WhereEq("id", p.ID).Update(ctx, db.Values{
			"reason":          p.Reason,
			"amount":          p.Amount,
			"opened_at":       p.OpenedAt,
			"solved_at":       p.SolvedAt,
			"start_delivery":  string(p.Start),
			"solve_delivery":  string(p.Solve),
			"attempts":        p.Attempts,
			"next_attempt_at": p.NextAttemptAt,
			"updated_at":      time.Now().UTC(),
		})
		return err
	case alerts.Deleted:
		_, err := db.Table("alerts").WhereEq("id", p.ID).Delete(ctx)
		return err
	}

	return nil
}
