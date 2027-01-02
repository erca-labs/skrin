package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// maxFolderProblems is how many files are named. The count includes the rest.
const maxFolderProblems = 100

// folderProblem is something that doesn't sync, in words for the person at the
// Mac. Path is within the folder, and empty if the folder itself is the problem.
type folderProblem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
	Detail  string `json:"detail"` // what Syncthing said
}

// fileProblems asks which files don't sync, and how many they are.
func (s *localSyncthing) fileProblems(ctx context.Context, folderID string, count int64) ([]folderProblem, int64, error) {
	var body struct {
		Errors []struct {
			Path  string `json:"path"`
			Error string `json:"error"`
		} `json:"errors"`
	}
	// All of them, since the count is only right once those listed twice are out.
	if err := s.getJSON(ctx, "/rest/folder/errors?folder="+url.QueryEscape(folderID), &body); err != nil {
		return nil, count, err
	}
	problems := make([]folderProblem, 0, min(len(body.Errors), maxFolderProblems))
	seen := make(map[string]bool, len(body.Errors))
	for _, e := range body.Errors {
		// A file that can be neither read nor replaced is listed twice.
		if seen[e.Path] {
			continue
		}
		seen[e.Path] = true
		if len(problems) == maxFolderProblems {
			continue
		}
		problems = append(problems, folderProblem{Path: e.Path, Message: explainFileError(e.Error), Detail: e.Error})
	}
	return problems, int64(len(seen)), nil
}

// RetryFolder makes Syncthing go through a folder again now. A scan alone
// wouldn't do: it only fetches from the server if something changed here, and
// after a few failures Syncthing waits up to an hour. Changing a setting starts
// the folder afresh, in one step that can't leave it paused. 0 and 60 both mean
// the normal minute between attempts.
func (s *localSyncthing) RetryFolder(ctx context.Context, folderID string) error {
	s.configMu.Lock()
	defer s.configMu.Unlock()

	folderURL := "/rest/config/folders/" + url.PathEscape(folderID)
	var current struct {
		PullerPauseS int `json:"pullerPauseS"`
	}
	if err := s.getJSON(ctx, folderURL, &current); err != nil {
		return err
	}
	pause := 60
	if current.PullerPauseS == 60 {
		pause = 0
	}
	return s.sendJSON(ctx, http.MethodPatch, folderURL, map[string]int{"pullerPauseS": pause})
}

type explanation struct {
	says    string
	message string
}

// The first match counts, so what's specific comes before the system's own errors.
var fileExplanations = []explanation{
	{"contains ignored files", "This folder was deleted on another device, but still has files here that Skrin doesn’t sync. Look through it in Finder, and move it to the Trash if you don’t need it."},
	{"is not empty; the contents are probably ignored", "This folder was deleted on another device, but still has files here that Skrin doesn’t sync. Look through it in Finder, and move it to the Trash if you don’t need it."},
	{"contains changed files, scheduling scan", "This folder was deleted on another device, but has changes here. Skrin looks through it and tries again by itself."},
	{"no connected device has the required version", "The server doesn’t have the latest version yet. Open Skrin on the device where the file was changed."},
	{"peers who had this file went away", "The file changed or the connection broke while it was copied from the server. Skrin tries again by itself."},
	{"file modified but not rescanned", "The file changed while Skrin was syncing it. If it’s open in an app or still downloading, let that finish. Skrin tries again by itself."},
	{"file changed during hashing", "The file changed while Skrin was reading it. If it’s open in an app or still downloading, let that finish. Skrin tries again by itself."},
	{"uses different upper or lowercase characters", "There’s already an item with the same name here, apart from capital letters. Rename one of them."},
	{"utf8 encoding conflict", "There’s another item with a name that looks the same. Rename one of them."},
	{"utf8", "The name has characters that Skrin can’t sync. Rename it in Finder."},
	{"file name too long", "The name is too long for this Mac. Give it a shorter name on the device it comes from."},
	{"no space left on device", "This Mac is out of storage. Free up some space, then try again."},
	{"insufficient space", "This Mac is almost out of storage. Free up some space, then try again."},
	{"resource deadlock avoided", "The file is in iCloud and not downloaded to this Mac. Click the cloud beside it in Finder, then try again."},
	{"read-only file system", "The disk it’s on can only be read, so Skrin can’t save changes there."},
	{"operation not permitted", "macOS doesn’t let Skrin use it. If it’s locked, unlock it under File > Get Info in Finder. Otherwise, allow Skrin in System Settings > Privacy & Security > Files and Folders."},
	{"permission denied", "You don’t have permission to read or change it. In Finder, choose File > Get Info and give yourself Read & Write under Sharing & Permissions."},
	{"input/output error", "This Mac couldn’t read it from the disk. Check that the file opens, and check the disk in Disk Utility."},
}

var folderExplanations = []explanation{
	{"folder path missing", "Skrin can’t find this folder. If it’s on an external disk, connect it. If you moved it, choose Change Location in the folder’s menu."},
	{"folder path not a directory", "There’s a file where this folder should be. Move the file away, then try again."},
	{"folder marker missing", "A hidden file that Skrin keeps in this folder is gone, so sync stopped to protect your files. Check that your files are still here, then turn the folder off and on again."},
	{"insufficient space", "This Mac is almost out of storage. Free up some space, then try again."},
	{"permission denied", "You don’t have permission to read this folder. In Finder, choose File > Get Info and give yourself Read & Write under Sharing & Permissions."},
	{"operation not permitted", "macOS doesn’t let Skrin use this folder. Allow Skrin in System Settings > Privacy & Security > Files and Folders."},
}

// explainFileError looks only at the reason, which comes last. What's before it
// can have the file's name, and that could say anything. A full disk is the
// exception: it's said first, and followed by how full.
func explainFileError(raw string) string {
	reason := strings.TrimPrefix(raw, "syncing: ")
	if !strings.HasPrefix(reason, "insufficient space") {
		reason = reason[strings.LastIndex(reason, ": ")+1:]
	}
	return explain(raw, reason, fileExplanations, "Skrin couldn’t sync it, and tries again by itself.")
}

func explainFolderError(raw string) string {
	return explain(raw, raw, folderExplanations, "Sync stopped in this folder.")
}

// explain falls back to Syncthing's own words, which say more than nothing.
func explain(raw, reason string, known []explanation, otherwise string) string {
	lower := strings.ToLower(reason)
	for _, k := range known {
		if strings.Contains(lower, k.says) {
			return k.message
		}
	}
	return otherwise + " The reason given was: " + strings.TrimPrefix(raw, "syncing: ")
}
