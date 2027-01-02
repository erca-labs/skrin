package realtime

import (
	"maps"
	"slices"
	"strings"
	"time"

	"app/internal/storage"
)

type folderCoalesceKey struct {
	folderID int64
	origin   string
}

type pendingFolderDelta struct {
	userIDs  []int64
	payload  FolderEntriesPayload
	firstAt  time.Time
	timer    *time.Timer
	seqToken uint64
}

type shareCoalesceKey struct {
	shareID int64
	origin  string
}

type pendingShareDelta struct {
	payload  ShareEntriesPayload
	firstAt  time.Time
	timer    *time.Timer
	seqToken uint64
}

// PublishFolderEntries coalesces rapid entry deltas per (folderID, origin) before broadcasting.
// Any pending batch for the same folder from a different origin is flushed first so mutation
// order across origins is strictly preserved.
func (h *Hub) PublishFolderEntries(userIDs []int64, origin string, payload FolderEntriesPayload) {
	h.publishFolderEntries(userIDs, 0, false, 0, false, origin, payload)
}

// PublishFolderEntriesWithGen coalesces rapid entry deltas per (folderID, origin),
// dropping any user whose account or access to payload.FolderID was revoked after
// audienceGen was captured, and dropping the entire publication if a recovery resync
// advanced the hub's recoveryEpoch since recoveryEpoch was captured.
func (h *Hub) PublishFolderEntriesWithGen(userIDs []int64, audienceGen uint64, recoveryEpoch uint64, origin string, payload FolderEntriesPayload) {
	h.publishFolderEntries(userIDs, audienceGen, true, recoveryEpoch, true, origin, payload)
}

func (h *Hub) publishFolderEntries(userIDs []int64, audienceGen uint64, checkGen bool, recoveryEpoch uint64, checkEpoch bool, origin string, payload FolderEntriesPayload) {
	cleanUsers := dedupeUserIDs(userIDs)
	if len(cleanUsers) == 0 {
		return
	}

	key := folderCoalesceKey{folderID: payload.FolderID, origin: origin}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	if checkEpoch && h.recoveryEpoch != recoveryEpoch {
		return
	}

	if checkGen {
		cleanUsers = h.filterActiveUsersLocked(cleanUsers, payload.FolderID, audienceGen, false)
		if len(cleanUsers) == 0 {
			return
		}
	}

	// Preserve strict chronological ordering across different origins for the same folder.
	h.flushOtherFolderOriginsLocked(payload.FolderID, origin)

	now := time.Now()
	pending, exists := h.pendingFold[key]
	if exists && hasConflictingRename(pending.payload.Renames, payload.Renames) {
		if pending.timer != nil {
			pending.timer.Stop()
		}
		delete(h.pendingFold, key)
		h.publishToUsersLocked(pending.userIDs, Message{
			Type:    TypeFolderEntries,
			Origin:  origin,
			Payload: pending.payload,
		}, payload.FolderID, 0, false, false)
		exists = false
	}
	if !exists {
		pending = &pendingFolderDelta{
			userIDs: cleanUsers,
			payload: cloneFolderEntriesPayload(payload),
			firstAt: now,
		}
		h.pendingFold[key] = pending
	} else {
		pending.userIDs = dedupeUserIDs(append(pending.userIDs, cleanUsers...))
		pending.payload = mergeFolderEntries(pending.payload, payload)
	}

	delay := h.debounceWindow
	elapsed := now.Sub(pending.firstAt)
	if elapsed >= h.maxCoalesceWait {
		if pending.timer != nil {
			pending.timer.Stop()
		}
		delete(h.pendingFold, key)
		h.publishToUsersLocked(pending.userIDs, Message{
			Type:    TypeFolderEntries,
			Origin:  origin,
			Payload: pending.payload,
		}, payload.FolderID, 0, false, false)
		return
	}
	if remaining := h.maxCoalesceWait - elapsed; remaining < delay {
		delay = remaining
	}

	if pending.timer != nil {
		pending.timer.Stop()
	}
	pending.seqToken++
	token := pending.seqToken
	pending.timer = time.AfterFunc(delay, func() {
		h.flushFolderDelta(key, token)
	})
}

func (h *Hub) flushOtherFolderOriginsLocked(folderID int64, keepOrigin string) {
	type item struct {
		key     folderCoalesceKey
		pending *pendingFolderDelta
	}
	var toFlush []item
	for k, p := range h.pendingFold {
		if k.folderID == folderID && k.origin != keepOrigin {
			toFlush = append(toFlush, item{key: k, pending: p})
		}
	}
	slices.SortFunc(toFlush, func(a, b item) int {
		return a.pending.firstAt.Compare(b.pending.firstAt)
	})
	for _, it := range toFlush {
		if it.pending.timer != nil {
			it.pending.timer.Stop()
		}
		delete(h.pendingFold, it.key)
		h.publishToUsersLocked(it.pending.userIDs, Message{
			Type:    TypeFolderEntries,
			Origin:  it.key.origin,
			Payload: it.pending.payload,
		}, folderID, 0, false, false)
	}
}

func (h *Hub) flushFolderDelta(key folderCoalesceKey, token uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	pending, ok := h.pendingFold[key]
	if !ok || pending.seqToken != token {
		return
	}
	delete(h.pendingFold, key)
	h.publishToUsersLocked(pending.userIDs, Message{
		Type:    TypeFolderEntries,
		Origin:  key.origin,
		Payload: pending.payload,
	}, key.folderID, 0, false, false)
}

// PublishShareEntries coalesces rapid public-share entry deltas per (shareID, origin) before broadcasting.
func (h *Hub) PublishShareEntries(shareID int64, origin string, payload ShareEntriesPayload) {
	if shareID <= 0 {
		return
	}

	key := shareCoalesceKey{shareID: shareID, origin: origin}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}

	h.flushOtherShareOriginsLocked(shareID, origin)

	now := time.Now()
	pending, exists := h.pendingShr[key]
	if exists && hasConflictingRename(pending.payload.Renames, payload.Renames) {
		if pending.timer != nil {
			pending.timer.Stop()
		}
		delete(h.pendingShr, key)
		h.publishToShareLocked(shareID, Message{
			Type:    TypeShareEntries,
			Origin:  origin,
			Payload: pending.payload,
		})
		exists = false
	}
	if !exists {
		pending = &pendingShareDelta{
			payload: cloneShareEntriesPayload(payload),
			firstAt: now,
		}
		h.pendingShr[key] = pending
	} else {
		pending.payload = mergeShareEntries(pending.payload, payload)
	}

	delay := h.debounceWindow
	elapsed := now.Sub(pending.firstAt)
	if elapsed >= h.maxCoalesceWait {
		if pending.timer != nil {
			pending.timer.Stop()
		}
		delete(h.pendingShr, key)
		h.publishToShareLocked(shareID, Message{
			Type:    TypeShareEntries,
			Origin:  origin,
			Payload: pending.payload,
		})
		return
	}
	if remaining := h.maxCoalesceWait - elapsed; remaining < delay {
		delay = remaining
	}

	if pending.timer != nil {
		pending.timer.Stop()
	}
	pending.seqToken++
	token := pending.seqToken
	pending.timer = time.AfterFunc(delay, func() {
		h.flushShareDelta(key, token)
	})
}

func (h *Hub) flushOtherShareOriginsLocked(shareID int64, keepOrigin string) {
	type item struct {
		key     shareCoalesceKey
		pending *pendingShareDelta
	}
	var toFlush []item
	for k, p := range h.pendingShr {
		if k.shareID == shareID && k.origin != keepOrigin {
			toFlush = append(toFlush, item{key: k, pending: p})
		}
	}
	slices.SortFunc(toFlush, func(a, b item) int {
		return a.pending.firstAt.Compare(b.pending.firstAt)
	})
	for _, it := range toFlush {
		if it.pending.timer != nil {
			it.pending.timer.Stop()
		}
		delete(h.pendingShr, it.key)
		h.publishToShareLocked(shareID, Message{
			Type:    TypeShareEntries,
			Origin:  it.key.origin,
			Payload: it.pending.payload,
		})
	}
}

func (h *Hub) flushShareDelta(key shareCoalesceKey, token uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	pending, ok := h.pendingShr[key]
	if !ok || pending.seqToken != token {
		return
	}
	delete(h.pendingShr, key)
	h.publishToShareLocked(key.shareID, Message{
		Type:    TypeShareEntries,
		Origin:  key.origin,
		Payload: pending.payload,
	})
}

func cloneFolderEntriesPayload(p FolderEntriesPayload) FolderEntriesPayload {
	out := p
	out.Upserts = slices.Clone(p.Upserts)
	out.Removed = slices.Clone(p.Removed)
	out.Renames = slices.Clone(p.Renames)
	if p.FolderBytes != nil {
		v := *p.FolderBytes
		out.FolderBytes = &v
	}
	if p.DirSizes != nil {
		out.DirSizes = maps.Clone(p.DirSizes)
	}
	if p.ConflictsCount != nil {
		v := *p.ConflictsCount
		out.ConflictsCount = &v
	}
	if p.Summary != nil {
		s := *p.Summary
		out.Summary = &s
	}
	return out
}

func mergeFolderEntries(base, next FolderEntriesPayload) FolderEntriesPayload {
	out := base
	if next.FolderName != "" {
		out.FolderName = next.FolderName
	}

	out.Upserts, out.Removed = mergeEntriesAndRemovals(base.Upserts, base.Removed, next.Upserts, next.Removed)
	out.Renames = mergeRenames(base.Renames, next.Renames, next.Removed)

	if next.FolderBytes != nil {
		v := *next.FolderBytes
		out.FolderBytes = &v
	}
	if len(next.DirSizes) > 0 {
		if out.DirSizes == nil {
			out.DirSizes = make(map[string]int64, len(next.DirSizes))
		}
		maps.Copy(out.DirSizes, next.DirSizes)
	}
	if next.ConflictsCount != nil {
		v := *next.ConflictsCount
		out.ConflictsCount = &v
	}
	out.Summary = mergeSummary(base.Summary, next.Summary)

	return out
}

func cloneShareEntriesPayload(p ShareEntriesPayload) ShareEntriesPayload {
	out := p
	out.Upserts = slices.Clone(p.Upserts)
	out.Removed = slices.Clone(p.Removed)
	out.Renames = slices.Clone(p.Renames)
	if p.Size != nil {
		v := *p.Size
		out.Size = &v
	}
	if p.Summary != nil {
		s := *p.Summary
		out.Summary = &s
	}
	return out
}

func mergeShareEntries(base, next ShareEntriesPayload) ShareEntriesPayload {
	out := base
	if next.Kind != "" {
		out.Kind = next.Kind
	}
	if next.Size != nil {
		v := *next.Size
		out.Size = &v
	}
	out.Upserts, out.Removed = mergeEntriesAndRemovals(base.Upserts, base.Removed, next.Upserts, next.Removed)
	out.Renames = mergeRenames(base.Renames, next.Renames, next.Removed)
	out.Summary = mergeSummary(base.Summary, next.Summary)
	return out
}

func mergeEntriesAndRemovals(baseUpserts []storage.Entry, baseRemoved []string, nextUpserts []storage.Entry, nextRemoved []string) ([]storage.Entry, []string) {
	upsertByPath := make(map[string]storage.Entry, len(baseUpserts)+len(nextUpserts))
	upsertOrder := make([]string, 0, len(baseUpserts)+len(nextUpserts))
	removedSet := make(map[string]struct{}, len(baseRemoved)+len(nextRemoved))

	for _, e := range baseUpserts {
		if _, exists := upsertByPath[e.Path]; !exists {
			upsertOrder = append(upsertOrder, e.Path)
		}
		upsertByPath[e.Path] = e
	}
	for _, p := range baseRemoved {
		removedSet[p] = struct{}{}
	}

	for _, p := range nextRemoved {
		delete(upsertByPath, p)
		removedSet[p] = struct{}{}
	}
	for _, e := range nextUpserts {
		delete(removedSet, e.Path)
		if _, exists := upsertByPath[e.Path]; !exists {
			upsertOrder = append(upsertOrder, e.Path)
		}
		upsertByPath[e.Path] = e
	}

	upserts := make([]storage.Entry, 0, len(upsertByPath))
	for _, p := range upsertOrder {
		if e, ok := upsertByPath[p]; ok {
			upserts = append(upserts, e)
		}
	}

	removed := make([]string, 0, len(removedSet))
	for p := range removedSet {
		removed = append(removed, p)
	}
	slices.Sort(removed)

	return upserts, removed
}

func isAncestorOrDescendantPath(a, b string) bool {
	if a == "" || b == "" || a == b {
		return false
	}
	return strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// hasConflictingRename reports whether merging next renames onto base renames
// would collapse chained, swapped, or nested path renames (e.g. A->B then B->C,
// A->tmp then B->A then tmp->B, or A->B then B/x->D/x). Flushing before queuing
// preserves exact sequential delivery for viewers who opened any intermediate path.
func hasConflictingRename(base, next []RenameDelta) bool {
	if len(base) == 0 || len(next) == 0 {
		return false
	}
	for _, b := range base {
		for _, n := range next {
			if b.To == n.From || b.From == n.To || b.From == n.From || b.To == n.To {
				return true
			}
			if isAncestorOrDescendantPath(b.To, n.From) ||
				isAncestorOrDescendantPath(b.From, n.From) ||
				isAncestorOrDescendantPath(b.To, n.To) {
				return true
			}
		}
	}
	return false
}

func mergeRenames(base, next []RenameDelta, nextRemoved []string) []RenameDelta {
	out := make([]RenameDelta, 0, len(base)+len(next))
	nextFromSet := make(map[string]struct{}, len(next))
	for _, r := range next {
		nextFromSet[r.From] = struct{}{}
	}
	removedSet := make(map[string]struct{}, len(nextRemoved))
	for _, p := range nextRemoved {
		removedSet[p] = struct{}{}
	}

	// Retain prior renames unless their destination was subsequently deleted
	// (without being chained into a further rename in next).
	for _, r := range base {
		if _, deleted := removedSet[r.To]; deleted {
			if _, chained := nextFromSet[r.To]; !chained {
				continue
			}
		}
		out = append(out, r)
	}

	for _, r := range next {
		chained := false
		for i := range out {
			if out[i].To == r.From {
				out[i].To = r.To
				chained = true
				break
			}
		}
		if !chained {
			out = append(out, r)
		}
	}
	return out
}

func mergeSummary(base, next *ChangeSummary) *ChangeSummary {
	if base == nil && next == nil {
		return nil
	}
	if base == nil {
		s := *next
		return &s
	}
	if next == nil {
		s := *base
		return &s
	}

	count := max(1, base.Count) + max(1, next.Count)
	action := base.Action
	if action != next.Action {
		action = "changed"
	}
	return &ChangeSummary{
		Action: action,
		Count:  count,
	}
}
