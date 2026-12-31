// Package storage manages plain folder paths on disk with strict containment
// checks against path traversal, symlink escapes, and macOS NFD/NFC mismatches.
package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"

	"app/internal/pictures"
)

var (
	// ErrInvalidPath is returned when a relative path escapes its box root or contains unsafe bytes.
	ErrInvalidPath = errors.New("invalid path")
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

// EnsurePersonalDir creates users/<userID> under the box root and returns its relative disk path.
func (b *Box) EnsurePersonalDir(userID int64) (string, error) {
	rel := filepath.Join("users", fmt.Sprintf("%d", userID))
	if err := b.ensureDir(rel); err != nil {
		return "", err
	}

	return filepath.ToSlash(rel), nil
}

// EnsurePersonalFolderDir creates users/<userID>-<folderID> for an extra private folder.
func (b *Box) EnsurePersonalFolderDir(userID, folderID int64) (string, error) {
	rel := filepath.Join("users", fmt.Sprintf("%d-%d", userID, folderID))
	if err := b.ensureDir(rel); err != nil {
		return "", err
	}

	return filepath.ToSlash(rel), nil
}

// EnsureSharedDir creates shared/<folderID> under the box root and returns its relative disk path.
func (b *Box) EnsureSharedDir(folderID int64) (string, error) {
	rel := filepath.Join("shared", fmt.Sprintf("%d", folderID))
	if err := b.ensureDir(rel); err != nil {
		return "", err
	}

	return filepath.ToSlash(rel), nil
}

func (b *Box) ensureDir(rel string) error {
	target, err := b.Resolve(b.root, rel)
	if err != nil {
		return err
	}

	return os.MkdirAll(target, 0o750)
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

	return strings.Contains(base, conflictMarker)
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
