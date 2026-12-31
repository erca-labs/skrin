package accounts

import (
	"context"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
)

// SignedInSession is one place where someone is signed in. Handle stands in
// for the session ID, which never reaches the browser.
type SignedInSession struct {
	Handle     string    `json:"id"`
	Device     string    `json:"device"`
	IPAddress  string    `json:"ip_address"`
	LastActive time.Time `json:"last_active"`
	Current    bool      `json:"current"`
}

type sessionRow struct {
	ID           string
	IPAddress    *string
	UserAgent    *string
	LastActivity time.Time
}

// SessionHandle returns the opaque name of a session that the browser sees.
func SessionHandle(id string) string {
	return HashToken("session|" + id)[:32]
}

// ThisDevice describes the request that asks for the session list. Its
// session's stored row still holds the request before it.
type ThisDevice struct {
	ID        string
	UserAgent string
	IPAddress string
}

// ListSessions returns the user's sessions that have not expired, the current
// one first and then the most recently active.
func ListSessions(ctx context.Context, userID int64, here ThisDevice) ([]SignedInSession, error) {
	currentID := here.ID
	rows, err := sessionRows(ctx, userID)
	if err != nil {
		return nil, err
	}

	result := make([]SignedInSession, 0, len(rows)+1)
	for _, row := range rows {
		if row.ID == currentID {
			continue
		}
		result = append(result, SignedInSession{
			Handle:     SessionHandle(row.ID),
			Device:     DeviceLabel(deref(row.UserAgent)),
			IPAddress:  deref(row.IPAddress),
			LastActive: row.LastActivity,
		})
	}
	// This request's session may not be saved yet, such as right after
	// signing in, and is listed first either way.
	current := SignedInSession{
		Handle:     SessionHandle(currentID),
		Device:     DeviceLabel(here.UserAgent),
		IPAddress:  here.IPAddress,
		LastActive: date.Now(ctx),
		Current:    true,
	}
	result = append([]SignedInSession{current}, result...)

	return result, nil
}

// FindSession returns the ID of the user's session with this handle, other
// than the current one, or "".
func FindSession(ctx context.Context, userID int64, currentID, handle string) (string, error) {
	rows, err := sessionRows(ctx, userID)
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		if row.ID != currentID && SessionHandle(row.ID) == handle {
			return row.ID, nil
		}
	}

	return "", nil
}

// DestroySession deletes one of the user's sessions.
func DestroySession(ctx context.Context, userID int64, id string) error {
	_, err := db.Table("sessions").WhereEq("user_id", userID).WhereEq("id", id).Delete(ctx)

	return err
}

// DestroyOtherSessionsOf deletes every session of the user but currentID.
func DestroyOtherSessionsOf(ctx context.Context, userID int64, currentID string) error {
	_, err := db.Table("sessions").WhereEq("user_id", userID).Where("id", "<>", currentID).Delete(ctx)

	return err
}

// DestroySessionsOf deletes every session of the user.
func DestroySessionsOf(ctx context.Context, userID int64) error {
	_, err := db.Table("sessions").WhereEq("user_id", userID).Delete(ctx)

	return err
}

func sessionRows(ctx context.Context, userID int64) ([]sessionRow, error) {
	query := db.Table("sessions").
		Select("id", "ip_address", "user_agent", "last_activity").
		WhereEq("user_id", userID).
		OrderByDesc("last_activity")
	if lifetime := config.From(ctx).Session.Lifetime; lifetime > 0 {
		query = query.Where("last_activity", ">=", date.Now(ctx).Add(-lifetime))
	}

	return query.Get[sessionRow](ctx)
}

// DeviceLabel describes a browser's user agent in plain words, such as
// "Safari on iPhone".
func DeviceLabel(userAgent string) string {
	ua := strings.ToLower(userAgent)
	if ua == "" {
		return "Unknown browser"
	}

	var browser string
	switch {
	case strings.Contains(ua, "edg/") || strings.Contains(ua, "edga/") || strings.Contains(ua, "edgios/"):
		browser = "Edge"
	case strings.Contains(ua, "opr/") || strings.Contains(ua, "opera"):
		browser = "Opera"
	case strings.Contains(ua, "firefox/") || strings.Contains(ua, "fxios/"):
		browser = "Firefox"
	case strings.Contains(ua, "chrome/") || strings.Contains(ua, "crios/") || strings.Contains(ua, "chromium/"):
		browser = "Chrome"
	case strings.Contains(ua, "safari/") || strings.Contains(ua, "applewebkit/"):
		browser = "Safari"
	case strings.Contains(ua, "curl/") || strings.Contains(ua, "go-http-client"):
		browser = "Script"
	}

	var system string
	switch {
	case strings.Contains(ua, "iphone"):
		system = "iPhone"
	case strings.Contains(ua, "ipad"):
		system = "iPad"
	case strings.Contains(ua, "android"):
		system = "Android"
	case strings.Contains(ua, "cros"):
		system = "ChromeOS"
	case strings.Contains(ua, "mac os x") || strings.Contains(ua, "macintosh"):
		system = "Mac"
	case strings.Contains(ua, "windows"):
		system = "Windows"
	case strings.Contains(ua, "linux"):
		system = "Linux"
	}

	switch {
	case browser != "" && system != "":
		return browser + " on " + system
	case browser != "":
		return browser
	case system != "":
		return system
	default:
		return "Unknown browser"
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}
