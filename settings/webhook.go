package settings

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/internal/alerts"
	"app/models"
)

const (
	webhookConfigKey  = "webhook"
	webhookAddressKey = "webhook_address"
)

type storedWebhook struct {
	Enabled bool   `json:"enabled"`
	Format  string `json:"format"`
}

// Webhook is where messages for the owner go. Address can hold a token or a
// password: it never leaves the server, and only its host is shown.
type Webhook struct {
	Enabled bool
	Format  string
	Address string
}

// Active reports whether messages should be sent.
func (w Webhook) Active() bool { return w.Enabled && w.Address != "" }

// WebhookView is the address-free view sent to the Server tab.
type WebhookView struct {
	Enabled    bool   `json:"enabled"`
	Format     string `json:"format"`
	Host       string `json:"host"`
	HasAddress bool   `json:"has_address"`
}

// View leaves the address out, all but its host.
func (w Webhook) View() WebhookView {
	return WebhookView{Enabled: w.Enabled, Format: w.Format, Host: alerts.AddressHost(w.Address), HasAddress: w.Address != ""}
}

// WebhookInput is what the owner saved.
type WebhookInput struct {
	Enabled bool
	Format  string
	// Address replaces the saved one when it isn't blank.
	Address      string
	ClearAddress bool
}

// NormalFormat returns a known format, ntfy unless it's json.
func NormalFormat(format string) string {
	if format == alerts.FormatJSON {
		return alerts.FormatJSON
	}

	return alerts.FormatNtfy
}

// LoadWebhook reads the saved webhook, decrypting its address.
func LoadWebhook(ctx context.Context) (Webhook, error) {
	w := Webhook{Format: alerts.FormatNtfy}
	row, err := model.Query[models.Setting]().WhereEq("key", webhookConfigKey).First(ctx)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); !ok {
			return w, err
		}
	} else {
		var stored storedWebhook
		if err := json.Unmarshal([]byte(row.Value), &stored); err != nil {
			return w, err
		}
		w.Enabled, w.Format = stored.Enabled, NormalFormat(stored.Format)
	}

	address, _, err := readEncryptedSecret(ctx, webhookAddressKey)
	if err != nil {
		// Never wrap: the error mustn't carry anything about the address.
		return w, errors.New("the saved webhook address can't be decrypted")
	}
	w.Address = address

	return w, nil
}

// SaveWebhook stores the webhook, encrypting a new address.
func SaveWebhook(ctx context.Context, input WebhookInput) error {
	encoded, err := json.Marshal(storedWebhook{Enabled: input.Enabled, Format: NormalFormat(input.Format)})
	if err != nil {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := upsertSetting(ctx, webhookConfigKey, string(encoded)); err != nil {
			return err
		}
		if input.ClearAddress {
			return deleteSetting(ctx, webhookAddressKey)
		}
		if address := strings.TrimSpace(input.Address); address != "" {
			encrypted, err := crypt.EncryptString(ctx, address)
			if err != nil {
				return errors.New("the webhook address can't be encrypted")
			}

			return upsertSetting(ctx, webhookAddressKey, encrypted)
		}

		return nil
	})
}

// ReadValue returns a plain setting, or "" when it isn't set.
func ReadValue(ctx context.Context, key string) (string, error) {
	row, err := model.Query[models.Setting]().WhereEq("key", key).First(ctx)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return "", nil
		}

		return "", err
	}

	return row.Value, nil
}

// WriteValue stores a plain setting.
func WriteValue(ctx context.Context, key, value string) error {
	return upsertSetting(ctx, key, value)
}
