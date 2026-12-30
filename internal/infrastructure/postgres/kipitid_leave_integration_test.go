//go:build integration

package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// accountstest.RunKipitid is the contract of Leave, Left and Rejoin (accounts_integration_test.go); these are
// kipitrek's own.

// left is a store of the test's own, connected to kipitid: Ana and Bo signed in from there.
type left struct {
	db      *gorm.DB
	a       *Accounts
	p       *People
	friends *FriendshipRepository
	ana, bo string
}

func newLeft(t *testing.T) *left {
	t.Helper()
	db := tempDB(t)
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	l := &left{db: db, a: NewAccounts(db), p: NewPeople(db, contractIssuer), friends: NewFriendshipRepository(db)}
	l.ana, l.bo = l.account(t, "ana"), l.account(t, "bo")
	return l
}

func (l *left) account(t *testing.T, name string) string {
	t.Helper()
	u, err := l.a.CreateExternalUser(t.Context(), domain.User{Account: accounts.Account{Email: name + "@b.c", Name: name},
		Visibility: social.VisibilityFriends}, accounts.ExternalIdentity{Issuer: contractIssuer, Subject: name})
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func (l *left) pull(t *testing.T, name string, v social.Visibility) string {
	t.Helper()
	if err := l.p.UpsertUser(t.Context(), client.User{Subject: name, Name: name, Visibility: v}); err != nil {
		t.Fatal(err)
	}
	return l.p.user(t, name).ID
}

func (l *left) befriend(t *testing.T, from, to string, accepted bool) {
	t.Helper()
	err := l.friends.CreateFriendship(t.Context(), social.Friendship{RequesterID: from, AddresseeID: to, CreatedAt: time.Now()})
	if err == nil && accepted {
		err = l.friends.AcceptFriendship(t.Context(), from, to, time.Now())
	}
	if err != nil {
		t.Fatal(err)
	}
}

func (l *left) must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Once the app left kipitid, no write of its sync gets in, friendships included, while the app's own friends work on.
func TestSyncAfterLeaving(t *testing.T) {
	l := newLeft(t)
	ctx := t.Context()
	synced := SyncedFriendships{l.friends}
	asked := social.Friendship{RequesterID: l.ana, AddresseeID: l.bo, CreatedAt: time.Now()}
	l.must(t, synced.CreateFriendship(ctx, asked))
	session := newSession(t, l.db, newAccount(t, l.db, domain.User{}).ID, "", time.Now())
	l.must(t, l.a.Leave(ctx, contractIssuer, l.ana))
	for what, err := range map[string]error{
		"UpsertUser":       l.p.UpsertUser(ctx, client.User{Subject: "cy", Name: "Cy"}),
		"DeleteUser":       l.p.DeleteUser(ctx, "bo"),
		"RevokeSessions":   l.p.RevokeSessions(ctx, "bo", "", time.Now()),
		"SetCursor":        l.p.SetCursor(ctx, client.Cursor{Epoch: "e", Seq: 1}),
		"CreateFriendship": synced.CreateFriendship(ctx, asked),
		"AcceptFriendship": synced.AcceptFriendship(ctx, l.ana, l.bo, time.Now()),
		"DeleteFriendship": synced.DeleteFriendship(ctx, l.ana, l.bo),
	} {
		if !errors.Is(err, accounts.ErrLeftKipitid) {
			t.Errorf("%s after leaving: %v", what, err)
		}
	}
	l.must(t, l.friends.AcceptFriendship(ctx, l.ana, l.bo, time.Now()))
	if _, err := l.a.GetSession(ctx, session); err != nil {
		t.Errorf("the session of an account of the app's own: %v", err)
	}
	// What is kept of kipitid is no way in: Bo's password can't be lost for it.
	l.must(t, l.a.UpdatePassword(ctx, l.bo, "hash"))
	l.must(t, l.a.Rejoin(ctx, contractIssuer))
	if i, err := l.a.GetIdentity(ctx, accounts.LeftIssuer(contractIssuer), "bo"); err != nil || i.UserID != l.bo {
		t.Errorf("bo, with a password, went back by himself: %+v, %v", i, err)
	}
	google, err := l.a.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: l.bo, Issuer: "https://other.example.com", Subject: "bo"})
	l.must(t, err)
	l.must(t, l.a.UpdatePassword(ctx, l.bo, ""))
	if _, err := l.a.UnlinkIdentity(ctx, l.bo, google.ID); !errors.Is(err, accounts.ErrConflict) {
		t.Errorf("unlinked the last way in: %v", err)
	}
}

// waiting is once a query of db's waits for a lock.
func waiting(t *testing.T, db *gorm.DB) {
	t.Helper()
	waitingFor(t, db, "SELECT count(*) FROM pg_locks l JOIN pg_class c ON c.oid = l.relation WHERE c.relname = 'kipitid_cursors' AND NOT l.granted")
}

// waitingFor is once count, a query counting those that wait, finds one.
func waitingFor(t *testing.T, db *gorm.DB, count string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		var n int
		if err := db.Raw(count).Scan(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
	}
	t.Fatal("nothing waits")
}

// A leave waits for the sync's write under way, and takes what it wrote; the writes and the sign-ins that come during
// the leave wait for it, and see it: neither slips past the other.
func TestLeaveAndSyncTakeTurns(t *testing.T) {
	l := newLeft(t)
	ctx := t.Context()
	writing, write, done := make(chan struct{}), make(chan struct{}), make(chan error, 2)
	go func() {
		done <- synced(ctx, l.db, func(tx *gorm.DB) error {
			close(writing)
			<-write
			return tx.Save(&KipitidCursorModel{Issuer: contractIssuer, Epoch: "e", Seq: 1}).Error
		})
	}()
	<-writing
	go func() { done <- l.a.Leave(ctx, contractIssuer, l.ana) }()
	waiting(t, l.db)
	close(write)
	for range 2 {
		l.must(t, <-done)
	}
	if c, err := l.p.Cursor(ctx); err != nil || c != (client.Cursor{}) {
		t.Errorf("the sync's cursor after the leave: %+v, %v", c, err)
	}

	l.must(t, l.a.Rejoin(ctx, contractIssuer))
	leaving := l.db.Begin()
	defer leaving.Rollback()
	l.must(t, NewAccounts(leaving).Leave(ctx, contractIssuer, l.ana))
	go func() { done <- l.p.UpsertUser(context.WithoutCancel(ctx), client.User{Subject: "cy", Name: "Cy"}) }()
	waiting(t, l.db)
	l.must(t, leaving.Commit().Error)
	if err := <-done; !errors.Is(err, accounts.ErrLeftKipitid) {
		t.Errorf("a write that waited for the leave: %v", err)
	}
	if left, err := l.a.Left(ctx); !left || err != nil {
		t.Errorf("left: %v, %v", left, err)
	}
}

// Bo has a password since the app left, and never linked once it came back: kipitid's sync made him again beside his
// account. Leaving again makes them one, showing nothing of his, nor of others through him, to anyone new.
func TestLeaveAgainTakesWhoeverNeverLinked(t *testing.T) {
	l := newLeft(t)
	ctx := t.Context()
	l.must(t, l.a.Leave(ctx, contractIssuer, l.ana))
	l.must(t, l.a.UpdatePassword(ctx, l.bo, "hash"))
	fay := newAccount(t, l.db, domain.User{}).ID
	l.befriend(t, l.bo, fay, true)
	l.must(t, l.a.Rejoin(ctx, contractIssuer))

	beside := l.pull(t, "bo", social.VisibilityPublic)
	if beside == l.bo {
		t.Fatal("bo went back by himself")
	}
	cy, di, eve := l.pull(t, "cy", social.VisibilityPublic), l.pull(t, "di", social.VisibilityPublic), l.pull(t, "eve", social.VisibilityPublic)
	l.befriend(t, cy, beside, true)
	l.befriend(t, beside, di, false)
	l.befriend(t, eve, beside, false)
	l.befriend(t, beside, fay, false) // friends with his account already
	hike := newHike(t, l.db, cy)
	tag(t, l.db, hike, beside)
	l.must(t, l.p.UpsertUser(ctx, client.User{Subject: "di", Name: "di", Visibility: social.VisibilityPublic, Banned: true}))

	l.must(t, l.a.Leave(ctx, contractIssuer, l.ana))
	if _, err := l.a.GetUser(ctx, beside); !errors.Is(err, accounts.ErrNotFound) {
		t.Errorf("the person beside bo: %v", err)
	}
	if bo, err := l.a.GetUser(ctx, l.bo); err != nil || bo.Visibility != social.VisibilityFriends || bo.PasswordHash != "hash" || bo.BannedAt != nil {
		t.Errorf("bo is %+v, %v", bo, err)
	}
	cs, err := l.friends.ListConnections(ctx, l.bo)
	l.must(t, err)
	got := map[string]social.Relation{}
	for _, c := range cs {
		got[c.Person.ID] = c.Relation
	}
	// Cy asks again: bo's friends-only hikes don't show to them until he accepts.
	for id, want := range map[string]social.Relation{fay: social.RelationFriends, cy: social.RelationIncoming, di: social.RelationOutgoing, eve: social.RelationIncoming} {
		if got[id] != want {
			t.Errorf("bo and %s: %q, want %q", id, got[id], want)
		}
	}
	if v := tagVisibility(t, l.p, hike, l.bo); len(got) != 4 || v != social.VisibilityPrivate {
		t.Errorf("%d connections, the tag shows the hike to %q", len(got), v)
	}
}

// Someone banned at kipitid, beside an account of theirs that never linked, can't be the admin named; and an account
// made as the app left, whose subject is another's kept, doesn't keep it from connecting again.
func TestLeaveBannedBesideAndRaced(t *testing.T) {
	l := newLeft(t)
	ctx := t.Context()
	l.must(t, l.a.Leave(ctx, contractIssuer, l.ana))
	l.must(t, l.a.UpdatePassword(ctx, l.bo, "hash"))
	raced := newAccount(t, l.db, domain.User{}).ID
	if _, err := l.a.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: raced, Issuer: contractIssuer, Subject: "ana"}); err != nil {
		t.Fatal(err)
	}
	l.must(t, l.a.Rejoin(ctx, contractIssuer))
	if i, err := l.a.GetIdentity(ctx, contractIssuer, "ana"); err != nil || i.UserID != raced {
		t.Errorf("ana's subject is %+v, %v", i, err)
	}
	l.must(t, l.p.UpsertUser(ctx, client.User{Subject: "bo", Name: "bo", Banned: true}))
	if err := l.a.Leave(ctx, contractIssuer, l.bo); !errors.Is(err, accounts.ErrConflict) {
		t.Errorf("leaving with someone banned at kipitid: %v", err)
	}
	if left, err := l.a.Left(ctx); left || err != nil {
		t.Errorf("a refused leave left: %v, %v", left, err)
	}
	l.must(t, l.a.Leave(ctx, contractIssuer, l.ana))
	if bo, err := l.a.GetUser(ctx, l.bo); err != nil || bo.BannedAt == nil {
		t.Errorf("bo, banned at kipitid, is %+v, %v", bo, err)
	}
}

// Ending an account's sessions as the app leaves ends its agents too, and coming back shows its hikes to no one new, those
// made meanwhile included.
func TestLeaveAgentsAndVisibility(t *testing.T) {
	l := newLeft(t)
	ctx := t.Context()
	l.pull(t, "bo", social.VisibilityFriends)
	for _, id := range []string{l.ana, l.bo} {
		l.must(t, l.db.Exec("INSERT INTO agents (id, user_id, client_id, name, host, scopes, created_at, expires_at) VALUES (?, ?, 'c', 'n', 'h', '', now(), now())", uuid.New(), id).Error)
	}
	l.must(t, l.a.Leave(ctx, contractIssuer, l.ana))
	var agents int
	l.must(t, l.db.Raw("SELECT count(*) FROM agents").Scan(&agents).Error)
	if bo, err := l.a.GetUser(ctx, l.bo); agents != 0 || err != nil || bo.KipitidVisibility != "" {
		t.Errorf("%d agents left, bo is %+v, %v", agents, bo, err)
	}
	l.must(t, l.a.Rejoin(ctx, contractIssuer))
	l.pull(t, "bo", social.VisibilityPublic)
	if bo, err := l.a.GetUser(ctx, l.bo); err != nil || bo.Visibility != social.VisibilityFriends || bo.VisibilityFrom != "link" {
		t.Errorf("back, bo is %+v, %v", bo, err)
	}
	if ids := []string{l.p.user(t, "ana").ID, l.p.user(t, "bo").ID}; !slices.Equal(ids, []string{l.ana, l.bo}) {
		t.Errorf("back as %v", ids)
	}
}
