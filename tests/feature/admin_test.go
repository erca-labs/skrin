package feature_test

import "testing"

// Messages that were already sent link to /server-status, and people have bookmarks.
func TestOldPagesLeadToAdminAndAccount(t *testing.T) {
	owner := accountClient(t)
	setupOwner(t, owner)
	member := addMember(t, owner, "alex@family.local", "alex password 123")

	for from, to := range map[string]string{
		"/server-status": "/admin",
		"/settings":      "/admin",
		"/people":        "/admin/people",
		"/passkeys":      "/account",
	} {
		owner.Get(from).AssertRedirect(to)
	}

	member.Get("/passkeys").AssertRedirect("/account")
	for _, path := range []string{"/server-status", "/settings", "/people", "/admin", "/admin/people"} {
		member.Get(path).AssertForbidden()
	}
}
