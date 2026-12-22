package postgres

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"gorm.io/gorm"
)

// sessionRow is a sessions row; amr is space-separated.
type sessionRow struct {
	ID          string     `gorm:"column:id"`
	TokenHash   string     `gorm:"column:token_hash"`
	UserID      uuid.UUID  `gorm:"column:user_id"`
	UserAgent   string     `gorm:"column:user_agent"`
	IP          string     `gorm:"column:ip"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
	LastUsedAt  time.Time  `gorm:"column:last_used_at"`
	ExpiresAt   time.Time  `gorm:"column:expires_at"`
	AMR         string     `gorm:"column:amr"`
	MFAAt       *time.Time `gorm:"column:mfa_at"`
	ConfirmedAt *time.Time `gorm:"column:confirmed_at"`
	IDToken     string     `gorm:"column:id_token"`
	SID         string     `gorm:"column:sid"`
	Admin       bool       `gorm:"column:admin"`
}

func (r sessionRow) domain() accounts.Session {
	return accounts.Session{ID: r.ID, TokenHash: r.TokenHash, UserID: r.UserID.String(), UserAgent: r.UserAgent,
		IP: r.IP, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, ExpiresAt: r.ExpiresAt, AMR: strings.Fields(r.AMR),
		MFAAt: r.MFAAt, ConfirmedAt: r.ConfirmedAt, IDToken: r.IDToken, SID: r.SID, Admin: r.Admin}
}

func (a *Accounts) CreateSession(ctx context.Context, s accounts.Session) error {
	user, err := uid(s.UserID)
	if err != nil {
		return err
	}
	return mapErr(a.db.WithContext(ctx).Exec(`INSERT INTO sessions (id, token_hash, user_id, user_agent, ip, created_at,
		last_used_at, expires_at, amr, mfa_at, confirmed_at, id_token, sid, admin) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.TokenHash, user, s.UserAgent, s.IP, s.CreatedAt, s.LastUsedAt, s.ExpiresAt, strings.Join(s.AMR, " "), s.MFAAt,
		s.ConfirmedAt, s.IDToken, s.SID, s.Admin).Error)
}

func (a *Accounts) GetSession(ctx context.Context, tokenHash string) (accounts.Session, error) {
	var rows []sessionRow
	if err := a.db.WithContext(ctx).Raw("SELECT * FROM sessions WHERE token_hash = ? AND expires_at > now()", tokenHash).
		Scan(&rows).Error; err != nil {
		return accounts.Session{}, err
	}
	if len(rows) == 0 {
		return accounts.Session{}, errNotFound
	}
	return rows[0].domain(), nil
}

func (a *Accounts) TouchSession(ctx context.Context, tokenHash string, at time.Time, ip string) error {
	return changed(a.db.WithContext(ctx).Exec("UPDATE sessions SET last_used_at = ?, ip = ? WHERE token_hash = ?", at, ip, tokenHash))
}

func (a *Accounts) ListSessions(ctx context.Context, userID string) ([]accounts.Session, error) {
	user, ok := parsed(userID)
	if !ok {
		return nil, nil
	}
	var rows []sessionRow
	if err := a.db.WithContext(ctx).Raw(`SELECT * FROM sessions WHERE user_id = ? AND expires_at > now()
		ORDER BY last_used_at DESC, id DESC`, user).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]accounts.Session, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, nil
}

func (a *Accounts) DeleteSession(ctx context.Context, tokenHash string) error {
	return a.db.WithContext(ctx).Exec("DELETE FROM sessions WHERE token_hash = ?", tokenHash).Error
}

func (a *Accounts) ExpireSession(ctx context.Context, tokenHash string) error {
	return a.DeleteSession(ctx, tokenHash)
}

func (a *Accounts) DeleteSessionByID(ctx context.Context, userID, id string) error {
	user, err := uid(userID)
	if err != nil {
		return err
	}
	return changed(a.db.WithContext(ctx).Exec("DELETE FROM sessions WHERE user_id = ? AND id = ?", user, id))
}

func (a *Accounts) DeleteUserSessions(ctx context.Context, userID, keepTokenHash string) error {
	user, ok := parsed(userID)
	if !ok {
		return nil
	}
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?", user, keepTokenHash).Error; err != nil {
			return err
		}
		return tx.Exec("DELETE FROM agents WHERE user_id = ?", user).Error
	})
}

func (a *Accounts) DeleteExpiredSessions(ctx context.Context) error {
	return a.db.WithContext(ctx).Exec("DELETE FROM sessions WHERE expires_at <= now()").Error
}

func (a *Accounts) SetSessionMFA(ctx context.Context, tokenHash string, amr []string, at time.Time) error {
	return changed(a.db.WithContext(ctx).Exec("UPDATE sessions SET amr = ?, mfa_at = ? WHERE token_hash = ?",
		strings.Join(amr, " "), at, tokenHash))
}

func (a *Accounts) SetSessionConfirmed(ctx context.Context, tokenHash string, at time.Time) error {
	return changed(a.db.WithContext(ctx).Exec("UPDATE sessions SET confirmed_at = ? WHERE token_hash = ?", at, tokenHash))
}
