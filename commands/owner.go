package commands

import (
	"context"
	"fmt"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/console"

	"app/accounts"
)

// ResetOwner prints a single-use link that lets the owner set a new password,
// for an owner locked out of every way to sign in. It never takes a password
// itself, so none ends up in shell history.
type ResetOwner struct{}

func (*ResetOwner) Name() string { return "owner:reset" }
func (*ResetOwner) Description() string {
	return "Print a single-use link that lets the owner set a new password"
}

func (*ResetOwner) Run(ctx context.Context, c *console.Console) error {
	owner, token, err := accounts.CreateOwnerResetLink(ctx)
	if err != nil {
		return err
	}

	base := strings.TrimRight(config.From(ctx).App.URL, "/")
	fmt.Fprintf(c.Stdout(), "Reset link for %s (%s), valid for %d minutes and usable once:\n\n", owner.Name, owner.Email, int(accounts.ConsoleResetLinkTTL.Minutes()))
	fmt.Fprintf(c.Stdout(), "  %s/reset/%s\n\n", base, token)
	fmt.Fprintln(c.Stdout(), "Setting a new password signs the owner out everywhere else. If the address is wrong, set APP_URL or open /reset/… on the address you use.")

	return nil
}
