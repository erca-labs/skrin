package settings

import (
	"net/http"
	"strings"
	"time"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/health"
	"app/internal/alerts"
	"app/models"
	"app/services"
	appSettings "app/settings"
)

// The address can hold a token or password. It's named webhook_url
// everywhere, which bootstrap keeps out of flashed input.
type messagesForm struct {
	Enabled      bool   `json:"enabled"`
	Format       string `json:"format"`
	WebhookURL   string `json:"webhook_url"`
	ClearAddress bool   `json:"clear_address"`
}

func (f *messagesForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Format, rule.In(alerts.FormatNtfy, alerts.FormatJSON)),
		rule.Field(&f.WebhookURL, rule.Max(2000).Message("That address is too long.")),
	)
}

const badAddress = "Enter an address that starts with http:// or https://."

// UpdateMessages saves where the owner's messages go.
func UpdateMessages(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	if !current.IsOwner() {
		return web.Abort(http.StatusForbidden)
	}
	input, err := r.Validate[messagesForm]()
	if err != nil {
		return web.Fail(err)
	}

	address := strings.TrimSpace(input.WebhookURL)
	if address != "" && !alerts.ValidAddress(address) {
		return addressError(badAddress)
	}
	saved, err := appSettings.LoadWebhook(r)
	if err != nil {
		return web.Fail(err)
	}
	if input.Enabled && address == "" && (saved.Address == "" || input.ClearAddress) {
		return addressError("Enter the address to send messages to.")
	}

	if err := appSettings.SaveWebhook(r, appSettings.WebhookInput{
		Enabled:      input.Enabled,
		Format:       input.Format,
		Address:      address,
		ClearAddress: input.ClearAddress && address == "",
	}); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin")
}

func addressError(message string) *web.Response {
	return web.Fail(&web.InputError{Fields: validation.Errors{{Field: "webhook_url", Messages: []string{message}}}})
}

type messageTestForm struct {
	Format     string `json:"format"`
	WebhookURL string `json:"webhook_url"`
}

// TestMessages sends a test message to the address in the form, or to the
// saved one when the field is blank. Its answer never repeats the address.
func TestMessages(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	if !current.IsOwner() {
		return web.Abort(http.StatusForbidden)
	}
	input, err := r.Bind[messageTestForm]()
	if err != nil {
		return testAnswer(false, "Something went wrong. Try again.", http.StatusBadRequest)
	}

	address := strings.TrimSpace(input.WebhookURL)
	if address == "" {
		saved, err := appSettings.LoadWebhook(r)
		if err != nil {
			return web.Fail(err)
		}
		address = saved.Address
	}
	if address == "" {
		return testAnswer(false, "Enter the address to send messages to.", http.StatusUnprocessableEntity)
	}
	if len(address) > 2000 || !alerts.ValidAddress(address) {
		return testAnswer(false, badAddress, http.StatusUnprocessableEntity)
	}

	message := alerts.TestMessage(time.Now(), health.AdminLink(services.From(r).AppURL))
	if err := alerts.NewSender().Send(r, address, appSettings.NormalFormat(input.Format), message); err != nil {
		reason := "Could not reach the address."
		if d, ok := err.(*alerts.DeliveryError); ok {
			reason = d.Reason
		}
		return testAnswer(false, "The test message wasn't delivered. "+reason, http.StatusBadGateway)
	}

	return testAnswer(true, "Test message sent. Check that it arrived.", http.StatusOK)
}

func testAnswer(ok bool, message string, status int) *web.Response {
	key := "message"
	if !ok {
		key = "error"
	}

	return web.JSON(map[string]any{"ok": ok, key: message}).WithStatus(status)
}
