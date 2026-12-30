//go:build integration

package postgres

import (
	"context"
	_ "embed"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"gorm.io/gorm"
)

//go:embed testdata/schema-1.8.0.sql
var schema180 string

const (
	oldIssuer = "https://id.example.com"
	oldAdmin  = "00000000-0000-0000-0000-00000000000a"
	oldLinked = "00000000-0000-0000-0000-00000000000b"
	oldPerson = "00000000-0000-0000-0000-00000000000c"
	oldBanned = "00000000-0000-0000-0000-00000000000d"
	oldInvite = "00000000-0000-0000-0000-00000000000e"
	// oldUnverified signed up with an email it never verified and holds nothing: it can't come alive.
	oldUnverified = "00000000-0000-0000-0000-00000000000f"
	newPasskey    = "00000000-0000-0000-0000-000000000010"
	oldHike       = "00000000-0000-0000-0000-0000000000f1"
)

var oldAt = time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

// fill18 writes what a kipitrek 1.8.0 database holds: an admin with a reset link and a session, an account linked to
// kipitid still owing it the link and signed out there, a person of kipitid's not on kipitrek, a banned account with
// its email to verify (which gave kudos: it stays), an invite, an unverified sign-up holding nothing, and the admin's
// hike with the others on it.
func fill18(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO users (id, email, name, password_hash, visibility, language, email_verified_at, is_admin, created_at)
			VALUES ('` + oldAdmin + `', 'admin@example.com', 'Admin', 'hash-admin', 'friends', 'fr', '2026-03-01 10:00Z', true, '2026-03-01 10:00Z')`,
		`INSERT INTO users (id, email, name, password_hash, issuer, subject, kipitid_banned, sessions_revoked_at,
			import_owed_at, profile_owed_at, created_at) VALUES ('` + oldLinked + `', 'linked@example.com', 'Linked', '',
			'` + oldIssuer + `', 's-linked', true, '2026-03-02 10:00Z', '2026-03-01 11:00Z', '2026-03-01 11:00Z', '2026-03-01 10:00Z')`,
		`INSERT INTO users (id, name, password_hash, visibility, issuer, subject, created_at)
			VALUES ('` + oldPerson + `', 'Person', '', 'public', '` + oldIssuer + `', 's-person', '2026-03-01 10:00Z')`,
		`INSERT INTO users (id, email, name, password_hash, banned_at, ban_reason, created_at)
			VALUES ('` + oldBanned + `', 'banned@example.com', 'Banned', 'hash-banned', '2026-03-03 10:00Z', 'spam', '2026-03-01 10:00Z')`,
		`INSERT INTO users (id, email, name, password_hash, invited_at, created_at)
			VALUES ('` + oldInvite + `', 'invited@example.com', '', '', '2026-03-01 10:00Z', '2026-03-01 10:00Z')`,
		`INSERT INTO users (id, email, name, password_hash, created_at)
			VALUES ('` + oldUnverified + `', 'victim@example.com', 'Squatter', 'hash-squatter', '2026-03-01 10:00Z')`,
		`INSERT INTO email_verifications (user_id, token_hash, expires_at, created_at)
			VALUES ('` + oldUnverified + `', 'verify-squatter', now() + interval '1 day', now())`,
		`INSERT INTO password_resets (user_id, token_hash, expires_at, created_at) VALUES
			('` + oldAdmin + `', '` + accounts.HashToken("reset") + `', now() + interval '1 hour', now()),
			('` + oldInvite + `', '` + accounts.HashToken("invite") + `', now() + interval '7 days', now())`,
		`INSERT INTO email_verifications (user_id, token_hash, expires_at, created_at)
			VALUES ('` + oldBanned + `', 'verify', now() + interval '1 day', now())`,
		`INSERT INTO sessions (token_hash, user_id, expires_at, created_at) VALUES ('session', '` + oldAdmin + `', now() + interval '1 day', now())`,
		`INSERT INTO hikes (id, user_id, name, distance_m, elevation_gain_m, duration_s, min_lon, min_lat, max_lon, max_lat, geom, created_at)
			VALUES ('` + oldHike + `', '` + oldAdmin + `', 'Ridge', 1000, 100, 3600, 6, 45, 6.01, 45.01,
			ST_GeomFromEWKT('SRID=4326;MULTILINESTRING Z ((6 45 1000, 6.01 45.01 1100))'), '2026-03-01 10:00Z')`,
		`INSERT INTO hike_participants (hike_id, user_id, created_at) VALUES ('` + oldHike + `', '` + oldLinked + `', now())`,
		`INSERT INTO hike_kudos (hike_id, user_id, created_at) VALUES ('` + oldHike + `', '` + oldBanned + `', now())`,
		`INSERT INTO hike_comments (id, hike_id, user_id, body, created_at)
			VALUES (gen_random_uuid(), '` + oldHike + `', '` + oldLinked + `', 'Nice', now())`,
		`INSERT INTO friendships (requester_id, addressee_id, created_at, accepted_at)
			VALUES ('` + oldAdmin + `', '` + oldPerson + `', now(), now())`,
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
}

// The accounts move to the module's schema keeping everything but the sessions, and the old schema comes back down.
func TestMigrateFrom18(t *testing.T) {
	ctx := context.Background()
	db := tempDB(t)
	if err := db.Exec(schema180).Error; err != nil {
		t.Fatal(err)
	}
	fill18(t, db)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	checkMigrated(t, db)
	checkOwnRows(t, db)
	// AutoMigrate, after goose, leaves the accounts' tables as goose made them.
	if got, want := columns(t, db, "users"), []string{"avatar_id", "ban_reason", "banned_at", "created_at", "email", "email_verified_at",
		"id", "import_owed_at", "kipitid_banned", "kipitid_visibility", "language", "link_visibility", "name", "password_hash", "picture", "profile_owed_at",
		"sessions_revoked_at", "totp_secret", "totp_step", "username", "visibility", "visibility_from"}; !slices.Equal(got, want) {
		t.Errorf("users columns = %v", got)
	}

	// An account made since with a passkey only, that hikes and asked for a reset link, wasn't an invite.
	for _, q := range []string{
		`INSERT INTO users (id, email, name, password_hash, created_at) VALUES ('` + newPasskey + `', 'passkey@example.com', '', '', now())`,
		`INSERT INTO password_resets (user_id, token_hash, expires_at, created_at) VALUES ('` + newPasskey + `', 'reset-passkey', now() + interval '1 hour', now())`,
		`INSERT INTO hikes (id, user_id, name, distance_m, elevation_gain_m, duration_s, min_lon, min_lat, max_lon, max_lat, geom, created_at)
			VALUES (gen_random_uuid(), '` + newPasskey + `', 'Loop', 1000, 100, 3600, 6, 45, 6.01, 45.01,
			ST_GeomFromEWKT('SRID=4326;MULTILINESTRING Z ((6 45 1000, 6.01 45.01 1100))'), now())`,
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	if err := migrateAccounts(ctx, db, 1); err != nil {
		t.Fatal(err)
	}
	checkDown(t, db)
	checkOwnRows(t, db)
	if err := db.Exec("DELETE FROM users WHERE id = ?", newPasskey).Error; err != nil {
		t.Fatal(err)
	}

	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	checkMigrated(t, db)
	checkOwnRows(t, db)
}

// checkMigrated checks the 1.8.0 accounts read back through the module's store.
func checkMigrated(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	a := NewAccounts(db)
	admin, err := a.GetUser(ctx, oldAdmin)
	if err != nil || admin.Email != "admin@example.com" || admin.PasswordHash != "hash-admin" || !admin.IsAdmin() ||
		admin.Language != "fr" || admin.Visibility != "friends" || admin.EmailVerifiedAt == nil || !admin.CreatedAt.Equal(oldAt) {
		t.Errorf("admin = %+v, %v", admin, err)
	}
	if r, err := a.FindReset(ctx, accounts.HashToken("reset")); err != nil || r.UserID != oldAdmin {
		t.Errorf("admin's reset link = %+v, %v", r, err)
	}
	linked, err := a.GetUser(ctx, oldLinked)
	if err != nil || linked.PasswordHash != "" || !linked.LinkOwed || !linked.KipitidBanned || linked.SessionsRevokedAt == nil ||
		linked.IsAdmin() {
		t.Errorf("linked = %+v, %v", linked, err)
	}
	if is, err := a.ListIdentities(ctx, oldLinked); err != nil || len(is) != 1 || is[0].Issuer != oldIssuer ||
		is[0].Subject != "s-linked" || is[0].Email != "linked@example.com" {
		t.Errorf("linked's identities = %+v, %v", is, err)
	}
	if owed, err := a.OwedLinks(ctx); err != nil || !slices.Equal(owed, []string{oldLinked}) {
		t.Errorf("OwedLinks = %v, %v", owed, err)
	}
	people := NewPeople(db, oldIssuer)
	if id, err := people.UserID(ctx, "s-person"); err != nil || id != oldPerson {
		t.Errorf("the person = %s, %v", id, err)
	}
	if n, err := a.CountUsers(ctx); err != nil || n != 4 {
		t.Errorf("CountUsers = %d, %v: the person isn't an account", n, err)
	}
	banned, err := a.GetUser(ctx, oldBanned)
	if err != nil || banned.BannedAt == nil || banned.BanReason != "spam" || banned.PasswordHash != "hash-banned" {
		t.Errorf("banned = %+v, %v", banned, err)
	}
	invited, err := a.GetUser(ctx, oldInvite)
	if err != nil || invited.Email != "invited@example.com" || invited.PasswordHash != "" {
		t.Errorf("invited = %+v, %v", invited, err)
	}
	if r, err := a.FindReset(ctx, accounts.HashToken("invite")); err != nil || r.UserID != oldInvite {
		t.Errorf("the invite's link = %+v, %v", r, err)
	}
	if _, err := a.GetUser(ctx, oldUnverified); !errors.Is(err, accounts.ErrNotFound) {
		t.Errorf("the unverified sign-up holding nothing: %v, want it gone", err)
	}
	var sessions int64
	if err := db.Raw("SELECT count(*) FROM sessions").Scan(&sessions).Error; err != nil || sessions != 0 {
		t.Errorf("sessions = %d, %v: they don't carry over", sessions, err)
	}
}

// checkDown checks Down brought back 1.8.0's columns from what the module's tables held.
func checkDown(t *testing.T, db *gorm.DB) {
	t.Helper()
	var rows []struct {
		ID        string
		IsAdmin   bool
		Issuer    *string
		Subject   *string
		InvitedAt *time.Time
	}
	if err := db.Raw("SELECT id, is_admin, issuer, subject, invited_at FROM users ORDER BY id").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range rows {
		s := ""
		if r.IsAdmin {
			s += "admin "
		}
		if r.Subject != nil && r.Issuer != nil && *r.Issuer == oldIssuer {
			s += *r.Subject + " "
		}
		if r.InvitedAt != nil {
			s += "invited"
		}
		got[r.ID] = s
	}
	want := map[string]string{oldAdmin: "admin ", oldLinked: "s-linked ", oldPerson: "s-person ", oldBanned: "", oldInvite: "invited",
		newPasskey: ""}
	if !maps.Equal(got, want) {
		t.Errorf("down: users = %v", got)
	}
	for _, table := range []string{"sessions", "email_verifications", "password_resets"} {
		if !slices.Contains(tables(t, db), table) {
			t.Errorf("down: no %s", table)
		}
	}
	for _, table := range []string{"identities", "user_groups", "passkeys", "invites", "audit_events"} {
		if slices.Contains(tables(t, db), table) {
			t.Errorf("down: %s is still there", table)
		}
	}
}

// checkOwnRows checks kipitrek's own rows kept their users.
func checkOwnRows(t *testing.T, db *gorm.DB) {
	t.Helper()
	var got []string
	if err := db.Raw(`SELECT 'hike ' || user_id FROM hikes WHERE id = ?
		UNION ALL SELECT 'tag ' || user_id FROM hike_participants WHERE hike_id = ?
		UNION ALL SELECT 'kudos ' || user_id FROM hike_kudos WHERE hike_id = ?
		UNION ALL SELECT 'comment ' || user_id FROM hike_comments WHERE hike_id = ?
		UNION ALL SELECT 'friends ' || requester_id || ' ' || addressee_id FROM friendships
		ORDER BY 1`, oldHike, oldHike, oldHike, oldHike).Scan(&got).Error; err != nil {
		t.Fatal(err)
	}
	want := []string{"comment " + oldLinked, "friends " + oldAdmin + " " + oldPerson, "hike " + oldAdmin, "kudos " + oldBanned,
		"tag " + oldLinked}
	if !slices.Equal(got, want) {
		t.Errorf("own rows = %v", got)
	}
}

func columns(t *testing.T, db *gorm.DB, table string) []string {
	t.Helper()
	var out []string
	if err := db.Raw(`SELECT column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = ?
		ORDER BY column_name`, table).Scan(&out).Error; err != nil {
		t.Fatal(err)
	}
	return out
}

func tables(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	var out []string
	if err := db.Raw("SELECT tablename FROM pg_tables WHERE schemaname = 'public'").Scan(&out).Error; err != nil {
		t.Fatal(err)
	}
	return out
}
