package health

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"sync"
	"time"

	"go.laravel.com/model"

	"app/internal/alerts"
	"app/internal/engine"
	"app/internal/storage"
	"app/models"
	"app/services"
	"app/settings"
)

// pageTimeout bounds every live look the Server tab takes.
const pageTimeout = 2 * time.Second

// checksStale is how old the last check may get before the page says the
// checks have stopped. They run every minute.
const checksStale = 10 * time.Minute

// Status is what the owner sees on the Server tab under Admin. It never holds file or
// folder names, device IDs, addresses or Syncthing's own error texts.
type Status struct {
	CheckedAt *time.Time  `json:"checked_at"`
	Problems  []Problem   `json:"problems"`
	Sync      SyncView    `json:"sync"`
	Disks     []DiskView  `json:"disks"`
	Uploads   *UploadView `json:"uploads"`
	Backup    BackupView  `json:"backup"`
	Devices   []Device    `json:"devices"`
	Messages  MessageView `json:"messages"`
}

// Problem is one line at the top of the page.
type Problem struct {
	Kind   string     `json:"kind"`
	Title  string     `json:"title"`
	Detail string     `json:"detail"`
	Since  *time.Time `json:"since"`
}

type SyncView struct {
	Configured bool       `json:"configured"`
	Running    bool       `json:"running"`
	Since      *time.Time `json:"since"`
	// FoldersFailing is nil when it isn't known.
	FoldersFailing *int       `json:"folders_failing"`
	LastProblem    *PastIssue `json:"last_problem"`
}

type PastIssue struct {
	Title    string     `json:"title"`
	At       time.Time  `json:"at"`
	SolvedAt *time.Time `json:"solved_at"`
}

type DiskView struct {
	Label string `json:"label"`
	// Free and Total are nil when the disk couldn't be read in time.
	Free  *int64 `json:"free"`
	Total *int64 `json:"total"`
	Low   bool   `json:"low"`
}

type UploadView struct {
	Count int   `json:"count"`
	Bytes int64 `json:"bytes"`
}

// BackupView says how the database backup is: ok, unchecked, old, damaged,
// missing, never, or unknown.
type BackupView struct {
	State  string     `json:"state"`
	MadeAt *time.Time `json:"made_at"`
}

type Device struct {
	ID       int64     `json:"id"`
	OwnerID  int64     `json:"-"`
	Name     string    `json:"name"`
	Owner    string    `json:"owner"`
	LastSeen time.Time `json:"last_seen"`
	// Connection is direct, relay or none.
	Connection string `json:"connection"`
	Away       bool   `json:"away"`
}

type MessageView struct {
	On           bool      `json:"on"`
	LastDelivery *Delivery `json:"last_delivery"`
}

// Load gathers the page. Each live look waits at most a couple of seconds,
// and none walks a folder. viewerID is the owner looking at it.
func Load(ctx context.Context, svc *services.Services, viewerID int64, now time.Time) (Status, error) {
	now = now.UTC()
	snap, haveSnap, err := LoadSnapshot(ctx)
	if err != nil {
		return Status{}, err
	}
	open, err := model.Query[models.Alert]().WhereNull("solved_at").WhereNotNull("opened_at").OrderBy("opened_at").Get(ctx)
	if err != nil {
		return Status{}, err
	}
	devices, people, err := activeDevices(ctx)
	if err != nil {
		return Status{}, err
	}

	var (
		wg      sync.WaitGroup
		running bool
		conns   map[string]engine.Connection
		disks   []DiskView
		uploads *UploadView
		backup  fs.FileInfo
		backErr error
	)
	if svc.SyncConfigured && svc.Engine != nil {
		wg.Go(func() {
			lookCtx, cancel := context.WithTimeout(ctx, pageTimeout)
			defer cancel()
			running = svc.Engine.Ping(lookCtx)
			if running {
				conns, _ = svc.Engine.Connections(lookCtx)
			}
		})
	}
	wg.Go(func() { disks = diskViews(svc, open) })
	wg.Go(func() {
		type result struct {
			count int
			bytes int64
			err   error
		}
		r, done := alerts.Within("uploads:"+svc.Box.Root(), pageTimeout, func() result {
			count, bytes, err := svc.Uploads.Unfinished()
			return result{count, bytes, err}
		})
		if done && r.err == nil {
			uploads = &UploadView{Count: r.count, Bytes: r.bytes}
		}
	})
	wg.Go(func() {
		path := alerts.BackupPath(svc.Box.StateRoot())
		type result struct {
			info fs.FileInfo
			err  error
		}
		r, done := alerts.Within("stat:"+path, pageTimeout, func() result {
			info, err := alerts.StatBackup(path)
			return result{info, err}
		})
		backup, backErr = r.info, r.err
		if !done {
			backErr = errors.New("timeout")
		}
	})
	wg.Wait()

	st := Status{Disks: disks, Uploads: uploads, Problems: []Problem{}}
	if haveSnap {
		checked := snap.CheckedAt
		st.CheckedAt = &checked
	}

	// Sync.
	st.Sync = SyncView{Configured: svc.SyncConfigured, Running: running}
	if svc.SyncConfigured {
		if haveSnap && snap.SyncUp == running && snap.SyncSince != nil {
			st.Sync.Since = snap.SyncSince
		}
		if haveSnap && running && snap.FoldersKnown {
			n := snap.FoldersFailing
			st.Sync.FoldersFailing = &n
		}
		last, err := model.Query[models.Alert]().WhereEq("kind", string(alerts.KindSync)).OrderByDesc("id").First(ctx)
		if err == nil && last.OpenedAt != nil {
			st.Sync.LastProblem = &PastIssue{Title: "Sync stopped answering", At: *last.OpenedAt, SolvedAt: last.SolvedAt}
		}
	}

	// Backup.
	st.Backup = backupView(snap.Backup, backup, backErr, now)

	// Devices.
	byDevice := map[string]models.Alert{}
	for _, a := range open {
		byDevice[a.Key] = a
	}
	st.Devices = make([]Device, 0, len(devices))
	for _, d := range devices {
		seen := lastSeen(d)
		connection := "none"
		if c, ok := conns[d.EngineDeviceID]; ok && c.Connected {
			seen = now
			connection = "direct"
			if c.Relayed {
				connection = "relay"
			}
		}
		_, away := byDevice[deviceKey(d.ID)]
		st.Devices = append(st.Devices, Device{
			ID: d.ID, OwnerID: d.UserID, Name: d.Name, Owner: people[d.UserID].Name,
			LastSeen: seen, Connection: connection, Away: away,
		})
	}

	// Problems, open ones first, then what's wrong right now but sends no message.
	names := map[string]Device{}
	for _, d := range st.Devices {
		names[deviceKey(d.ID)] = d
	}
	if haveSnap && now.Sub(snap.CheckedAt) > checksStale {
		st.Problems = append(st.Problems, Problem{
			Kind: "checks", Title: "Skrin has stopped checking the server", Since: st.CheckedAt,
			Detail: "New problems won't show here or send messages until it's back. Restarting Skrin usually helps.",
		})
	}
	syncListed := false
	for _, a := range open {
		p := Problem{Kind: a.Kind, Since: a.OpenedAt}
		switch alerts.Kind(a.Kind) {
		case alerts.KindSync:
			syncListed = true
			p.Since = &a.FirstSeenAt
			p.Title = "Sync isn't answering"
			p.Detail = "Devices aren't getting changes until it's back. Restarting Skrin usually helps."
		case alerts.KindDisk:
			p.Title = "Disk space is low"
			p.Detail = fmt.Sprintf("Less than %s free. Uploads stop when the disk is full.", alerts.FormatBytes(a.Amount))
		case alerts.KindDevice:
			d, ok := names[a.Key]
			if !ok {
				continue
			}
			p.Title = fmt.Sprintf("%s hasn't been seen for a while", d.Name)
			p.Detail = "Open Skrin on it, or remove it in Devices if it's gone."
			if d.OwnerID != viewerID {
				// Devices lists only your own, so the other person has to do it.
				p.Detail = fmt.Sprintf("It belongs to %s. Ask them to open Skrin on it, or to remove it in Devices if it's gone.", d.Owner)
			}
			seen := d.LastSeen
			p.Since = &seen
		case alerts.KindBackup:
			switch a.Reason {
			case alerts.BackupDamaged:
				p.Title = "The database backup failed its check"
			case alerts.BackupMissing:
				p.Title = "The database backup is missing"
			default:
				p.Title = "The database backup is late"
			}
			p.Detail = "Check the nightly backup job on the server."
		}
		st.Problems = append(st.Problems, p)
	}
	if svc.SyncConfigured && !running && !syncListed {
		var since *time.Time
		if waiting, err := model.Query[models.Alert]().WhereEq("key", "sync").WhereNull("solved_at").First(ctx); err == nil {
			since = &waiting.FirstSeenAt
		}
		st.Problems = append(st.Problems, Problem{
			Kind: string(alerts.KindSync), Title: "Sync isn't answering", Since: since,
			Detail: fmt.Sprintf("If it stays this way for %d minutes, you'll get a message.", int(alerts.SyncDownAfter/time.Minute)),
		})
	}
	if st.Sync.FoldersFailing != nil && *st.Sync.FoldersFailing > 0 {
		n := *st.Sync.FoldersFailing
		title := strconv.Itoa(n) + " folders can't sync"
		if n == 1 {
			title = "1 folder can't sync"
		}
		st.Problems = append(st.Problems, Problem{
			Kind: "folders", Title: title, Since: snap.FoldersFailingSince,
			Detail: "Often a file that's open elsewhere or a disk that's full. It usually clears by itself.",
		})
	}

	// Messages.
	hook, err := settings.LoadWebhook(ctx)
	st.Messages = MessageView{On: err == nil && hook.Active()}
	if st.Messages.On && haveSnap {
		st.Messages.LastDelivery = snap.LastDelivery
	}

	return st, nil
}

func diskViews(svc *services.Services, open []models.Alert) []DiskView {
	lowKeys := map[string]bool{}
	for _, a := range open {
		if a.Kind == string(alerts.KindDisk) {
			lowKeys[a.Key] = true
		}
	}
	reserve := svc.Uploads.MinFreeSpace()
	look := func(label, key, path string, reserve int64) DiskView {
		v := DiskView{Label: label, Low: lowKeys[key]}
		type result struct {
			u  storage.DiskUsage
			ok bool
		}
		r, done := alerts.Within("statfs:"+path, pageTimeout, func() result {
			u, ok := storage.DiskUsageAt(path)
			return result{u, ok}
		})
		if done && r.ok {
			free, total := r.u.FreeBytes, r.u.TotalBytes
			v.Free, v.Total = &free, &total
			v.Low = v.Low || alerts.DiskCondition(free, total, reserve) == alerts.Bad
		}

		return v
	}

	files, state := svc.Box.Root(), svc.Box.StateRoot()
	if same, ok := sameDisk(nil, files, state); !ok || same {
		return []DiskView{look("Files and database", "disk", files, reserve)}
	}

	return []DiskView{look("Files", "disk:files", files, reserve), look("The database", "disk:state", state, 0)}
}

func backupView(memo alerts.BackupMemo, info fs.FileInfo, err error, now time.Time) BackupView {
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return BackupView{State: "unknown"}
		}
		if memo.Seen {
			return BackupView{State: "missing"}
		}
		return BackupView{State: "never"}
	}
	made := info.ModTime().UTC()
	v := BackupView{MadeAt: &made}
	switch {
	case now.Sub(made) > alerts.BackupMaxAge:
		v.State = "old"
	case memo.Checked && memo.ModTime.Equal(info.ModTime()) && memo.Size == info.Size():
		v.State = map[bool]string{true: "ok", false: "damaged"}[memo.OK]
	default:
		v.State = "unchecked"
	}

	return v
}
