package postgres

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

type auditRow struct {
	ID        int64     `gorm:"column:id"`
	At        time.Time `gorm:"column:at"`
	Kind      string    `gorm:"column:kind"`
	Email     string    `gorm:"column:email"`
	Actor     string    `gorm:"column:actor"`
	IP        string    `gorm:"column:ip"`
	Net       string    `gorm:"column:net"`
	UserAgent string    `gorm:"column:user_agent"`
	Detail    string    `gorm:"column:detail"`
}

func (a *Accounts) Record(ctx context.Context, e accounts.AuditEvent) error {
	return a.db.WithContext(ctx).Exec(`INSERT INTO audit_events (at, kind, email, actor, ip, net, user_agent, detail)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, e.At, string(e.Kind), e.Email, e.Actor, e.IP, e.Net, e.UserAgent, e.Detail).Error
}

func (a *Accounts) PruneAudit(ctx context.Context, before time.Time) error {
	kinds := make([]string, len(accounts.SignInKinds))
	for i, k := range accounts.SignInKinds {
		kinds[i] = string(k)
	}
	return a.db.WithContext(ctx).Exec(`DELETE FROM audit_events AS audit WHERE at < ? AND NOT (kind IN ? AND email IN (SELECT email FROM users)
		AND at = (SELECT max(at) FROM audit_events AS last WHERE last.email = audit.email AND last.kind IN ?))`, before, kinds, kinds).Error
}

// cursorID is the event id a page cursor names; false for one this store never gave, before which there is nothing.
func cursorID(before string) (int64, bool) {
	id, err := strconv.ParseInt(before, 10, 64)
	return id, err == nil
}

// likeEscape makes text match itself in a LIKE pattern.
var likeEscape = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

func (a *Accounts) ListAudit(ctx context.Context, f accounts.AuditFilter, before string, limit int) ([]accounts.AuditEvent, error) {
	q := a.db.WithContext(ctx).Table("audit_events").Order("id DESC").Limit(limit)
	if before != "" {
		id, ok := cursorID(before)
		if !ok {
			return []accounts.AuditEvent{}, nil
		}
		q = q.Where("id < ?", id)
	}
	if len(f.Kinds) > 0 {
		kinds := make([]string, len(f.Kinds))
		for i, k := range f.Kinds {
			kinds[i] = string(k)
		}
		q = q.Where("kind IN ?", kinds)
	}
	if f.Email != "" {
		q = q.Where("lower(email) = lower(?)", f.Email)
	}
	if f.Actor != "" {
		q = q.Where("lower(actor) = lower(?)", f.Actor)
	}
	if f.Net != "" {
		q = q.Where("net = ?", f.Net)
	}
	if !f.From.IsZero() {
		q = q.Where("at >= ?", f.From)
	}
	if !f.To.IsZero() {
		q = q.Where("at <= ?", f.To)
	}
	if f.Q != "" {
		// shortcut: ILIKE '%…%' reads every row the other filters leave; index it (pg_trgm), or keep the log
		// for less time, when it gets big.
		like := "%" + likeEscape.Replace(f.Q) + "%"
		q = q.Where("(email ILIKE ? OR actor ILIKE ? OR detail ILIKE ? OR ip ILIKE ? OR user_agent ILIKE ?)", like, like, like, like, like)
	}
	var rows []auditRow
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]accounts.AuditEvent, len(rows))
	for i, r := range rows {
		out[i] = accounts.AuditEvent{ID: strconv.FormatInt(r.ID, 10), At: r.At, Kind: accounts.AuditKind(r.Kind), Email: r.Email,
			Actor: r.Actor, IP: r.IP, Net: r.Net, UserAgent: r.UserAgent, Detail: r.Detail}
	}
	return out, nil
}

func (a *Accounts) Failures(ctx context.Context, kind accounts.AuditKind, email, net string, since time.Time) (int, error) {
	resets := []string{string(accounts.AuditSignIn), string(accounts.AuditPasswordReset), string(accounts.AuditPasswordChanged)}
	if kind == accounts.AuditMFAFailed {
		resets = resets[:1]
	}
	q := a.db.WithContext(ctx).Table("audit_events").Where("email = ? AND kind = ? AND at > ?", email, string(kind), since).
		Where("at > COALESCE((SELECT max(at) FROM audit_events WHERE email = ? AND kind IN ?), '-infinity')", email, resets)
	if net != "" {
		q = q.Where("net = ?", net)
	}
	var n int64
	err := q.Count(&n).Error
	return int(n), err
}
