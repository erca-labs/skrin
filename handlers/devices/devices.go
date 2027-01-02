// Package devices manages paired Macs/phones and one-time pairing codes in the web UI.
package devices

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/models"
	"app/services"
)

const PairingTTL = 15 * time.Minute

type pairForm struct {
	Name string `json:"name"`
}

func (f *pairForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Max(80)),
	)
}

type deviceView struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Connected  bool   `json:"connected"`
	Paused     bool   `json:"paused"`
	LastSeenAt string `json:"last_seen_at"`
}

func Index(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	list, err := model.Query[models.Device]().
		WhereEq("user_id", current.ID).
		OrderBy("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	engineUp := svc.Engine.Ping(r)
	views := make([]deviceView, 0, len(list))
	for _, d := range list {
		connected := false
		if engineUp && d.EngineDeviceID != "" {
			if st, err := svc.Engine.DeviceStatus(r, d.EngineDeviceID); err == nil {
				connected = st.Connected
			}
		}
		lastSeen := ""
		if d.LastSeenAt != nil {
			lastSeen = d.LastSeenAt.UTC().Format(time.RFC3339)
		}
		views = append(views, deviceView{
			ID:         d.ID,
			Name:       d.Name,
			Kind:       d.Kind,
			Connected:  connected,
			Paused:     d.Paused,
			LastSeenAt: lastSeen,
		})
	}

	code, _ := r.Session().Value[string]("pairing_code")
	if code != "" {
		r.Session().Forget("pairing_code")
	}

	macDownload := ""
	if svc.MacReleases != "" {
		macDownload = svc.MacReleases + "/Skrin.dmg"
	}

	return inertia.Render("Devices", inertia.Props{
		"user":        current,
		"devices":     views,
		"pairingCode": code,
		"macDownload": macDownload,
	})
}

func StorePairing(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	input, err := r.Validate[pairForm]()
	if err != nil {
		return web.Fail(err)
	}

	code, err := generateCode()
	if err != nil {
		return web.Fail(err)
	}

	deviceName := strings.TrimSpace(input.Name)
	if deviceName == "" {
		deviceName = "Mac"
	}

	token := models.PairingToken{
		UserID:     current.ID,
		TokenHash:  accounts.HashToken(code),
		DeviceName: deviceName,
		ExpiresAt:  date.Now(r).Add(PairingTTL),
	}
	if err := model.Create(r, &token); err != nil {
		return web.Fail(err)
	}

	r.Session().Flash("pairing_code", code)

	return web.RedirectRoute("devices")
}

func Destroy(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	id, err := r.PathInt("device")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	device, err := model.Query[models.Device]().Find(r, id)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}
	if device.UserID != current.ID && !current.IsOwner() {
		return web.Abort(http.StatusForbidden)
	}

	if err := model.Delete(r, &device); err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	svc.DisconnectAgentDevice(device.ID)
	svc.PublishDeviceRemoved(device.UserID, device.ID, services.OriginFromRequest(r))
	if device.EngineDeviceID != "" {
		if !svc.Engine.Ping(r) {
			svc.MarkSyncDirty()
		} else if err := svc.Engine.RemoveDevice(r, device.EngineDeviceID); err != nil {
			svc.MarkSyncDirty()
			slog.WarnContext(r, "syncthing could not remove a device", "device", device.EngineDeviceID, "error", err)
		}
	}

	return web.RedirectRoute("devices")
}

func generateCode() (string, error) {
	buf := make([]byte, 5)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	raw := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf)

	return raw[:4] + "-" + raw[4:8], nil
}
