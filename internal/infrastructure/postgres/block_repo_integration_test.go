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

// The rules of blocks themselves are socialtest.Run's and RunInteractions'; what they hide over the API is
// TestAPIBlocks' (cmd/kipitrek). These are kipitrek's own: hikes with several people, and people merged.

// blockOf is the block that makes viewer relate to other as rel, blocked or hidden.
func blockOf(rel social.Relation, viewer, other string) social.Block {
	if rel == social.RelationHidden {
		viewer, other = other, viewer
	}
	return social.Block{BlockerID: viewer, BlockedID: other, CreatedAt: time.Now()}
}

func block(t *testing.T, db *gorm.DB, blocker, blocked string) {
	t.Helper()
	if err := NewFriendshipRepository(db).CreateBlock(context.Background(), blockOf(social.RelationBlocked, blocker, blocked)); err != nil {
		t.Fatal(err)
	}
}

// blocksOf is who user blocked and who blocked them, "name>name", sorted.
func blocksOf(t *testing.T, db *gorm.DB, user string) []string {
	t.Helper()
	var out []string
	if err := db.Raw(`SELECT a.name || '>' || b.name FROM blocks JOIN users a ON a.id = blocker_id JOIN users b ON b.id = blocked_id
		WHERE ? IN (blocker_id, blocked_id)`, user).Scan(&out).Error; err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func TestBlockIDs(t *testing.T) {
	db, newPerson := socialDB(t)
	ctx := context.Background()
	repo, ana := NewFriendshipRepository(db), newPerson("Ana", social.VisibilityPublic)
	for _, id := range []string{uuid.NewString(), "nonsense"} {
		if err := repo.CreateBlock(ctx, social.Block{BlockerID: ana, BlockedID: id, CreatedAt: time.Now()}); !errors.Is(err, social.ErrNotFound) {
			t.Errorf("blocking %s: %v", id, err)
		}
		if a, b, err := repo.BlocksBetween(ctx, ana, id); a || b || err != nil {
			t.Errorf("blocks with %s: %v, %v, %v", id, a, b, err)
		}
	}
}

// Of a hike, owner's with tagged on it: a block between a viewer and the owner hides it on tagged's page too, one
// between the viewer and tagged hides tagged's name, and nothing is hidden from a viewer who is on it.
func TestBlockedHikes(t *testing.T) {
	db, newPerson := socialDB(t)
	ctx := context.Background()
	hikes := NewHikeRepository(db)
	for _, c := range []struct {
		name          string
		block, on     bool // between viewer and owner, or tagged; the viewer is on the hike
		withOwner     bool
		listed, named bool
	}{
		{name: "none", listed: true, named: true},
		{name: "with the owner", block: true, withOwner: true},
		{name: "with someone tagged", block: true, listed: true},
		{name: "with the owner, on it", block: true, withOwner: true, on: true, listed: true, named: true},
		{name: "with someone tagged, on it", block: true, on: true, listed: true, named: true},
	} {
		for _, rel := range []social.Relation{social.RelationBlocked, social.RelationHidden} {
			owner, tagged, viewer := newPerson("Owner", social.VisibilityPublic), newPerson("Tagged", social.VisibilityPublic), newPerson("Viewer", social.VisibilityPrivate)
			h := newHike(t, db, owner)
			tag(t, db, h, tagged)
			if c.on {
				tag(t, db, h, viewer)
			}
			if c.block {
				other := tagged
				if c.withOwner {
					other = owner
				}
				b := blockOf(rel, viewer, other)
				block(t, db, b.BlockerID, b.BlockedID)
			}
			me := uuid.MustParse(viewer)
			list, err := hikes.ListByUser(ctx, me, uuid.MustParse(tagged), social.Visibilities)
			if err != nil || (len(list) == 1) != c.listed {
				t.Fatalf("block %s (%s): %d hikes listed, %v", c.name, rel, len(list), err)
			}
			tracks, err := hikes.ListTracks(ctx, me, uuid.MustParse(tagged), social.Visibilities, 0)
			if err != nil || (len(tracks) == 1) != c.listed {
				t.Errorf("block %s (%s): %d tracks, %v", c.name, rel, len(tracks), err)
			}
			if !c.listed {
				continue
			}
			ps, err := hikes.ListParticipants(ctx, me, uuid.MustParse(h))
			if err != nil {
				t.Fatal(err)
			}
			for from, ps := range map[string][]domain.User{"the list": list[0].Participants, "the hike": ps} {
				if named := slices.ContainsFunc(ps, func(u domain.User) bool { return u.ID == tagged }); named != c.named {
					t.Errorf("block %s (%s): tagged named in %s: %v", c.name, rel, from, named)
				}
			}
		}
	}
}

// Merging the person kipitid's sync made into an account moves their blocks, both ways, ends the friendships they
// forbid, and brings their picture; leaving kipitrek keeps them blocked.
func TestBlocksOfMergedPeople(t *testing.T) {
	ctx := context.Background()
	p, issuer := people(t)
	users, friends := NewAccounts(p.db), NewFriendshipRepository(p.db)
	dee := newAccount(t, p.db, domain.User{Account: accounts.Account{PasswordHash: "hash", Name: "Dee"}})
	pers, x, y, z, w := p.person(t, "Dee"), p.person(t, "X"), p.person(t, "Y"), p.person(t, "Z"), p.person(t, "W")
	if err := p.UpsertUser(ctx, client.User{Subject: pers.Subject, Name: "Dee", Picture: "v1"}); err != nil {
		t.Fatal(err)
	}
	block(t, p.db, pers.ID, x.ID)
	block(t, p.db, y.ID, pers.ID)
	block(t, p.db, pers.ID, dee.ID) // themselves, from before: nothing to keep
	block(t, p.db, dee.ID, w.ID)
	befriend(t, friends, dee.ID, x.ID, true)
	befriend(t, friends, dee.ID, y.ID, false) // asking who blocked them: only they see it
	befriend(t, friends, dee.ID, z.ID, true)
	if err := users.HandOver(ctx, accounts.ExternalIdentity{UserID: dee.ID, Issuer: issuer, Subject: pers.Subject}); err != nil {
		t.Fatal(err)
	}
	want := []string{"Dee>W", "Dee>X", "Y>Dee"}
	if got := blocksOf(t, p.db, dee.ID); !slices.Equal(got, want) {
		t.Errorf("merged, blocks = %v, want %v", got, want)
	}
	if got := relations(t, friends, dee.ID); len(got) != 2 || got["Y"] != social.RelationOutgoing || got["Z"] != social.RelationFriends {
		t.Errorf("merged, connections = %v", got)
	}
	if u := p.user(t, pers.Subject); u.ID != dee.ID || u.Picture != "v1" || u.AvatarID != pers.Subject {
		t.Errorf("merged into %+v", u)
	}

	// An account made here blocked her too: gone from kipitrek, she stays blocked; the one she blocked is hers to lose.
	loc, foe := newAccount(t, p.db, domain.User{Account: accounts.Account{Name: "Loc"}}), newAccount(t, p.db, domain.User{Account: accounts.Account{Name: "Foe"}})
	block(t, p.db, loc.ID, dee.ID)
	block(t, p.db, dee.ID, foe.ID)
	if err := users.LeaveUser(ctx, dee.ID); err != nil {
		t.Fatal(err)
	}
	want = []string{"Dee>W", "Dee>X", "Loc>Dee", "Y>Dee"}
	if got := blocksOf(t, p.db, dee.ID); !slices.Equal(got, want) {
		t.Errorf("left, blocks = %v, want %v", got, want)
	}
	if u := p.user(t, pers.Subject); u.Picture != "v1" || u.AvatarID != pers.Subject {
		t.Errorf("left with picture %q, avatar id %q", u.Picture, u.AvatarID)
	}
}

// Leaving kipitid keeps the blocks, those of the person beside an account that never linked included, and no picture:
// kipitid had them. Its sync writes no block after.
func TestLeaveKeepsBlocks(t *testing.T) {
	l := newLeft(t)
	ctx := t.Context()
	l.must(t, l.p.UpsertUser(ctx, client.User{Subject: "ana", Name: "ana", Picture: "v1"}))
	block(t, l.db, l.ana, l.bo)
	l.must(t, l.a.Leave(ctx, contractIssuer, l.ana))
	if ana, err := l.a.GetUser(ctx, l.ana); err != nil || ana.Picture != "" || ana.AvatarID != "" {
		t.Errorf("ana left with %+v, %v", ana, err)
	}
	synced := SyncedFriendships{l.friends}
	if err := synced.CreateBlock(ctx, blockOf(social.RelationBlocked, l.bo, l.ana)); !errors.Is(err, accounts.ErrLeftKipitid) {
		t.Errorf("a block synced after leaving: %v", err)
	}
	if err := synced.DeleteBlock(ctx, l.ana, l.bo); !errors.Is(err, accounts.ErrLeftKipitid) {
		t.Errorf("a block lifted by the sync after leaving: %v", err)
	}

	l.must(t, l.a.UpdatePassword(ctx, l.bo, "hash"))
	l.must(t, l.a.Rejoin(ctx, contractIssuer))
	beside, cy := l.pull(t, "bo", social.VisibilityPublic), l.pull(t, "cy", social.VisibilityPublic)
	l.must(t, synced.CreateBlock(ctx, blockOf(social.RelationBlocked, cy, beside)))
	l.befriend(t, l.bo, cy, true)
	l.must(t, l.a.Leave(ctx, contractIssuer, l.ana))
	if got, want := blocksOf(t, l.db, l.bo), []string{"ana>bo", "cy>bo"}; !slices.Equal(got, want) {
		t.Errorf("bo's blocks = %v, want %v", got, want)
	}
	if got := relations(t, l.friends, l.bo); len(got) != 0 {
		t.Errorf("bo's connections = %v", got)
	}
}
