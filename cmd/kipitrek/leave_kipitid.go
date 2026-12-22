package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/kipit-labs/kipitid/accounts"
	kipitid "github.com/kipit-labs/kipitid/client"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
)

const leaveUsage = `usage: kipitrek leave-kipitid <email>

Takes kipitrek off kipitid and keeps everyone, with their hikes and friends.
<email> is the person who will be admin: they must have signed in here before.
Back up the database and stop kipitrek first, and keep the OIDC_* settings until
it's done. Nothing is asked of kipitid, which may be gone. Run again, it gives a
new link.`

const leftSteps = `kipitrek left kipitid. Next:

1. Remove OIDC_ISSUER, OIDC_CLIENT_ID, OIDC_CLIENT_SECRET and LOCAL_LOGIN from its
   settings, and start it. Started with them, it connects to kipitid again.
2. As %s, open this link within 24 hours and choose a password:

   %s

3. On the People page, give everyone marked Pending their password link.
`

// leaveCmd runs "kipitrek leave-kipitid <email>".
func leaveCmd(args []string) error {
	if len(args) != 1 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(os.Stderr, leaveUsage)
		return errors.New("expected an email")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	if err := postgres.Migrate(ctx, db); err != nil {
		return err
	}
	return leaveKipitid(ctx, cfg, db, args[0], os.Stdout)
}

// leaveKipitid takes the app on db off kipitid, email's account its admin, and writes the next steps to out. It never
// calls InitAuth, which connects an app that left again.
func leaveKipitid(ctx context.Context, cfg *config.Config, db *gorm.DB, email string, out io.Writer) error {
	repo := postgres.NewAccounts(db)
	// Once left, for a new link, it goes by the kipitid left: the settings may name none anymore.
	left, err := repo.LeftKipitid(ctx)
	if err != nil {
		return err
	}
	issuer := cmp.Or(left, cfg.OIDCIssuer)
	if issuer == "" {
		return errors.New("set the OIDC_* settings kipitrek runs with: they say which kipitid to leave")
	}
	if left == "" {
		// A provider that isn't kipitid: its people would be left with no way in.
		if cur, err := postgres.NewPeople(db, issuer).Cursor(ctx); err != nil {
			return err
		} else if cur == (kipitid.Cursor{}) {
			return fmt.Errorf("this database never synced with a kipitid at %s: nothing to leave", issuer)
		}
	}
	opts := accountOptions(cfg, slog.Default())
	opts.Home, opts.Kipitid = homeProvider(issuer), kipitidWorld{Accounts: repo}
	link, err := accounts.New[domain.User](repo, opts).LeaveKipitid(ctx, email)
	switch {
	case errors.Is(err, accounts.ErrNotOnKipitid):
		return fmt.Errorf("this database holds no one of a kipitid at %s: nothing to leave", issuer)
	case errors.Is(err, accounts.ErrNotFound):
		return fmt.Errorf("%s has no account here: the admin to be must have signed in to kipitrek before", email)
	case errors.Is(err, accounts.ErrBannedUser):
		return fmt.Errorf("%s is banned: name someone else", email)
	case err != nil:
		return err
	}
	_, err = fmt.Fprintf(out, leftSteps, email, link)
	return err
}
