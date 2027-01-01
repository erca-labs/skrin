// Package version knows which build of Skrin is running, and which of two releases is newer.
package version

import (
	"regexp"
	"strconv"
	"strings"
)

// Current is what the image was built from, set by the Dockerfile: a release's tag, such as v0.3.8, or else a commit
// or a word.
var Current = "development"

// Release is the number of a published version.
type Release struct {
	Major, Minor, Patch int
}

var (
	releaseTag = regexp.MustCompile(`^v?(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})$`)
	commit     = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// Parse reads a server release's number from its tag. Test versions, such as v1.0.0-beta, and the Mac app's releases,
// such as mac-v0.3.9, don't count.
func Parse(tag string) (Release, bool) {
	parts := releaseTag.FindStringSubmatch(tag)
	if parts == nil {
		return Release{}, false
	}
	// The pattern only lets short numbers through.
	major, _ := strconv.Atoi(parts[1])
	minor, _ := strconv.Atoi(parts[2])
	patch, _ := strconv.Atoi(parts[3])

	return Release{Major: major, Minor: minor, Patch: patch}, true
}

// NewerThan reports whether r came out after other.
func (r Release) NewerThan(other Release) bool {
	if r.Major != other.Major {
		return r.Major > other.Major
	}
	if r.Minor != other.Minor {
		return r.Minor > other.Minor
	}

	return r.Patch > other.Patch
}

// String writes the number as people see it, such as 0.3.8.
func (r Release) String() string {
	return strings.Join([]string{strconv.Itoa(r.Major), strconv.Itoa(r.Minor), strconv.Itoa(r.Patch)}, ".")
}

// Label is the running build in a form to show: 0.3.8, the start of a commit, or the word it was built with.
func Label() string {
	if release, ok := Parse(Current); ok {
		return release.String()
	}
	if commit.MatchString(Current) {
		return Current[:10]
	}

	return Current
}
