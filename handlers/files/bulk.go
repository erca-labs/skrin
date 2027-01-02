package files

import (
	"errors"
	"log/slog"
	"os"
	"path"
	"strconv"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/internal/realtime"
	"app/internal/storage"
	"app/models"
	"app/services"
)

// maxPaths is how many items one move or trash request may name. It stays
// well under the 1,000 fields a request may hold.
const maxPaths = 500

// pathRules asks for one path, or for a list of up to maxPaths. An empty list
// is refused, so a request always names something.
func pathRules(single *string, several *[]string) []validation.FieldRules {
	return []validation.FieldRules{
		rule.Field(single, rule.When(*several == nil, rule.Required)),
		rule.Field(several,
			rule.When(*several != nil && *single == "", rule.Required.Message("Choose at least one item.")),
			rule.Max(maxPaths).Message("Choose up to 500 items at a time."),
		),
	}
}

// failure names an item that a bulk action left alone, and why.
type failure struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// bulkResult is flashed to the folder page after a bulk action.
type bulkResult struct {
	Action  string    `json:"action"` // "move" or "trash"
	Message string    `json:"message"`
	Done    int       `json:"done"`
	Failed  []failure `json:"failed"`
}

const (
	reasonNotAllowed = "That location is not allowed."
	reasonGone       = "It is no longer here. It may have been moved or deleted already."
	reasonTaken      = "Something with that name is already there."
	reasonIntoItself = "A folder can't be moved into itself."
	reasonServer     = "Something went wrong on the server. Try again."
)

// selection cleans the requested paths, drops duplicates and anything inside
// another selected folder (it goes along with that folder), and refuses empty
// and hidden paths.
func selection(paths []string) ([]string, []failure) {
	var picked []string
	var failed []failure
	seen := make(map[string]bool, len(paths))
	for _, p := range paths {
		cleaned := storage.CleanRel(p)
		if seen[cleaned] {
			continue
		}
		seen[cleaned] = true
		if cleaned == "" || storage.HasHiddenPart(cleaned) {
			failed = append(failed, failure{Path: p, Name: displayName(p), Reason: reasonNotAllowed})

			continue
		}
		picked = append(picked, cleaned)
	}

	kept := picked[:0]
	for _, p := range picked {
		if !insideAny(p, picked) {
			kept = append(kept, p)
		}
	}

	return kept, failed
}

func insideAny(p string, dirs []string) bool {
	for _, d := range dirs {
		if strings.HasPrefix(p, d+"/") {
			return true
		}
	}

	return false
}

func displayName(p string) string {
	name := path.Base(strings.ReplaceAll(p, "\\", "/"))
	if name == "." || name == "/" || name == "" {
		return p
	}

	return name
}

func reasonFor(r *web.Request, err error) string {
	switch {
	case errors.Is(err, storage.ErrInvalidPath), errors.Is(err, storage.ErrInvalidName):
		return reasonNotAllowed
	case errors.Is(err, storage.ErrAlreadyExists):
		return reasonTaken
	case os.IsNotExist(err), errors.Is(err, os.ErrNotExist):
		return reasonGone
	default:
		slog.WarnContext(r, "bulk file action failed", "error", err)

		return reasonServer
	}
}

func moveSeveral(r *web.Request, access accounts.AccessibleFolder, root string, paths []string, targetDir string) *web.Response {
	box := services.From(r).Box
	target := storage.CleanRel(targetDir)
	if storage.HasHiddenPart(target) {
		return web.Invalid("target_dir", reasonNotAllowed)
	}
	abs, err := box.Resolve(root, target)
	if err != nil {
		return web.Invalid("target_dir", reasonNotAllowed)
	}
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		return web.Invalid("target_dir", "There is no folder there. Check the path and try again.")
	}

	trashed, err := services.TrashedPaths(r, access.Folder.ID)
	if err != nil {
		return web.Fail(err)
	}

	picked, failed := selection(paths)
	done := 0
	var movedTo []string
	var movedFrom []string
	var renames []realtime.RenameDelta
	for _, p := range picked {
		if target == p || strings.HasPrefix(target, p+"/") {
			failed = append(failed, failure{Path: p, Name: path.Base(p), Reason: reasonIntoItself})

			continue
		}
		moved, err := box.Move(root, p, target, trashed...)
		if err != nil {
			failed = append(failed, failure{Path: p, Name: path.Base(p), Reason: reasonFor(r, err)})

			continue
		}
		if moved != p {
			movedFrom = append(movedFrom, p)
			movedTo = append(movedTo, moved)
			renames = append(renames, realtime.RenameDelta{From: p, To: moved})
		}
		done++
	}
	if len(movedTo) > 0 {
		summary := &realtime.ChangeSummary{Action: "moved", Count: len(movedTo)}
		if len(movedTo) == 1 {
			summary.Name = path.Base(movedFrom[0])
			summary.ToName = path.Base(movedTo[0])
		}
		services.From(r).PublishFolderFilesChanged(r, access.Folder, services.OriginFromRequest(r), movedTo, movedFrom, renames, summary)
	}

	where := target
	if where == "" {
		where = access.Folder.Name
	}

	return finish(r, bulkResult{Action: "move", Done: done, Failed: failed}, picked, "Moved", "to "+where)
}

func trashSeveral(r *web.Request, access accounts.AccessibleFolder, root string, paths []string) *web.Response {
	picked, failed := selection(paths)
	done := 0
	var removed []string
	var trashedItems []models.TrashItem
	for _, p := range picked {
		item, err := trashOne(r, access, root, p)
		if err != nil {
			reason := reasonFor(r, err)
			if errors.Is(err, errTrashRecord) {
				reason = "It could not be added to Trash, so it was left where it was. Try again."
			}
			failed = append(failed, failure{Path: p, Name: path.Base(p), Reason: reason})

			continue
		}
		removed = append(removed, p)
		trashedItems = append(trashedItems, item)
		done++
	}
	if done > 0 {
		svc := services.From(r)
		origin := services.OriginFromRequest(r)
		summary := &realtime.ChangeSummary{Action: "removed", Count: done}
		if done == 1 {
			summary.Name = trashedItems[0].Name
		}
		svc.PublishFolderFilesChanged(r, access.Folder, origin, nil, removed, nil, summary)
		for _, item := range trashedItems {
			svc.PublishTrashItemAdded(r, access.Folder, item, origin)
		}
	}

	return finish(r, bulkResult{Action: "trash", Done: done, Failed: failed}, picked, "Moved", "to Trash")
}

// finish words the result, flashes it to the page, and sends the browser back.
func finish(r *web.Request, res bulkResult, picked []string, verb, where string) *web.Response {
	total := res.Done + len(res.Failed)
	if res.Failed == nil {
		res.Failed = []failure{}
	}
	switch {
	case len(res.Failed) == 0 && res.Done == 1 && len(picked) == 1:
		res.Message = verb + " " + path.Base(picked[0]) + " " + where + "."
	case len(res.Failed) == 0:
		res.Message = verb + " " + items(res.Done) + " " + where + "."
	case res.Done == 0 && total == 1:
		res.Message = res.Failed[0].Name + " was not moved."
	case res.Done == 0:
		res.Message = "None of the " + items(total) + " were moved."
	default:
		notMoved := strconv.Itoa(len(res.Failed)) + " were not moved."
		if len(res.Failed) == 1 {
			notMoved = "1 was not moved."
		}
		res.Message = verb + " " + strconv.Itoa(res.Done) + " of " + items(total) + " " + where + ". " + notMoved
	}
	inertia.Flash(r, "bulk", res)

	return web.Back()
}

func items(n int) string {
	if n == 1 {
		return "1 item"
	}

	return strconv.Itoa(n) + " items"
}
