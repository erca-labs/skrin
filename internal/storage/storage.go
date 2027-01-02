// Package storage manages plain folder paths on disk with strict containment
// checks against path traversal, symlink escapes, and macOS NFD/NFC mismatches.
package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"

	"app/internal/pictures"
)

var (
	// ErrInvalidPath is returned when a relative path escapes its box root or contains unsafe bytes.
	ErrInvalidPath = errors.New("invalid path")
	// ErrDirExists is returned when the directory for a new folder is already there.
	ErrDirExists = errors.New("the directory for a new folder already exists")
)

// Box roots plain user and shared folders under a single directory on disk.
// StateRoot holds local-only state (such as thumbnail cache) and defaults to root.
type Box struct {
	root      string
	stateRoot string
	statsMu   sync.Mutex
	stats     map[string]*folderTree
	statsTTL  time.Duration
	pictures  *pictures.Maker
}

// New returns a Box rooted at the absolute form of dir.
func New(dir string) (*Box, error) {
	return NewWithState(dir, "")
}

// NewWithState returns a Box with files under dir and local-only state under stateDir.
// When stateDir is blank, state defaults to dir.
func NewWithState(dir, stateDir string) (*Box, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("storage root directory is required")
	}

	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}

	absState := abs
	if strings.TrimSpace(stateDir) != "" {
		absState, err = filepath.Abs(stateDir)
		if err != nil {
			return nil, err
		}
	}

	return &Box{
		root:      abs,
		stateRoot: absState,
		stats:     make(map[string]*folderTree),
		statsTTL:  defaultStatsTTL,
		pictures:  pictures.New(filepath.Join(absState, thumbsDirName), pictures.Options{}),
	}, nil
}

// FromEnv builds a Box from SKRIN_DATA_DIR (defaulting to "data") and optional SKRIN_STATE_DIR.
func FromEnv() (*Box, error) {
	dir := os.Getenv("SKRIN_DATA_DIR")
	if strings.TrimSpace(dir) == "" {
		dir = "data"
	}

	return NewWithState(dir, os.Getenv("SKRIN_STATE_DIR"))
}

func (b *Box) Root() string {
	return b.root
}

func (b *Box) StateRoot() string {
	if b.stateRoot == "" {
		return b.root
	}
	return b.stateRoot
}

// UsedIDs holds the account and folder IDs that directories on disk are named after.
type UsedIDs struct {
	Users   map[int64]bool
	Folders map[int64]bool
}

// UsedIDs reads which IDs have a directory in users/ and shared/. The database
// can be older than the files, after a restore, and then it would hand out the
// IDs of accounts and folders it no longer knows.
func (b *Box) UsedIDs() (UsedIDs, error) {
	used := UsedIDs{Users: map[int64]bool{}, Folders: map[int64]bool{}}
	add := func(ids map[int64]bool, text string) {
		if id, err := strconv.ParseInt(text, 10, 64); err == nil {
			ids[id] = true
		}
	}

	personal, err := b.dirNames("users")
	if err != nil {
		return UsedIDs{}, err
	}
	for _, name := range personal {
		user, folder, extra := strings.Cut(name, "-")
		add(used.Users, user)
		if extra {
			add(used.Folders, folder)
		}
	}
	shared, err := b.dirNames("shared")
	if err != nil {
		return UsedIDs{}, err
	}
	for _, name := range shared {
		add(used.Folders, name)
	}

	return used, nil
}

func (b *Box) dirNames(rel string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(b.root, rel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}

	return names, nil
}

// CreatePersonalDir creates users/<userID> under the box root and returns its relative disk path.
func (b *Box) CreatePersonalDir(userID int64) (string, error) {
	rel := filepath.Join("users", fmt.Sprintf("%d", userID))
	if err := b.createDir(rel); err != nil {
		return "", err
	}

	return filepath.ToSlash(rel), nil
}

// CreatePersonalFolderDir creates users/<userID>-<folderID> for an extra private folder.
func (b *Box) CreatePersonalFolderDir(userID, folderID int64) (string, error) {
	rel := filepath.Join("users", fmt.Sprintf("%d-%d", userID, folderID))
	if err := b.createDir(rel); err != nil {
		return "", err
	}

	return filepath.ToSlash(rel), nil
}

// CreateSharedDir creates shared/<folderID> under the box root and returns its relative disk path.
func (b *Box) CreateSharedDir(folderID int64) (string, error) {
	rel := filepath.Join("shared", fmt.Sprintf("%d", folderID))
	if err := b.createDir(rel); err != nil {
		return "", err
	}

	return filepath.ToSlash(rel), nil
}

// createDir makes a directory that wasn't there, so a new folder never opens
// with files someone left behind.
func (b *Box) createDir(rel string) error {
	target, err := b.Resolve(b.root, rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return err
	}
	err = os.Mkdir(target, 0o750)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%w: %s", ErrDirExists, filepath.ToSlash(rel))
	}

	return err
}

// Resolve joins base and relPath safely, normalizing macOS NFD names to NFC and
// refusing absolute paths, null bytes, traversal (".."), and symlink escapes.
func (b *Box) Resolve(base, relPath string) (string, error) {
	if strings.ContainsRune(relPath, '\x00') {
		return "", ErrInvalidPath
	}

	normalized := norm.NFC.String(strings.ReplaceAll(relPath, "\\", "/"))
	if strings.HasPrefix(normalized, "/") || filepath.IsAbs(normalized) {
		return "", ErrInvalidPath
	}

	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	absBase = filepath.Clean(absBase)

	cleanRel := filepath.Clean(filepath.FromSlash(normalized))
	if cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}

	var target string
	if cleanRel == "." {
		target = absBase
	} else {
		target = filepath.Join(absBase, cleanRel)
	}

	if !isWithin(absBase, target) {
		return "", ErrInvalidPath
	}

	realBase := absBase
	if resolved, err := filepath.EvalSymlinks(absBase); err == nil {
		realBase = resolved
	}

	if err := checkSymlinkEscape(realBase, absBase, target); err != nil {
		return "", err
	}

	return target, nil
}

// IsHidden reports whether a filename is an internal Syncthing or macOS artifact
// that must stay hidden from normal file browsing. The macOS names match the
// Mac agent's default .stignore (defaultMacIgnorePatterns in cmd/agent/syncthing.go)
// and the browser's upload filter (isSystemFile in resources/js/lib/uploader.ts).
func IsHidden(name string) bool {
	base := norm.NFC.String(name)
	switch base {
	case ".stversions", ".stfolder", ".stignore",
		".DS_Store", ".localized", ".Spotlight-V100", ".Trashes":
		return true
	}
	// AppleDouble files ("._photo.jpg") carry macOS metadata for the file beside them.
	if strings.HasPrefix(base, "._") {
		return true
	}

	return isHalfCopied(base) || strings.Contains(base, conflictMarker)
}

// isHalfCopied reports whether Syncthing is still writing a file, which it does
// under this name until all of it has arrived. It can be a conflict copy too.
func isHalfCopied(name string) bool {
	return strings.HasPrefix(name, ".syncthing.") && strings.HasSuffix(name, ".tmp")
}

// HasHiddenPart reports whether any segment of a slash-separated relative path
// is hidden or internal, so files inside ".Trashes/501/" stay out of reach too.
func HasHiddenPart(rel string) bool {
	for _, part := range strings.Split(strings.ReplaceAll(rel, "\\", "/"), "/") {
		if part != "" && (IsHidden(part) || part == trashDirName || part == thumbsDirName) {
			return true
		}
	}

	return false
}

func isWithin(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}

	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// Walk up to the nearest existing ancestor and verify its resolved path stays inside realBase.
func checkSymlinkEscape(realBase, absBase, target string) error {
	probe := target
	for {
		resolved, err := filepath.EvalSymlinks(probe)
		if err == nil {
			if !isWithin(realBase, resolved) {
				return ErrInvalidPath
			}

			return nil
		}
		if !os.IsNotExist(err) {
			return err
		}

		parent := filepath.Dir(probe)
		if parent == probe || !isWithin(absBase, parent) {
			return nil
		}
		probe = parent
	}
}
