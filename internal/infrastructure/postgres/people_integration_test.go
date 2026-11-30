//go:build integration

package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// people is the copy of a new kipitid's people, removed after the test.
func people(t *testing.T) (*People, string) {
	t.Helper()
	db := openTestDB(t)
	issuer := "https://id-" + uuid.NewString() + ".example.com"
	t.Cleanup(func() {
		db.Delete(&UserModel{}, "issuer = ?", issuer)
		db.Delete(&KipitidCursorModel{}, "issuer = ?", issuer)
	})
	return NewPeople(db, issuer), issuer
}

// Everyone of kipitid's world has a user here, by subject, with no email until they sign in; kipitid's changes
// update them, and the subjects map to kipitrek's ids and back.
func TestPeopleUsers(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users := NewUserRepository(p.db)
	sub := uuid.NewString()
	if _, err := p.UserID(ctx, sub); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("unknown subject: %v", err)
	}
	if err := p.UpsertUser(ctx, client.User{Subject: sub, Name: "Ana", Visibility: social.VisibilityFriends, Language: "fr"}); err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertUser(ctx, client.User{Subject: sub, Name: "Ana K", Visibility: "nonsense", Language: "de"}); err != nil {
		t.Fatal(err)
	}
	ana, err := users.GetBySubject(ctx, issuer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if ana.Name != "Ana K" || ana.Visibility != social.VisibilityPrivate || ana.Language != domain.LanguageFrench || ana.Email != "" || ana.Joined() {
		t.Errorf("ana = %+v", ana)
	}
	if id, err := p.UserID(ctx, sub); err != nil || id != ana.ID.String() {
		t.Errorf("UserID = %q, %v", id, err)
	}
	if s, err := p.Subject(ctx, ana.ID.String()); err != nil || s != sub {
		t.Errorf("Subject = %q, %v", s, err)
	}
	local := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", CreatedAt: time.Now()}
	if err := users.Create(ctx, local); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.db.Delete(&UserModel{}, "id = ?", local.ID) })
	for _, id := range []string{local.ID.String(), uuid.NewString(), "nonsense"} {
		if _, err := p.Subject(ctx, id); !errors.Is(err, social.ErrNotFound) {
			t.Errorf("Subject(%s) = %v", id, err)
		}
	}
	if err := p.UpsertUser(ctx, client.User{Subject: uuid.NewString(), Name: "Bo"}); err != nil {
		t.Fatal(err)
	}
	if subs, err := p.Subjects(ctx); err != nil || len(subs) != 2 || !slices.Contains(subs, sub) {
		t.Errorf("Subjects = %q, %v", subs, err)
	}

	// Deleted at kipitid: the user and their data go, as deleting the account does; deleting nobody is no error.
	newHike(t, p.db, ana.ID.String())
	if err := p.DeleteUser(ctx, sub); err != nil {
		t.Fatal(err)
	}
	if _, err := users.GetByID(ctx, ana.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
	var hikes int64
	p.db.Model(&HikeModel{}).Where("user_id = ?", ana.ID).Count(&hikes)
	if hikes != 0 {
		t.Errorf("%d hikes left", hikes)
	}
	if err := p.DeleteUser(ctx, sub); err != nil {
		t.Errorf("deleting again: %v", err)
	}
}

// A sign-out everywhere ends the sessions made before it, and only that person's.
func TestPeopleRevokeSessions(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	sessions := NewSessionRepository(p.db)
	sub := uuid.NewString()
	if err := p.UpsertUser(ctx, client.User{Subject: sub, Name: "Ana"}); err != nil {
		t.Fatal(err)
	}
	ana, _ := NewUserRepository(p.db).GetBySubject(ctx, issuer, sub)
	if err := p.UpsertUser(ctx, client.User{Subject: uuid.NewString(), Name: "Bo"}); err != nil {
		t.Fatal(err)
	}
	bo, _ := NewUserRepository(p.db).GetBySubject(ctx, issuer, mustSubjectOtherThan(t, p, sub))
	at := time.Now().Truncate(time.Second)
	before, after := at.Add(-time.Minute), at.Add(time.Minute)
	for _, s := range []domain.Session{
		{TokenHash: uuid.NewString(), UserID: ana.ID, CreatedAt: before},
		{TokenHash: uuid.NewString(), UserID: ana.ID, CreatedAt: after},
		// made after, from a sign-in at kipitid before (a sign-in held in the link step)
		{TokenHash: uuid.NewString(), UserID: ana.ID, CreatedAt: after, AuthAt: &before},
		{TokenHash: uuid.NewString(), UserID: ana.ID, CreatedAt: after, AuthAt: &after},
		{TokenHash: uuid.NewString(), UserID: bo.ID, CreatedAt: before},
	} {
		s.ExpiresAt = at.Add(time.Hour)
		if err := sessions.Create(ctx, &s); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.RevokeSessions(ctx, sub, "", at); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[uuid.UUID]int{ana.ID: 2, bo.ID: 1} {
		if got, _ := sessions.ListByUserID(ctx, id, at); len(got) != want {
			t.Errorf("%s has %d sessions, want %d", id, len(got), want)
		}
	}
	// Kept for the sign-ins to come, the latest of all.
	if err := p.RevokeSessions(ctx, sub, "", before); err != nil {
		t.Fatal(err)
	}
	if got, _ := NewUserRepository(p.db).GetByID(ctx, ana.ID); got.SessionsRevokedAt == nil || !got.SessionsRevokedAt.Equal(at) {
		t.Errorf("revoked at %v, want %v", got.SessionsRevokedAt, at)
	}
	if err := p.RevokeSessions(ctx, uuid.NewString(), "", at); err != nil {
		t.Errorf("revoking nobody: %v", err)
	}
}

// Signing out of one kipitid session ends only the sessions made before it from that one, and those that recorded
// none (from before sids were kept); the person's other kipitid sessions still sign in.
func TestPeopleRevokeOneSession(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	sessions := NewSessionRepository(p.db)
	sub := uuid.NewString()
	if err := p.UpsertUser(ctx, client.User{Subject: sub, Name: "Ana"}); err != nil {
		t.Fatal(err)
	}
	ana, _ := NewUserRepository(p.db).GetBySubject(ctx, issuer, sub)
	at := time.Now().Truncate(time.Second)
	before, after := at.Add(-time.Minute), at.Add(time.Minute)
	kept := map[string]bool{}
	for _, s := range []struct {
		sid             string
		created, authAt time.Time
		kept            bool
	}{
		{"s1", before, before, false},
		{"", before, before, false},
		{"s2", before, before, true},
		{"s1", after, after, true},
		// saved here after the sign-out at kipitid, from a sign-in there before it (held, then finished before the
		// sync): auth_at is kipitid's clock, as before is
		{"s1", after, before, false},
	} {
		sess := domain.Session{TokenHash: uuid.NewString(), UserID: ana.ID, CreatedAt: s.created, AuthAt: &s.authAt,
			ExpiresAt: at.Add(time.Hour), SID: s.sid}
		if err := sessions.Create(ctx, &sess); err != nil {
			t.Fatal(err)
		}
		kept[sess.TokenHash] = s.kept
	}
	if err := p.RevokeSessions(ctx, sub, "s1", at); err != nil {
		t.Fatal(err)
	}
	for hash, want := range kept {
		if _, err := sessions.GetByTokenHash(ctx, hash); (err == nil) != want {
			t.Errorf("session %s: %v, kept %v", hash, err, want)
		}
	}
	if got, _ := NewUserRepository(p.db).GetByID(ctx, ana.ID); got.SessionsRevokedAt != nil {
		t.Errorf("one session's sign-out kept for every sign-in: %v", got.SessionsRevokedAt)
	}
}

// A ban at kipitid is kept while it lasts.
func TestPeopleBanned(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	sub := uuid.NewString()
	for _, banned := range []bool{true, false} {
		if err := p.UpsertUser(ctx, client.User{Subject: sub, Name: "Ana", Banned: banned}); err != nil {
			t.Fatal(err)
		}
		if got, _ := NewUserRepository(p.db).GetBySubject(ctx, issuer, sub); got == nil || got.KipitidBanned != banned {
			t.Errorf("banned %v: %+v", banned, got)
		}
	}
}

func mustSubjectOtherThan(t *testing.T, p *People, sub string) string {
	t.Helper()
	subs, err := p.Subjects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range subs {
		if s != sub {
			return s
		}
	}
	t.Fatal("no other subject")
	return ""
}

// The cursor is kept per kipitid: none at first.
func TestPeopleCursor(t *testing.T) {
	ctx := context.Background()
	p, _ := people(t)
	if c, err := p.Cursor(ctx); err != nil || c != (client.Cursor{}) {
		t.Errorf("first cursor = %+v, %v", c, err)
	}
	for _, c := range []client.Cursor{{Epoch: "e1", Seq: 3}, {Epoch: "e2", Seq: 1}} {
		if err := p.SetCursor(ctx, c); err != nil {
			t.Fatal(err)
		}
		if got, err := p.Cursor(ctx); err != nil || got != c {
			t.Errorf("cursor = %+v, %v; want %+v", got, err, c)
		}
	}
	other := NewPeople(p.db, p.issuer+"/other")
	if c, err := other.Cursor(ctx); err != nil || c != (client.Cursor{}) {
		t.Errorf("another kipitid's cursor = %+v, %v", c, err)
	}
}

// person is someone of kipitid's world in the copy, not on kipitrek yet.
func (p *People) person(t *testing.T, name string) *domain.User {
	t.Helper()
	sub := uuid.NewString()
	if err := p.UpsertUser(context.Background(), client.User{Subject: sub, Name: name, Visibility: social.VisibilityFriends}); err != nil {
		t.Fatal(err)
	}
	u, err := NewUserRepository(p.db).GetBySubject(context.Background(), p.issuer, sub)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func befriend(t *testing.T, repo *FriendshipRepository, from, to uuid.UUID, accepted bool) {
	t.Helper()
	ctx := context.Background()
	if err := repo.CreateFriendship(ctx, social.Friendship{RequesterID: from.String(), AddresseeID: to.String(), CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if accepted {
		if err := repo.AcceptFriendship(ctx, from.String(), to.String(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

// relations is userID's connections, by name.
func relations(t *testing.T, repo *FriendshipRepository, userID uuid.UUID) map[string]social.Relation {
	t.Helper()
	cs, err := repo.ListConnections(context.Background(), userID.String())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]social.Relation{}
	for _, c := range cs {
		out[c.Person.Name] = c.Relation
	}
	return out
}

// A first sign-in gives the person kipitid made here their email: they are on kipitrek from then on.
func TestUserJoin(t *testing.T) {
	ctx := context.Background()
	p, _ := people(t)
	users := NewUserRepository(p.db)
	ana, bo := p.person(t, "Ana"), p.person(t, "Bo")
	email := uuid.NewString() + "@test.local"
	if err := users.Join(ctx, ana.ID, email, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetByID(ctx, ana.ID); got.Email != email || !got.Joined() {
		t.Errorf("joined: %+v", got)
	}
	if err := users.Join(ctx, ana.ID, "other-"+email, time.Now()); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("joining twice: %v", err)
	}
	if err := users.Join(ctx, bo.ID, email, time.Now()); !errors.Is(err, domain.ErrEmailTaken) {
		t.Errorf("an email taken: %v", err)
	}
	if err := users.Join(ctx, uuid.New(), "x-"+email, time.Now()); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
}

// Linking an account made here to a subject kipitid already has a person for here merges them: the person's
// friendships and tags move to the account (theirs win where accepted), and the person's row goes. Undoing the link
// gives the account its password back.
func TestUserLinkTakesOverPerson(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users, friends := NewUserRepository(p.db), NewFriendshipRepository(p.db)
	dee := &domain.User{ID: uuid.New(), Email: uuid.NewString() + "@test.local", PasswordHash: "hash", Name: "Dee",
		Visibility: social.VisibilityPrivate, Language: domain.LanguageFrench, CreatedAt: time.Now()}
	if err := users.Create(ctx, dee); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.db.Delete(&UserModel{}, "id = ?", dee.ID) })
	person := p.person(t, "Dee at kipitid")
	x, y, z, w := p.person(t, "X"), p.person(t, "Y"), p.person(t, "Z"), p.person(t, "W")
	befriend(t, friends, person.ID, x.ID, true)
	befriend(t, friends, y.ID, person.ID, false)
	befriend(t, friends, dee.ID, y.ID, true)
	befriend(t, friends, person.ID, z.ID, false)
	befriend(t, friends, z.ID, dee.ID, false)
	befriend(t, friends, person.ID, w.ID, true)
	befriend(t, friends, dee.ID, w.ID, false)
	hike := newHike(t, p.db, x.ID.String())
	if err := p.db.Create(&HikeParticipantModel{HikeID: uuid.MustParse(hike), UserID: person.ID, CreatedAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}

	revoked := time.Now().Truncate(time.Microsecond)
	if err := p.RevokeSessions(ctx, person.Subject, "", revoked); err != nil {
		t.Fatal(err)
	}
	banned := revoked.Add(-time.Hour)
	if err := users.SetBan(ctx, person.ID, &banned, "spam"); err != nil {
		t.Fatal(err)
	}
	if err := users.LinkSubject(ctx, dee.ID, issuer, person.Subject, true); err != nil {
		t.Fatal(err)
	}
	if _, err := users.GetByID(ctx, person.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("the person stayed: %v", err)
	}
	want := map[string]social.Relation{"X": social.RelationFriends, "Y": social.RelationFriends, "Z": social.RelationIncoming, "W": social.RelationFriends}
	if got := relations(t, friends, dee.ID); !mapsEqual(got, want) {
		t.Errorf("Dee's connections = %v, want %v", got, want)
	}
	var tags int64
	p.db.Model(&HikeParticipantModel{}).Where("user_id = ?", dee.ID).Count(&tags)
	if tags != 1 {
		t.Errorf("%d tags on Dee", tags)
	}
	if got, _ := users.GetBySubject(ctx, issuer, person.Subject); got == nil || got.ID != dee.ID || got.PasswordHash != "" || !got.ImportOwed ||
		got.SessionsRevokedAt == nil || !got.SessionsRevokedAt.Equal(revoked) ||
		got.BannedAt == nil || !got.BannedAt.Equal(banned) || got.BanReason != "spam" ||
		got.Name != "Dee at kipitid" || got.Visibility != social.VisibilityFriends || got.Language != domain.LanguageFrench {
		t.Errorf("linked = %+v", got)
	}

	if err := users.Settled(ctx, dee.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := users.GetByID(ctx, dee.ID); got.ImportOwed || got.Subject != person.Subject {
		t.Errorf("settled = %+v", got)
	}
	if err := users.Settled(ctx, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("settling nobody: %v", err)
	}
	// A subject someone on kipitrek has links no one else.
	if err := users.Join(ctx, y.ID, uuid.NewString()+"@test.local", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := users.LinkSubject(ctx, dee.ID, issuer, y.Subject, true); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("linking someone on kipitrek's subject: %v", err)
	}
	if got := relations(t, friends, y.ID); len(got) != 1 {
		t.Errorf("a failed link moved Y's friendships: %v", got)
	}
}

func mapsEqual[K, V comparable](a, b map[K]V) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// Leaving kipitrek deletes what the person has here, and keeps them a person of kipitid's world, with their
// friendships, which are kipitid's, under the same id.
func TestUserLeave(t *testing.T) {
	ctx := context.Background()
	p, _ := people(t)
	users, friends := NewUserRepository(p.db), NewFriendshipRepository(p.db)
	ana, bo := p.person(t, "Ana"), p.person(t, "Bo")
	if err := users.Join(ctx, ana.ID, uuid.NewString()+"@test.local", time.Now()); err != nil {
		t.Fatal(err)
	}
	befriend(t, friends, bo.ID, ana.ID, true)
	// From before, with an account made here: kipitid doesn't hold it, so it goes with her account.
	local := &domain.User{ID: uuid.New(), Name: "Cy", Email: uuid.NewString() + "@test.local", CreatedAt: time.Now()}
	if err := users.Create(ctx, local); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.db.Delete(&UserModel{}, "id = ?", local.ID) })
	befriend(t, friends, local.ID, ana.ID, true)
	newHike(t, p.db, ana.ID.String())
	if err := NewSessionRepository(p.db).Create(ctx, &domain.Session{TokenHash: uuid.NewString(), UserID: ana.ID,
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	if err := users.Leave(ctx, ana.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := users.GetByID(ctx, ana.ID)
	if err != nil || got.Joined() || got.Name != "Ana" || got.Subject != ana.Subject || got.Visibility != social.VisibilityFriends {
		t.Errorf("left: %+v, %v", got, err)
	}
	var hikes, sessions int64
	p.db.Model(&HikeModel{}).Where("user_id = ?", ana.ID).Count(&hikes)
	p.db.Model(&SessionModel{}).Where("user_id = ?", ana.ID).Count(&sessions)
	if hikes != 0 || sessions != 0 {
		t.Errorf("%d hikes, %d sessions left", hikes, sessions)
	}
	if got := relations(t, friends, bo.ID); got["Ana"] != social.RelationFriends {
		t.Errorf("Bo's connections = %v", got)
	}
	if got := relations(t, friends, local.ID); len(got) != 0 {
		t.Errorf("Cy's connections = %v", got)
	}
	if err := users.Leave(ctx, uuid.New(), time.Now()); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("nobody leaves: %v", err)
	}
}

// The people kipitid's sync made users for aren't accounts: they don't count, nor are promoted. In a transaction
// rolled back, so the shared database's admins and accounts stay.
func TestPeopleAreNotAccounts(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	tx := p.db.Begin()
	t.Cleanup(func() { tx.Rollback() })
	users := NewUserRepository(tx)
	before, err := users.Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sub := uuid.NewString()
	if err := NewPeople(tx, issuer).UpsertUser(ctx, client.User{Subject: sub, Name: "Ana"}); err != nil {
		t.Fatal(err)
	}
	if n, err := users.Count(ctx); err != nil || n != before {
		t.Errorf("Count = %d, %v, want %d", n, err, before)
	}
	if err := tx.Exec("UPDATE users SET created_at = '2000-01-01' WHERE subject = ?", sub).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec("UPDATE users SET is_admin = false WHERE is_admin").Error; err != nil {
		t.Fatal(err)
	}
	if err := PromoteOldest(tx); err != nil {
		t.Fatal(err)
	}
	if ana, _ := users.GetBySubject(ctx, issuer, sub); ana == nil || ana.IsAdmin {
		t.Errorf("promoted %+v", ana)
	}
	var admins int64
	tx.Model(&UserModel{}).Where("is_admin AND email IS NOT NULL").Count(&admins)
	if before > 0 && admins != 1 {
		t.Errorf("%d accounts promoted", admins)
	}
}
