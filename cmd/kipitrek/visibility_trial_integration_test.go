//go:build integration

package main

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"gorm.io/gorm"

	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
	"github.com/kipit-labs/kipitrek/internal/usecase/hike"
)

const trialIssuer = "https://id.example.com"

type trial struct {
	t     *testing.T
	db    *gorm.DB
	hikes *hike.Service
	n     int
}

func newTrial(t *testing.T) *trial {
	db := tempDB(t)
	if err := postgres.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return &trial{t: t, db: db, hikes: hike.NewService(postgres.NewHikeRepository(db), nil, social.NewService(postgres.NewFriendshipRepository(db), time.Now))}
}

func (r *trial) exec(q string, args ...any) {
	r.t.Helper()
	if err := r.db.Exec(q, args...).Error; err != nil {
		r.t.Fatal(q, err)
	}
}

func (r *trial) user(v social.Visibility, account bool) string {
	id := uuid.NewString()
	var email any
	if account {
		email = id + "@x.test"
	}
	r.exec("INSERT INTO users (id, email, name, password_hash, visibility, created_at) VALUES (?, ?, 'U', '', ?, now())", id, email, string(v))
	return id
}

func (r *trial) friend(a, b string) {
	r.exec("INSERT INTO friendships (requester_id, addressee_id, created_at, accepted_at) VALUES (?, ?, now(), now())", a, b)
}

func (r *trial) tag(h, u string, c social.Visibility) {
	r.exec("INSERT INTO hike_participants (hike_id, user_id, created_at, visibility) VALUES (?, ?, now(), NULLIF(?, ''))", h, u, string(c))
}

func (r *trial) hike(owner string, c social.Visibility) string {
	h := &domain.Hike{ID: uuid.New(), UserID: uuid.MustParse(owner), Name: "Hike", CreatedAt: time.Now(),
		Segments: []domain.Segment{{{Lon: 6, Lat: 45}, {Lon: 6.01, Lat: 45.01}}}}
	must(r.t, postgres.NewHikeRepository(r.db).Create(context.Background(), h))
	id := h.ID.String()
	r.exec("UPDATE hikes SET visibility = NULLIF(?, '') WHERE id = ?", string(c), id)
	return id
}

// seen is every (viewer, hike) that shows.
func (r *trial) seen(viewers map[string]string, hikes map[string]string) map[string]bool {
	r.t.Helper()
	out := map[string]bool{}
	for vn, v := range viewers {
		id, _ := uuid.Parse(v)
		for hn, h := range hikes {
			if _, err := r.hikes.Get(context.Background(), id, uuid.MustParse(h)); err == nil {
				out[vn+" sees "+hn] = true
			}
		}
		if id != uuid.Nil {
			feed, err := postgres.NewHikeRepository(r.db).ListFeed(context.Background(), id, nil, 100)
			if err != nil {
				r.t.Fatal(err)
			}
			for _, f := range feed {
				for hn, h := range hikes {
					if f.ID.String() == h {
						out[vn+" is fed "+hn] = true
					}
				}
			}
		}
	}
	return out
}

func (r *trial) noMore(what string, before, after map[string]bool) {
	r.t.Helper()
	for k := range after {
		if !before[k] {
			r.n++
			if r.n < 12 {
				r.t.Errorf("%s: %s, new", what, k)
			}
		}
	}
}

func (r *trial) same(what string, a, b map[string]bool) {
	r.t.Helper()
	r.noMore(what, a, b)
	r.noMore(what+" (lost)", b, a)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

var (
	allV = []social.Visibility{social.VisibilityPrivate, social.VisibilityFriends, social.VisibilityPublic}
	allC = append([]social.Visibility{""}, allV...)
)

type scene struct {
	account, stub, subject string
	viewers, hikes         map[string]string
}

// people is the account of a scene and the person the sync made, alone.
func (r *trial) people(a, stub social.Visibility) scene {
	s := scene{account: r.user(a, true), subject: uuid.NewString(), hikes: map[string]string{}}
	if stub != "" {
		s.stub = r.user(stub, false)
		r.exec("UPDATE users SET kipitid_visibility = visibility WHERE id = ?", s.stub)
		r.exec("INSERT INTO identities (id, user_id, issuer, subject, created_at) VALUES (?, ?, ?, ?, now())", uuid.NewString(), s.stub, trialIssuer, s.subject)
	}
	return s
}

// scene is an account showing at a, tagged on hikes of someone private, and (stub != "") the person the sync made for the
// same subject, tagged on others. The friend is the friend of both: friends made at kipitid do become the account's.
func (r *trial) scene(a, stub social.Visibility) scene {
	s := r.people(a, stub)
	x, friend, stranger := r.user(social.VisibilityPrivate, true), r.user(social.VisibilityPrivate, true), r.user(social.VisibilityPrivate, true)
	r.friend(s.account, friend)
	s.viewers = map[string]string{"nobody": "", "friend": friend, "stranger": stranger}
	for _, c := range allC {
		s.hikes[fmt.Sprintf("own hike capped %q", c)] = r.hike(s.account, c)
		h := r.hike(x, "")
		r.tag(h, s.account, c)
		s.hikes[fmt.Sprintf("hike the account is tagged on capped %q", c)] = h
	}
	if stub != "" {
		r.friend(friend, s.stub)
		for _, c := range allC {
			for _, hc := range []social.Visibility{"", social.VisibilityFriends} {
				h := r.hike(x, hc)
				r.tag(h, s.stub, c)
				s.hikes[fmt.Sprintf("hike capped %q the person is tagged on capped %q", hc, c)] = h
			}
		}
	}
	return s
}

func TestVisibilityTrial(t *testing.T) {
	ctx := context.Background()
	r := newTrial(t)
	acc, p := postgres.NewAccounts(r.db), postgres.NewPeople(r.db, trialIssuer)
	sync := func(s scene, v social.Visibility) {
		t.Helper()
		must(t, p.UpsertUser(ctx, kipitid.User{Subject: s.subject, Name: "U", Visibility: v}))
		if id, err := p.UserID(ctx, s.subject); err != nil || id != s.account {
			t.Fatalf("the sync reached %s, not the account: %v", id, err)
		}
	}
	link := func(s scene) {
		t.Helper()
		i := accounts.ExternalIdentity{UserID: s.account, Issuer: trialIssuer, Subject: s.subject}
		if s.stub != "" {
			must(t, acc.HandOver(ctx, i))
			return
		}
		_, err := acc.LinkOwedIdentity(ctx, i)
		must(t, err)
	}
	admin := r.user(social.VisibilityPrivate, true)
	r.exec("INSERT INTO identities (id, user_id, issuer, subject, created_at) VALUES (?, ?, ?, 'admin', now())", uuid.NewString(), admin, trialIssuer)
	leave := func() { t.Helper(); must(t, acc.Leave(ctx, trialIssuer, admin)) }
	rejoin := func() { t.Helper(); must(t, acc.Rejoin(ctx, trialIssuer)) }
	for _, a := range allV {
		for _, stub := range append([]social.Visibility{""}, allV...) {
			for _, v := range allV {
				name := fmt.Sprintf("account %s, copy %q, kipitid %s", a, stub, v)
				s := r.scene(a, stub)
				before := r.seen(s.viewers, s.hikes)
				link(s)
				r.noMore(name+": link", before, r.seen(s.viewers, s.hikes))
				sync(s, v)
				synced := r.seen(s.viewers, s.hikes)
				r.noMore(name+": first sync", before, synced)
				leave()
				r.same(name+": leave", synced, r.seen(s.viewers, s.hikes))
				// Narrowed meanwhile, then back at kipitid.
				r.exec("UPDATE users SET visibility = 'private' WHERE id = ?", s.account)
				narrowed := r.seen(s.viewers, s.hikes)
				rejoin()
				r.same(name+": rejoin", narrowed, r.seen(s.viewers, s.hikes))
				sync(s, v)
				r.noMore(name+": sync after rejoin", narrowed, r.seen(s.viewers, s.hikes))

				// A choice made here stays whatever kipitid says, and through leaving and coming back.
				for _, own := range allV {
					must(t, acc.ChooseVisibility(ctx, s.account, &own))
					chosen := r.seen(s.viewers, s.hikes)
					for _, w := range allV {
						sync(s, w)
						if got, err := acc.GetUser(ctx, s.account); err != nil || got.Visibility != own {
							t.Fatalf("%s, own %s, then %s: %+v, %v", name, own, w, got, err)
						}
					}
					r.same(fmt.Sprintf("%s, own %s", name, own), chosen, r.seen(s.viewers, s.hikes))
				}
				last := r.seen(s.viewers, s.hikes)
				leave()
				rejoin()
				sync(s, v)
				r.same(name+": own, leave, rejoin, sync", last, r.seen(s.viewers, s.hikes))
				// Same as kipitid: what a sync says, narrower at once.
				must(t, acc.ChooseVisibility(ctx, s.account, nil))
				sync(s, social.VisibilityPrivate)
				var got string
				r.db.Raw("SELECT visibility FROM users WHERE id = ?", s.account).Scan(&got)
				if got != "private" {
					t.Fatalf("%s: following kipitid at private: %s", name, got)
				}
				// Leaving kipitrek alone, with a wider choice made here: the person left follows kipitid's.
				pub := social.VisibilityPublic
				must(t, acc.ChooseVisibility(ctx, s.account, &pub))
				must(t, acc.LeaveUser(ctx, s.account))
				r.db.Raw("SELECT visibility FROM users WHERE id = ?", s.account).Scan(&got)
				if got != "private" {
					t.Fatalf("%s: left with %s", name, got)
				}
			}
		}
	}
}

// The upgrade itself, on every account a server may hold, then the next sync.
func TestVisibilityTrialUpgrade(t *testing.T) {
	ctx := context.Background()
	for _, everSynced := range []bool{true, false} {
		r := newTrial(t)
		p := postgres.NewPeople(r.db, trialIssuer)
		type kase struct {
			name         string
			s            scene
			before       map[string]bool
			v            social.Visibility
			linked, owed bool
		}
		var ks []kase
		if everSynced {
			r.exec("INSERT INTO kipitid_cursors (issuer, epoch, seq) VALUES (?, 'e', 1)", trialIssuer)
		}
		for _, a := range allV {
			for _, v := range allV {
				for _, how := range []string{"synced", "owed", "local"} {
					s := r.scene(a, "")
					if how != "local" {
						r.exec("INSERT INTO identities (id, user_id, issuer, subject, created_at) VALUES (?, ?, ?, ?, now())", uuid.NewString(), s.account, trialIssuer, s.subject)
					}
					if how == "owed" {
						r.exec("UPDATE users SET profile_owed_at = now() WHERE id = ?", s.account)
					}
					ks = append(ks, kase{name: fmt.Sprintf("synced before %v, %s, account %s, kipitid %s", everSynced, how, a, v), s: s, v: v,
						linked: how != "local", owed: how == "owed" || !everSynced, before: r.seen(s.viewers, s.hikes)})
				}
			}
		}
		// As 2.6.0 left the database.
		r.exec("ALTER TABLE users DROP COLUMN kipitid_visibility, DROP COLUMN visibility_from, DROP COLUMN link_visibility, DROP COLUMN avatar_id")
		r.exec("DELETE FROM goose_db_version WHERE version_id >= 6")
		must(t, postgres.Migrate(ctx, r.db))
		for _, k := range ks {
			r.same(k.name+": upgrade", k.before, r.seen(k.s.viewers, k.s.hikes))
			if !k.linked {
				continue
			}
			var vis string
			r.db.Raw("SELECT visibility FROM users WHERE id = ?", k.s.account).Scan(&vis)
			v := k.v
			if !k.owed {
				v = social.Visibility(vis) // its last sync said so already
			}
			must(t, p.UpsertUser(ctx, kipitid.User{Subject: k.s.subject, Name: "U", Visibility: v}))
			r.noMore(k.name+": sync", k.before, r.seen(k.s.viewers, k.s.hikes))
		}
	}
}

// Settling a link takes what the person had at kipitid as the first sync, showing no hike to more people, tags included;
// not over what a sync brought since, which is newer.
func TestVisibilityTrialSettled(t *testing.T) {
	ctx := context.Background()
	r := newTrial(t)
	acc, p := postgres.NewAccounts(r.db), postgres.NewPeople(r.db, trialIssuer)
	for _, a := range allV {
		for _, stub := range allV {
			for _, newer := range append([]social.Visibility{""}, allV...) {
				name := fmt.Sprintf("account %s, copy %s, newer %q", a, stub, newer)
				s := r.scene(a, stub)
				before := r.seen(s.viewers, s.hikes)
				must(t, acc.HandOver(ctx, accounts.ExternalIdentity{UserID: s.account, Issuer: trialIssuer, Subject: s.subject}))
				kipitids := stub
				if newer != "" {
					kipitids = newer
					must(t, p.UpsertUser(ctx, kipitid.User{Subject: s.subject, Name: "U", Visibility: newer}))
				}
				must(t, acc.SettleLink(ctx, s.account))
				want, from := a, "link"
				if a == kipitids {
					from = "kipitid"
				} else if slices.Index(allV, kipitids) < slices.Index(allV, a) {
					want = kipitids
				}
				if got, err := acc.GetUser(ctx, s.account); err != nil || got.Visibility != want || got.KipitidVisibility != kipitids || got.VisibilityFrom != from {
					t.Errorf("%s: %+v, %v; want %s from %s", name, got, err, want, from)
				}
				r.noMore(name, before, r.seen(s.viewers, s.hikes))
			}
		}
	}
}

// A visibility picked here before the link is settled holds.
func TestVisibilityTrialSettledPicked(t *testing.T) {
	ctx := context.Background()
	r := newTrial(t)
	acc := postgres.NewAccounts(r.db)
	for _, a := range allV {
		for _, stub := range allV {
			s := r.people(a, stub)
			must(t, acc.ChooseVisibility(ctx, s.account, &a))
			must(t, acc.HandOver(ctx, accounts.ExternalIdentity{UserID: s.account, Issuer: trialIssuer, Subject: s.subject}))
			must(t, acc.SettleLink(ctx, s.account))
			if got, err := acc.GetUser(ctx, s.account); err != nil || got.Visibility != a || got.KipitidVisibility != stub || got.VisibilityFrom != "app" {
				t.Errorf("picked %s, copy %s: %+v, %v", a, stub, got, err)
			}
		}
	}
}

// Settling while a sync writes the account waits for it, and leaves what it wrote: the newer one.
func TestSettleLinkWaitsForTheSync(t *testing.T) {
	ctx := context.Background()
	r := newTrial(t)
	acc := postgres.NewAccounts(r.db)
	s := r.people(social.VisibilityPublic, social.VisibilityPublic)
	must(t, acc.HandOver(ctx, accounts.ExternalIdentity{UserID: s.account, Issuer: trialIssuer, Subject: s.subject}))
	sync := r.db.Begin()
	must(t, postgres.NewPeople(sync, trialIssuer).UpsertUser(ctx, kipitid.User{Subject: s.subject, Name: "U", Visibility: social.VisibilityPrivate}))
	done := make(chan error, 1)
	go func() { done <- acc.SettleLink(ctx, s.account) }()
	select {
	case err := <-done:
		t.Errorf("settled during the sync: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	must(t, sync.Commit().Error)
	must(t, <-done)
	if got, err := acc.GetUser(ctx, s.account); err != nil || got.Visibility != social.VisibilityPrivate || got.KipitidVisibility != social.VisibilityPrivate || got.LinkOwed {
		t.Errorf("%+v, %v", got, err)
	}
}

// Accounts linked with 2.7.0, which didn't keep what the person had, get it from a snapshot at the next sync; not while a
// link is still owed, whose friendships a snapshot would drop.
func TestMigrateLinkedWith270(t *testing.T) {
	ctx := context.Background()
	for _, owed := range []bool{false, true} {
		r := newTrial(t)
		p := postgres.NewPeople(r.db, trialIssuer)
		s := r.people(social.VisibilityPublic, "")
		r.exec("INSERT INTO identities (id, user_id, issuer, subject, created_at) VALUES (?, ?, ?, ?, now())", uuid.NewString(), s.account, trialIssuer, s.subject)
		must(t, p.SetCursor(ctx, kipitid.Cursor{Epoch: "e", Seq: 7}))
		if owed {
			r.exec("UPDATE users SET import_owed_at = now() WHERE id = ?", s.account)
		}
		r.exec("ALTER TABLE users DROP COLUMN link_visibility, DROP COLUMN avatar_id")
		r.exec("DELETE FROM goose_db_version WHERE version_id >= 7")
		must(t, postgres.Migrate(ctx, r.db))
		want := kipitid.Cursor{Seq: 7}
		if owed {
			want.Epoch = "e"
		}
		if got, err := p.Cursor(ctx); err != nil || got != want {
			t.Errorf("owed %v: %+v, %v", owed, got, err)
		}
	}
}

// After a link, for every run of three choices at kipitid: an account that kept its own only gets stricter, one that
// agreed with kipitid follows it, and a choice made here before the first sync holds. What shows at each is
// TestVisibilityTrial's.
func TestVisibilityTrialKept(t *testing.T) {
	ctx := context.Background()
	r := newTrial(t)
	acc, p := postgres.NewAccounts(r.db), postgres.NewPeople(r.db, trialIssuer)
	rank := map[social.Visibility]int{social.VisibilityPrivate: 0, social.VisibilityFriends: 1, social.VisibilityPublic: 2}
	for _, a := range allV {
		for _, stub := range append([]social.Visibility{""}, allV...) {
			for _, chosen := range []bool{false, true} {
				for _, first := range allV {
					for _, second := range allV {
						for _, third := range allV {
							s := r.people(a, stub)
							i := accounts.ExternalIdentity{UserID: s.account, Issuer: trialIssuer, Subject: s.subject}
							if stub != "" {
								must(t, acc.HandOver(ctx, i))
							} else if _, err := acc.LinkOwedIdentity(ctx, i); err != nil {
								t.Fatal(err)
							}
							if chosen {
								must(t, acc.ChooseVisibility(ctx, s.account, &a))
							}
							want, from := a, "link"
							if chosen {
								from = "app"
							} else if a == first {
								from = "kipitid"
							}
							for _, v := range []social.Visibility{first, second, third} {
								must(t, p.UpsertUser(ctx, kipitid.User{Subject: s.subject, Name: "U", Visibility: v}))
								if from == "kipitid" || from == "link" && rank[v] < rank[want] {
									want = v
								}
								name := fmt.Sprintf("account %s (chosen %v), copy %q, kipitid %s, %s, %s: at %s", a, chosen, stub, first, second, third, v)
								var got struct{ Visibility, KipitidVisibility, VisibilityFrom string }
								must(t, r.db.Raw("SELECT visibility, kipitid_visibility, visibility_from FROM users WHERE id = ?", s.account).Scan(&got).Error)
								if got.Visibility != string(want) || got.VisibilityFrom != from || got.KipitidVisibility != string(v) {
									t.Fatalf("%s: %+v, want %s from %s", name, got, want, from)
								}
							}
						}
					}
				}
			}
		}
	}
}
