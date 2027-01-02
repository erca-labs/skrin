package realtime

import (
	"maps"
	"slices"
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
func (h *Hub) PublishFolderEntries(userIDs []int64, origin string, payload FolderEntriesPayload) {
	cleanUsers := dedupeUserIDs(userIDs)
	if len(cleanUsers) == 0 {
		return
	}

	key := folderCoalesceKey{folderID: payload.FolderID, origin: origin}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}

	now := time.Now()
	pending, exists := h.pendingFold[key]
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
		outUsers := pending.userIDs
		outPayload := pending.payload
		h.mu.Unlock()

		h.PublishToUsers(outUsers, Message{
			Type:    TypeFolderEntries,
			Origin:  origin,
			Payload: outPayload,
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
		h.flushFolderDelta(key, token)
	})
	h.mu.Unlock()
}

func (h *Hub) flushFolderDelta(key folderCoalesceKey, token uint64) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	pending, ok := h.pendingFold[key]
	if !ok || pending.seqToken != token {
		h.mu.Unlock()
		return
	}
	delete(h.pendingFold, key)
	outUsers := pending.userIDs
	outPayload := pending.payload
	h.mu.Unlock()

	h.PublishToUsers(outUsers, Message{
		Type:    TypeFolderEntries,
		Origin:  key.origin,
		Payload: outPayload,
	})
}

// PublishShareEntries coalesces rapid public-share entry deltas per (shareID, origin) before broadcasting.
func (h *Hub) PublishShareEntries(shareID int64, origin string, payload ShareEntriesPayload) {
	if shareID <= 0 {
		return
	}

	key := shareCoalesceKey{shareID: shareID, origin: origin}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}

	now := time.Now()
	pending, exists := h.pendingShr[key]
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
		outPayload := pending.payload
		h.mu.Unlock()

		h.PublishToShare(shareID, Message{
			Type:    TypeShareEntries,
			Origin:  origin,
			Payload: outPayload,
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
	h.mu.Unlock()
}

func (h *Hub) flushShareDelta(key shareCoalesceKey, token uint64) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	pending, ok := h.pendingShr[key]
	if !ok || pending.seqToken != token {
		h.mu.Unlock()
		return
	}
	delete(h.pendingShr, key)
	outPayload := pending.payload
	h.mu.Unlock()

	h.PublishToShare(key.shareID, Message{
		Type:    TypeShareEntries,
		Origin:  key.origin,
		Payload: outPayload,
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
	out.Renames = mergeRenames(base.Renames, next.Renames)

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
	out.Renames = mergeRenames(base.Renames, next.Renames)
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

func mergeRenames(base, next []RenameDelta) []RenameDelta {
	if len(base) == 0 {
		return slices.Clone(next)
	}
	if len(next) == 0 {
		return slices.Clone(base)
	}
	out := slices.Clone(base)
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
