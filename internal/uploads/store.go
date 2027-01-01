// Package uploads implements a lightweight, filesystem-backed tus 1.0.0 upload store.
// Partial uploads stay under <data>/.skrin-uploads/ so Syncthing never touches incomplete files.
package uploads

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"app/internal/storage"
)

const (
	// DirName keeps incomplete uploads outside synced user/shared folders.
	DirName = ".skrin-uploads"
	// DefaultRetention is how long inactive uploads and orphaned staging files are kept.
	DefaultRetention = 7 * 24 * time.Hour
	// DefaultMaxUploadSize is the default per-file cap (10 GiB).
	DefaultMaxUploadSize int64 = 10 << 30
	// MaxUploadSize aliases DefaultMaxUploadSize.
	MaxUploadSize = DefaultMaxUploadSize
	// DefaultMinFreeSpace is the minimum free disk space kept in reserve (512 MiB).
	DefaultMinFreeSpace int64 = 512 << 20
	// MaxChunkSize bounds a single PATCH request body (16 MiB).
	MaxChunkSize int64 = 16 << 20
)

var (
	ErrNotFound          = errors.New("upload not found")
	ErrOffsetMismatch    = errors.New("upload offset mismatch")
	ErrTooLarge          = errors.New("upload exceeds declared length")
	ErrBadID             = errors.New("invalid upload id")
	ErrDropLimitExceeded = errors.New("drop link size limit exceeded")
	ErrInsufficientSpace = errors.New("insufficient free disk space")
)

// NotDirectoryError says that a file stands where an upload's folder path needs a directory.
type NotDirectoryError struct {
	// Path is the slash-separated path of that file, relative to the folder root.
	Path string
}

func (e *NotDirectoryError) Error() string {
	return "a file stands where a folder should be: " + e.Path
}

// Name returns the last part of the file's path, for messages.
func (e *NotDirectoryError) Name() string {
	return path.Base(e.Path)
}

// checkDir makes sure every part of dir is a name someone could give a directory by hand,
// stays inside folderRoot (symlinks included), and is a directory where it exists already.
func (s *Store) checkDir(folderRoot, dir string) error {
	if dir == "" {
		return nil
	}
	if storage.HasHiddenPart(dir) {
		return storage.ErrInvalidPath
	}
	parts := strings.Split(dir, "/")
	for _, part := range parts {
		if _, err := storage.ValidateName(part); err != nil {
			return storage.ErrInvalidPath
		}
	}
	for i := range parts {
		rel := strings.Join(parts[:i+1], "/")
		abs, err := s.box.Resolve(folderRoot, rel)
		if err != nil {
			return err
		}
		info, err := os.Stat(abs)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return &NotDirectoryError{Path: rel}
		}
	}
	_, err := s.box.Resolve(folderRoot, dir)

	return err
}

// FreeSpaceFunc returns available bytes on the storage filesystem and whether the check is supported.
type FreeSpaceFunc func() (int64, bool)

// DropQuota supplies a drop link's byte limit and completed total during atomic upload reservation.
type DropQuota struct {
	ShareID       int64
	MaxBytes      int64
	UploadedBytes int64
	// RefreshUploadedBytes, when non-nil, runs under the store's reservation lock so completed
	// share bytes and in-flight staging files are observed atomically.
	RefreshUploadedBytes func() (int64, error)
}

// Upload holds persisted metadata for one resumable upload.
type Upload struct {
	ID        string    `json:"id"`
	FolderID  int64     `json:"folder_id"`
	UserID    int64     `json:"user_id"`
	ShareID   int64     `json:"share_id,omitempty"`
	Dir       string    `json:"dir"`
	Filename  string    `json:"filename"`
	Length    int64     `json:"length"`
	Offset    int64     `json:"offset"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

// PurgeResult summarizes what PurgeExpired removed from the upload store.
type PurgeResult struct {
	Uploads int
	Orphans int
}

type keyLock struct {
	mu   sync.Mutex
	refs int
}

// Store manages resumable upload files under <box.Root()>/.skrin-uploads/.
type Store struct {
	box   *storage.Box
	root  string
	mu    sync.Mutex
	locks map[string]*keyLock

	reserveMu     sync.Mutex
	maxUploadSize int64
	minFreeSpace  int64
	freeSpace     FreeSpaceFunc
}

func NewStore(box *storage.Box) *Store {
	return &Store{
		box:           box,
		root:          filepath.Join(box.Root(), DirName),
		locks:         make(map[string]*keyLock),
		maxUploadSize: DefaultMaxUploadSize,
		minFreeSpace:  DefaultMinFreeSpace,
		freeSpace: func() (int64, bool) {
			u, ok := box.DiskUsage()
			if !ok {
				return 0, false
			}

			return u.FreeBytes, true
		},
	}
}

// ParseByteSize parses a non-negative integer byte count with an optional binary unit suffix
// (B, K/KB/KiB, M/MB/MiB, G/GB/GiB, T/TB/TiB).
func ParseByteSize(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("empty byte size")
	}

	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, errors.New("invalid byte size")
	}

	n, err := strconv.ParseInt(s[:i], 10, 64)
	if err != nil || n < 0 {
		return 0, errors.New("invalid byte size")
	}

	var mult int64 = 1
	switch strings.ToUpper(strings.TrimSpace(s[i:])) {
	case "", "B":
		mult = 1
	case "K", "KB", "KIB":
		mult = 1 << 10
	case "M", "MB", "MIB":
		mult = 1 << 20
	case "G", "GB", "GIB":
		mult = 1 << 30
	case "T", "TB", "TIB":
		mult = 1 << 40
	default:
		return 0, errors.New("unknown byte size unit")
	}

	if n > math.MaxInt64/mult {
		return 0, errors.New("byte size overflow")
	}

	return n * mult, nil
}

// ParseMaxUploadSize parses SKRIN_MAX_UPLOAD_SIZE, falling back to DefaultMaxUploadSize on empty or invalid values.
func ParseMaxUploadSize(raw string) int64 {
	v, err := ParseByteSize(raw)
	if err != nil || v <= 0 {
		return DefaultMaxUploadSize
	}

	return v
}

// ParseMinFreeSpace parses SKRIN_MIN_FREE_SPACE, falling back to DefaultMinFreeSpace on empty or invalid values.
func ParseMinFreeSpace(raw string) int64 {
	if strings.TrimSpace(raw) == "" {
		return DefaultMinFreeSpace
	}
	v, err := ParseByteSize(raw)
	if err != nil || v < 0 {
		return DefaultMinFreeSpace
	}

	return v
}

// MaxUploadSize returns the configured per-file upload size limit in bytes.
func (s *Store) MaxUploadSize() int64 {
	s.reserveMu.Lock()
	defer s.reserveMu.Unlock()

	return s.maxUploadSize
}

// SetMaxUploadSize sets the per-file upload size limit, falling back to DefaultMaxUploadSize when <= 0.
func (s *Store) SetMaxUploadSize(bytes int64) {
	s.reserveMu.Lock()
	defer s.reserveMu.Unlock()

	if bytes <= 0 {
		s.maxUploadSize = DefaultMaxUploadSize
		return
	}
	s.maxUploadSize = bytes
}

// MinFreeSpace returns the configured free-disk-space reserve in bytes.
func (s *Store) MinFreeSpace() int64 {
	s.reserveMu.Lock()
	defer s.reserveMu.Unlock()

	return s.minFreeSpace
}

// SetMinFreeSpace sets the free-disk-space reserve, falling back to DefaultMinFreeSpace when < 0.
func (s *Store) SetMinFreeSpace(bytes int64) {
	s.reserveMu.Lock()
	defer s.reserveMu.Unlock()

	if bytes < 0 {
		s.minFreeSpace = DefaultMinFreeSpace
		return
	}
	s.minFreeSpace = bytes
}

// SetFreeSpaceFunc overrides the filesystem free-space probe (useful in tests).
func (s *Store) SetFreeSpaceFunc(fn FreeSpaceFunc) {
	s.reserveMu.Lock()
	defer s.reserveMu.Unlock()

	s.freeSpace = fn
}

// InFlightShareBytes returns the total declared bytes of unfinished uploads belonging to shareID.
func (s *Store) InFlightShareBytes(shareID int64) int64 {
	if shareID <= 0 {
		return 0
	}
	s.reserveMu.Lock()
	defer s.reserveMu.Unlock()

	shareBytes, _, err := s.scanInFlightLocked(shareID)
	if err != nil {
		return 0
	}

	return shareBytes
}

func (s *Store) lock(id string) func() {
	s.mu.Lock()
	kl, ok := s.locks[id]
	if !ok {
		kl = &keyLock{}
		s.locks[id] = kl
	}
	kl.refs++
	s.mu.Unlock()

	kl.mu.Lock()
	return func() {
		kl.mu.Unlock()
		s.mu.Lock()
		kl.refs--
		if kl.refs == 0 && s.locks[id] == kl {
			delete(s.locks, id)
		}
		s.mu.Unlock()
	}
}

func (s *Store) Create(folderID, userID int64, folderRoot, dir, filename string, length int64) (Upload, error) {
	return s.create(folderID, userID, folderRoot, dir, filename, length, nil)
}

func (s *Store) CreateDrop(folderID, userID int64, folderRoot, dir, filename string, length int64, quota DropQuota) (Upload, error) {
	return s.create(folderID, userID, folderRoot, dir, filename, length, &quota)
}

func (s *Store) create(folderID, userID int64, folderRoot, dir, filename string, length int64, quota *DropQuota) (Upload, error) {
	if length < 0 {
		return Upload{}, ErrTooLarge
	}

	validName, err := storage.ValidateName(filename)
	if err != nil {
		return Upload{}, err
	}
	cleanDir := storage.CleanRel(dir)
	if err := s.checkDir(folderRoot, cleanDir); err != nil {
		return Upload{}, err
	}
	if cleanDir == "" {
		if _, err := s.box.Resolve(folderRoot, ""); err != nil {
			return Upload{}, err
		}
	}

	if err := s.checkFreeName(folderRoot, cleanDir, validName); err != nil {
		return Upload{}, err
	}

	s.reserveMu.Lock()
	defer s.reserveMu.Unlock()

	if length > s.maxUploadSize {
		return Upload{}, ErrTooLarge
	}
	if err := os.MkdirAll(s.root, 0o750); err != nil {
		return Upload{}, err
	}

	var shareID int64
	if quota != nil {
		shareID = quota.ShareID
	}
	inFlightShareBytes, totalInFlightRemaining, err := s.scanInFlightLocked(shareID)
	if err != nil {
		return Upload{}, err
	}

	if quota != nil {
		alreadyUploaded := quota.UploadedBytes
		if quota.RefreshUploadedBytes != nil {
			alreadyUploaded, err = quota.RefreshUploadedBytes()
			if err != nil {
				return Upload{}, err
			}
		}
		used := saturatingAdd(saturatingAdd(alreadyUploaded, inFlightShareBytes), length)
		if quota.MaxBytes <= 0 || used > quota.MaxBytes {
			return Upload{}, ErrDropLimitExceeded
		}
	}

	if s.freeSpace != nil {
		if freeBytes, ok := s.freeSpace(); ok {
			needed := saturatingAdd(saturatingAdd(totalInFlightRemaining, length), s.minFreeSpace)
			if freeBytes < needed {
				return Upload{}, ErrInsufficientSpace
			}
		}
	}

	id, err := newID()
	if err != nil {
		return Upload{}, err
	}

	binPath := filepath.Join(s.root, id+".bin")
	f, err := os.OpenFile(binPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return Upload{}, err
	}
	if err := f.Close(); err != nil {
		return Upload{}, err
	}

	now := time.Now().UTC()
	up := Upload{
		ID:        id,
		FolderID:  folderID,
		UserID:    userID,
		ShareID:   shareID,
		Dir:       cleanDir,
		Filename:  validName,
		Length:    length,
		Offset:    0,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.saveMeta(up); err != nil {
		_ = os.Remove(binPath)

		return Upload{}, err
	}

	return up, nil
}

func (s *Store) scanInFlightLocked(shareID int64) (int64, int64, error) {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, 0, nil
		}

		return 0, 0, err
	}

	var shareBytes int64
	var totalRemaining int64

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if !validID(id) {
			continue
		}
		if _, err := os.Stat(filepath.Join(s.root, id+".bin")); err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.root, name))
		if err != nil {
			continue
		}
		var up Upload
		if err := json.Unmarshal(data, &up); err != nil {
			continue
		}

		if shareID > 0 && up.ShareID == shareID && up.Length > 0 {
			shareBytes = saturatingAdd(shareBytes, up.Length)
		}
		if rem := up.Length - up.Offset; rem > 0 {
			totalRemaining = saturatingAdd(totalRemaining, rem)
		}
	}

	return shareBytes, totalRemaining, nil
}

func saturatingAdd(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	if b < 0 && a < math.MinInt64-b {
		return math.MinInt64
	}

	return a + b
}

func (s *Store) Get(id string) (Upload, error) {
	if !validID(id) {
		return Upload{}, ErrBadID
	}

	metaPath := filepath.Join(s.root, id+".json")
	data, err := os.ReadFile(metaPath)
	if err != nil {
		if os.IsNotExist(err) {
			return Upload{}, ErrNotFound
		}

		return Upload{}, err
	}

	var up Upload
	if err := json.Unmarshal(data, &up); err != nil {
		return Upload{}, err
	}

	return up, nil
}

// Append writes body starting at expectedOffset and returns the updated Upload.
func (s *Store) Append(id string, expectedOffset int64, body io.Reader) (Upload, error) {
	if !validID(id) {
		return Upload{}, ErrBadID
	}
	unlock := s.lock(id)
	defer unlock()

	up, err := s.Get(id)
	if err != nil {
		return Upload{}, err
	}
	if up.Offset != expectedOffset {
		return Upload{}, ErrOffsetMismatch
	}

	remaining := up.Length - up.Offset
	if remaining < 0 {
		return Upload{}, ErrTooLarge
	}

	binPath := filepath.Join(s.root, id+".bin")
	f, err := os.OpenFile(binPath, os.O_WRONLY, 0o600)
	if err != nil {
		return Upload{}, err
	}
	defer func() { _ = f.Close() }()

	if _, err := f.Seek(up.Offset, io.SeekStart); err != nil {
		return Upload{}, err
	}

	// Read at most remaining+1 bytes (capped by MaxChunkSize+1) so oversized chunks are rejected cleanly.
	limit := remaining
	if limit > MaxChunkSize {
		limit = MaxChunkSize
	}
	written, err := io.Copy(f, io.LimitReader(body, limit+1))
	if err != nil {
		return Upload{}, err
	}
	if written > remaining {
		_ = f.Truncate(up.Offset)

		return Upload{}, ErrTooLarge
	}
	if written > MaxChunkSize {
		_ = f.Truncate(up.Offset)

		return Upload{}, ErrTooLarge
	}

	up.Offset += written
	up.UpdatedAt = time.Now().UTC()
	if err := s.saveMeta(up); err != nil {
		return Upload{}, err
	}

	return up, nil
}

// Finalize atomically publishes a finished upload in folderRoot, suffixing if a file already exists.
func (s *Store) Finalize(up Upload, folderRoot string) (string, error) {
	return s.FinalizeWith(up, folderRoot, nil)
}

// FinalizeWith atomically publishes a finished upload in folderRoot and runs onCommit
// under the reservation lock before removing staging metadata.
func (s *Store) FinalizeWith(up Upload, folderRoot string, onCommit func() error) (string, error) {
	unlock := s.lock(up.ID)
	defer unlock()

	binPath := filepath.Join(s.root, up.ID+".bin")
	metaPath := filepath.Join(s.root, up.ID+".json")

	baseRel := up.Filename
	if up.Dir != "" {
		baseRel = up.Dir + "/" + up.Filename
	}

	// A folder upload names directories that may not exist yet. Check them again, since the
	// folder may have changed since the upload began, then make the missing ones. MkdirAll
	// is safe when several uploads make the same directory at once.
	if err := s.checkDir(folderRoot, up.Dir); err != nil {
		return "", err
	}
	dst, err := s.box.Resolve(folderRoot, baseRel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		if checkErr := s.checkDir(folderRoot, up.Dir); checkErr != nil {
			return "", checkErr
		}

		return "", err
	}
	if _, err := s.box.Resolve(folderRoot, baseRel); err != nil {
		return "", err
	}

	rel, err := func() (string, error) {
		s.reserveMu.Lock()
		defer s.reserveMu.Unlock()

		finalDst, err := storage.TakeName(dst, uploadSuffix, func(candidate string) error {
			return storage.MoveNoReplace(binPath, candidate)
		})
		if err != nil {
			return "", err
		}
		if onCommit != nil {
			if err := onCommit(); err != nil {
				// Back into staging, so the upload can be finished again.
				return "", errors.Join(err, os.Rename(finalDst, binPath))
			}
		}
		_ = os.Remove(metaPath)
		dst = finalDst

		return path.Join(path.Dir(baseRel), filepath.Base(finalDst)), nil
	}()
	if err != nil {
		return "", err
	}

	s.box.InvalidateSize(dst)

	return rel, nil
}

func (s *Store) Delete(id string) error {
	if !validID(id) {
		return ErrBadID
	}
	unlock := s.lock(id)
	defer unlock()

	s.reserveMu.Lock()
	defer s.reserveMu.Unlock()

	if _, err := s.Get(id); err != nil {
		return err
	}

	_ = os.Remove(filepath.Join(s.root, id+".bin"))
	_ = os.Remove(filepath.Join(s.root, id+".json"))

	return nil
}

// PurgeExpired removes unfinished uploads with no activity for maxAge,
// as well as orphaned .bin, .json, and .tmp files older than maxAge.
func (s *Store) PurgeExpired(now time.Time, maxAge time.Duration) (PurgeResult, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if maxAge <= 0 {
		maxAge = DefaultRetention
	}
	cutoff := now.Add(-maxAge)

	entries, err := os.ReadDir(s.root)
	if err != nil {
		if os.IsNotExist(err) {
			return PurgeResult{}, nil
		}
		return PurgeResult{}, err
	}

	uploadIDs := make(map[string]struct{})
	var strayFiles []string

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		switch {
		case strings.HasSuffix(name, ".json"):
			id := strings.TrimSuffix(name, ".json")
			if validID(id) {
				uploadIDs[id] = struct{}{}
			} else {
				strayFiles = append(strayFiles, name)
			}
		case strings.HasSuffix(name, ".bin"):
			id := strings.TrimSuffix(name, ".bin")
			if validID(id) {
				uploadIDs[id] = struct{}{}
			} else {
				strayFiles = append(strayFiles, name)
			}
		case strings.HasSuffix(name, ".json.tmp"):
			id := strings.TrimSuffix(name, ".json.tmp")
			if validID(id) {
				uploadIDs[id] = struct{}{}
			} else {
				strayFiles = append(strayFiles, name)
			}
		case strings.HasSuffix(name, ".tmp"):
			strayFiles = append(strayFiles, name)
		}
	}

	var res PurgeResult
	for id := range uploadIDs {
		if err := s.purgeUpload(id, cutoff, &res); err != nil {
			return res, err
		}
	}
	for _, name := range strayFiles {
		filePath := filepath.Join(s.root, name)
		info, err := os.Stat(filePath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return res, err
		}
		if info.ModTime().Before(cutoff) {
			if err := removeIfExists(filePath); err != nil {
				return res, err
			}
			res.Orphans++
		}
	}

	return res, nil
}

func (s *Store) purgeUpload(id string, cutoff time.Time, res *PurgeResult) error {
	unlock := s.lock(id)
	defer unlock()

	metaPath := filepath.Join(s.root, id+".json")
	binPath := filepath.Join(s.root, id+".bin")
	tmpPath := metaPath + ".tmp"

	metaInfo, metaErr := os.Stat(metaPath)
	if metaErr != nil && !os.IsNotExist(metaErr) {
		return metaErr
	}
	binInfo, binErr := os.Stat(binPath)
	if binErr != nil && !os.IsNotExist(binErr) {
		return binErr
	}
	tmpInfo, tmpErr := os.Stat(tmpPath)
	if tmpErr != nil && !os.IsNotExist(tmpErr) {
		return tmpErr
	}

	hasMeta := metaErr == nil
	hasBin := binErr == nil
	hasTmp := tmpErr == nil

	if hasMeta && hasBin {
		up, err := s.Get(id)
		if err == nil {
			lastActive := latestTime(up.CreatedAt, up.UpdatedAt, metaInfo.ModTime(), binInfo.ModTime())
			if !lastActive.Before(cutoff) {
				if hasTmp && tmpInfo.ModTime().Before(cutoff) {
					if err := removeIfExists(tmpPath); err != nil {
						return err
					}
					res.Orphans++
				}
				return nil
			}
			if err := func() error {
				s.reserveMu.Lock()
				defer s.reserveMu.Unlock()

				if err := removeIfExists(binPath); err != nil {
					return err
				}
				if err := removeIfExists(metaPath); err != nil {
					return err
				}
				if hasTmp && tmpInfo.ModTime().Before(cutoff) {
					if err := removeIfExists(tmpPath); err != nil {
						return err
					}
				}

				return nil
			}(); err != nil {
				return err
			}
			res.Uploads++
			return nil
		}
	}

	if hasMeta && metaInfo.ModTime().Before(cutoff) {
		if err := removeIfExists(metaPath); err != nil {
			return err
		}
		res.Orphans++
	}
	if hasBin && binInfo.ModTime().Before(cutoff) {
		if err := removeIfExists(binPath); err != nil {
			return err
		}
		res.Orphans++
	}
	if hasTmp && tmpInfo.ModTime().Before(cutoff) {
		if err := removeIfExists(tmpPath); err != nil {
			return err
		}
		res.Orphans++
	}

	return nil
}

func latestTime(times ...time.Time) time.Time {
	var latest time.Time
	for _, t := range times {
		if t.IsZero() {
			continue
		}
		if latest.IsZero() || t.After(latest) {
			latest = t
		}
	}
	return latest
}

func removeIfExists(filePath string) error {
	if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *Store) saveMeta(up Upload) error {
	data, err := json.Marshal(up)
	if err != nil {
		return err
	}

	metaPath := filepath.Join(s.root, up.ID+".json")
	tmpPath := metaPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return err
	}

	return os.Rename(tmpPath, metaPath)
}

func newID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}

	return hex.EncodeToString(buf), nil
}

func validID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, r := range id {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}

	return true
}

// uploadSuffix numbers the names beside a taken one: " (2)" to " (999)".
func uploadSuffix(i int) string {
	if i >= 1000 {
		return ""
	}

	return " (" + strconv.Itoa(i) + ")"
}

// checkFreeName refuses an upload that would find no name, before its bytes are sent.
// Finalizing settles the name, so other errors are left for it.
func (s *Store) checkFreeName(folderRoot, dir, filename string) error {
	target, err := s.box.Resolve(folderRoot, path.Join(dir, filename))
	if err != nil {
		return nil
	}
	_, err = storage.TakeName(target, uploadSuffix, func(candidate string) error {
		if _, err := os.Lstat(candidate); err != nil {
			return nil
		}

		return fs.ErrExist
	})

	return err
}

// Unfinished counts the uploads that haven't finished and the bytes they've
// received so far. It reads only the upload folder's own entries, never a
// folder of files.
func (s *Store) Unfinished() (count int, received int64, err error) {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, 0, nil
		}

		return 0, 0, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") || !validID(strings.TrimSuffix(name, ".json")) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.root, name))
		if err != nil {
			continue
		}
		var up Upload
		if err := json.Unmarshal(data, &up); err != nil {
			continue
		}
		count++
		received = saturatingAdd(received, max(up.Offset, 0))
	}

	return count, received, nil
}
