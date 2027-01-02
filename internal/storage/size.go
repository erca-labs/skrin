package storage

import (
	"context"
	"hash/maphash"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"
)

// defaultStatsTTL is how old a folder's stats may get before a read refreshes them.
const defaultStatsTTL = time.Minute

// DiskUsage reports available and total bytes on the filesystem backing the box root.
type DiskUsage struct {
	FreeBytes  int64
	TotalBytes int64
}

// FolderStats is what one walk of a folder counted: the size of its visible
// files and its unresolved conflict copies.
type FolderStats struct {
	dirs map[string]dirStats
}

// dirStats counts the files directly in one directory, not in its subdirectories.
type dirStats struct {
	bytes     int64
	conflicts int
	marks     []uint64 // one for each file that isn't empty, to find moved files with
}

var markSeed = maphash.MakeSeed()

// fileMark is a short form of a file's size and modification time, which a file keeps when it's moved.
func fileMark(size int64, modified time.Time) uint64 {
	return maphash.Comparable(markSeed, [2]int64{size, modified.UnixNano()})
}

// Bytes returns the size of every visible file in the folder.
func (s FolderStats) Bytes() int64 {
	total, _ := s.Sizes("")

	return total
}

// Conflicts returns the number of conflict copies in the folder.
func (s FolderStats) Conflicts() int {
	count := 0
	for _, dir := range s.dirs {
		count += dir.conflicts
	}

	return count
}

// Sizes returns the recursive size of the directory at rel, and of each
// directory directly in it, keyed by path relative to the folder.
func (s FolderStats) Sizes(rel string) (int64, map[string]int64) {
	prefix := ""
	if rel = CleanRel(rel); rel != "" {
		prefix = rel + "/"
	}

	var total int64
	children := map[string]int64{}
	for dir, stats := range s.dirs {
		if dir == rel {
			total += stats.bytes
			continue
		}
		below, ok := strings.CutPrefix(dir, prefix)
		if !ok {
			continue
		}
		total += stats.bytes
		child, _, _ := strings.Cut(below, "/")
		children[prefix+child] += stats.bytes
	}

	return total, children
}

// folderTree is the last known stats of one folder. Walking a folder on a
// network disk is slow, so the tree is walked once, patched when Skrin changes
// a path, and walked again in the background once it's older than the TTL.
type folderTree struct {
	root string

	mu        sync.Mutex
	dirs      map[string]dirStats // nil until the first walk; replaced, never modified
	scannedAt time.Time
	sequence  int64    // the caller's sequence at the last walk, or 0
	changed   []string // paths to read again before the next use
	scan      *folderScan
}

type folderScan struct {
	done     chan struct{}
	err      error
	sequence int64
	changed  []string // paths that changed while the walk ran
}

// SetStatsTTL configures how old folder stats may get before a read refreshes them.
func (b *Box) SetStatsTTL(ttl time.Duration) {
	b.statsMu.Lock()
	b.statsTTL = ttl
	b.statsMu.Unlock()
}

// HasStats reports whether every folder root has been counted, so that Stats
// answers without walking one.
func (b *Box) HasStats(roots ...string) bool {
	for _, root := range roots {
		tree, _ := b.tree(root)
		tree.mu.Lock()
		counted := tree.dirs != nil
		tree.mu.Unlock()
		if !counted {
			return false
		}
	}

	return true
}

// Stats returns the last known stats of the folder at root, and refreshes them
// in the background when they're old. Only a folder's first read waits for a walk.
func (b *Box) Stats(ctx context.Context, root string) (FolderStats, error) {
	return b.count(ctx, root, 0, func(*folderTree) bool { return true })
}

// StatsAt is Stats for something that keeps asking, such as an open page. It
// refreshes old stats only when sequence, a number that changes whenever the
// folder's files do, isn't the one they were counted at. So a page left open
// doesn't walk a folder where nothing happens. Zero means the sequence is
// unknown, and refreshes nothing.
func (b *Box) StatsAt(ctx context.Context, root string, sequence int64) (FolderStats, error) {
	return b.count(ctx, root, sequence, func(tree *folderTree) bool {
		return sequence != 0 && sequence != tree.sequence
	})
}

func (b *Box) count(ctx context.Context, root string, sequence int64, stale func(*folderTree) bool) (FolderStats, error) {
	tree, ttl := b.tree(root)

	tree.mu.Lock()
	if tree.dirs != nil {
		defer tree.mu.Unlock()
		tree.patch()
		if time.Since(tree.scannedAt) >= ttl && stale(tree) {
			tree.startScan(sequence)
		}

		return FolderStats{dirs: tree.dirs}, nil
	}
	scan := tree.startScan(sequence)
	tree.mu.Unlock()

	select {
	case <-scan.done:
	case <-ctx.Done():
		return FolderStats{}, ctx.Err()
	}
	if scan.err != nil {
		return FolderStats{}, scan.err
	}

	tree.mu.Lock()
	defer tree.mu.Unlock()
	tree.patch()

	return FolderStats{dirs: tree.dirs}, nil
}

// StatsAll returns the stats of several folder roots, walking new ones at the
// same time. It leaves out folders it can't read.
func (b *Box) StatsAll(ctx context.Context, roots []string) map[string]FolderStats {
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		all = make(map[string]FolderStats, len(roots))
	)
	for _, root := range roots {
		wg.Go(func() {
			stats, err := b.Stats(ctx, root)
			if err != nil {
				return
			}
			mu.Lock()
			all[root] = stats
			mu.Unlock()
		})
	}
	wg.Wait()

	return all
}

// InvalidateAllStats clears every cached folder size tree so subsequent reads
// immediately walk fresh totals instead of returning stale TTL-cached stats.
func (b *Box) InvalidateAllStats() {
	b.statsMu.Lock()
	clear(b.stats)
	b.statsMu.Unlock()
}

// InvalidateSize records that the given absolute paths changed, so the next
// read of their folder's stats counts them again.
func (b *Box) InvalidateSize(paths ...string) {
	b.statsMu.Lock()
	defer b.statsMu.Unlock()

	for _, raw := range paths {
		if raw == "" {
			continue
		}
		target := filepath.Clean(raw)
		for root, tree := range b.stats {
			if isWithin(target, root) {
				delete(b.stats, root)
				continue
			}
			if !isWithin(root, target) {
				continue
			}
			rel, err := filepath.Rel(root, target)
			if err != nil {
				continue
			}
			tree.markChanged(norm.NFC.String(filepath.ToSlash(rel)))
		}
	}
}

func (b *Box) tree(root string) (*folderTree, time.Duration) {
	root = filepath.Clean(root)

	b.statsMu.Lock()
	defer b.statsMu.Unlock()
	tree, ok := b.stats[root]
	if !ok {
		tree = &folderTree{root: root}
		b.stats[root] = tree
	}

	return tree, b.statsTTL
}

func (t *folderTree) markChanged(rel string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.dirs != nil {
		t.changed = append(t.changed, rel)
	}
	if t.scan != nil {
		t.scan.changed = append(t.scan.changed, rel)
	}
}

// startScan walks the folder in the background, or returns the walk already
// running. The sequence must be read before the walk starts, so that a change
// during it isn't missed. The caller holds t.mu.
func (t *folderTree) startScan(sequence int64) *folderScan {
	if t.scan != nil {
		return t.scan
	}

	scan := &folderScan{done: make(chan struct{}), sequence: sequence}
	t.scan = scan
	go func() {
		defer close(scan.done)
		dirs := map[string]dirStats{}
		err := scanDir(t.root, "", dirs)

		t.mu.Lock()
		defer t.mu.Unlock()
		t.scan = nil
		if err != nil {
			scan.err = err
			return
		}
		t.dirs = dirs
		t.scannedAt = time.Now()
		t.sequence = scan.sequence
		t.changed = scan.changed
	}()

	return scan
}

// patch counts the changed paths again. The caller holds t.mu.
func (t *folderTree) patch() {
	if len(t.changed) == 0 {
		return
	}

	dirs := maps.Clone(t.dirs)
	slices.Sort(t.changed)
	for _, rel := range slices.Compact(t.changed) {
		// Count from the closest directory that was already known, since an
		// upload or restore may create several levels at once.
		parent := parentDir(rel)
		for parent != "" {
			if _, known := dirs[parent]; known {
				break
			}
			rel, parent = parent, parentDir(parent)
		}

		maps.DeleteFunc(dirs, func(dir string, _ dirStats) bool {
			return dir == rel || strings.HasPrefix(dir, rel+"/")
		})
		if !skipsDir(path.Base(rel)) {
			// A path that's gone or that's a file has nothing below it.
			_ = scanDir(t.path(rel), rel, dirs)
		}
		if _, stats, err := readDir(t.path(parent)); err == nil {
			dirs[parent] = stats
		}
	}
	t.dirs = dirs
	t.changed = nil
}

func (t *folderTree) path(rel string) string {
	return filepath.Join(t.root, filepath.FromSlash(rel))
}

func parentDir(rel string) string {
	if dir := path.Dir(rel); dir != "." {
		return dir
	}

	return ""
}

// scanDir adds the stats of the directory at full, and every directory below
// it, to dirs under rel. Subdirectories it can't read are left out.
func scanDir(full, rel string, dirs map[string]dirStats) error {
	subdirs, stats, err := readDir(full)
	if err != nil {
		return err
	}
	dirs[rel] = stats
	for _, name := range subdirs {
		// Listings use NFC names, but the name on disk may be a Mac's NFD.
		_ = scanDir(filepath.Join(full, name), path.Join(rel, norm.NFC.String(name)), dirs)
	}

	return nil
}

// readDir counts the files directly in one directory and names its visible
// subdirectories. Hidden metadata, Trash, thumbnails, and symlinks don't count.
func readDir(full string) (subdirs []string, stats dirStats, err error) {
	entries, err := os.ReadDir(full)
	if err != nil {
		return nil, dirStats{}, err
	}

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			if !skipsDir(name) {
				subdirs = append(subdirs, name)
			}
			continue
		}
		if !entry.Type().IsRegular() || isHalfCopied(name) {
			continue
		}
		if strings.Contains(name, conflictMarker) {
			stats.conflicts++
			continue
		}
		if IsHidden(name) {
			continue
		}
		if info, err := entry.Info(); err == nil {
			stats.bytes += info.Size()
			if info.Size() > 0 {
				stats.marks = append(stats.marks, fileMark(info.Size(), info.ModTime()))
			}
		}
	}

	return subdirs, stats, nil
}

func skipsDir(name string) bool {
	return IsHidden(name) || name == trashDirName || name == thumbsDirName
}
