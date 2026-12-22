package postgres

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"gorm.io/gorm"
)

var _ accounts.AgentRepo = (*Accounts)(nil)

// agentRow is an agents row; scopes is space-separated.
type agentRow struct {
	ID         string     `gorm:"column:id"`
	UserID     uuid.UUID  `gorm:"column:user_id"`
	ClientID   string     `gorm:"column:client_id"`
	Name       string     `gorm:"column:name"`
	Host       string     `gorm:"column:host"`
	Scopes     string     `gorm:"column:scopes"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
	LastUsedAt *time.Time `gorm:"column:last_used_at"`
	ExpiresAt  time.Time  `gorm:"column:expires_at"`
}

func (r agentRow) domain() accounts.Agent {
	return accounts.Agent{ID: r.ID, UserID: r.UserID.String(), ClientID: r.ClientID, Name: r.Name, Host: r.Host,
		Scopes: strings.Fields(r.Scopes), CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, ExpiresAt: r.ExpiresAt}
}

type agentTokenRow struct {
	TokenHash string     `gorm:"column:token_hash"`
	AgentID   string     `gorm:"column:agent_id"`
	Refresh   bool       `gorm:"column:refresh"`
	ExpiresAt time.Time  `gorm:"column:expires_at"`
	UsedAt    *time.Time `gorm:"column:used_at"`
}

func (a *Accounts) CreateAgent(ctx context.Context, g accounts.Agent) error {
	user, err := uid(g.UserID)
	if err != nil {
		return err
	}
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM agents WHERE expires_at <= now()").Error; err != nil {
			return err
		}
		return mapErr(tx.Exec(`INSERT INTO agents (id, user_id, client_id, name, host, scopes, created_at, last_used_at, expires_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, g.ID, user, g.ClientID, g.Name, g.Host, strings.Join(g.Scopes, " "), g.CreatedAt,
			g.LastUsedAt, g.ExpiresAt).Error)
	})
}

func (a *Accounts) ListAgents(ctx context.Context, userID string) ([]accounts.Agent, error) {
	user, ok := parsed(userID)
	if !ok {
		return nil, nil
	}
	var rows []agentRow
	if err := a.db.WithContext(ctx).Raw("SELECT * FROM agents WHERE user_id = ? AND expires_at > now() ORDER BY created_at DESC, id DESC", user).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]accounts.Agent, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, nil
}

// agent is the one agent query returns.
func (a *Accounts) agent(ctx context.Context, query string, args ...any) (accounts.Agent, error) {
	var rows []agentRow
	if err := a.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return accounts.Agent{}, err
	}
	if len(rows) == 0 {
		return accounts.Agent{}, errNotFound
	}
	return rows[0].domain(), nil
}

func (a *Accounts) DeleteAgent(ctx context.Context, userID, id string) (accounts.Agent, error) {
	user, err := uid(userID)
	if err != nil {
		return accounts.Agent{}, err
	}
	return a.agent(ctx, "DELETE FROM agents WHERE id = ? AND user_id = ? RETURNING *", id, user)
}

func (a *Accounts) AddAgentTokens(ctx context.Context, id string, until time.Time, tokens ...accounts.AgentToken) error {
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := changed(tx.Exec("UPDATE agents SET expires_at = ? WHERE id = ? AND expires_at > now()", until, id)); err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM agent_tokens WHERE agent_id = ? AND expires_at <= now()", id).Error; err != nil {
			return err
		}
		for _, t := range tokens {
			if err := tx.Exec("INSERT INTO agent_tokens (token_hash, agent_id, refresh, expires_at, used_at) VALUES (?, ?, ?, ?, ?)",
				t.TokenHash, id, t.Refresh, t.ExpiresAt, t.UsedAt).Error; err != nil {
				return mapErr(err)
			}
		}
		return nil
	})
}

func (a *Accounts) GetAgentToken(ctx context.Context, tokenHash string) (accounts.AgentToken, accounts.Agent, error) {
	var rows []agentTokenRow
	if err := a.db.WithContext(ctx).Raw("SELECT * FROM agent_tokens WHERE token_hash = ? AND expires_at > now()", tokenHash).
		Scan(&rows).Error; err != nil {
		return accounts.AgentToken{}, accounts.Agent{}, err
	}
	if len(rows) == 0 {
		return accounts.AgentToken{}, accounts.Agent{}, errNotFound
	}
	t := rows[0]
	g, err := a.agent(ctx, "SELECT * FROM agents WHERE id = ? AND expires_at > now()", t.AgentID)
	if err != nil {
		return accounts.AgentToken{}, accounts.Agent{}, err
	}
	return accounts.AgentToken{TokenHash: t.TokenHash, AgentID: t.AgentID, Refresh: t.Refresh, ExpiresAt: t.ExpiresAt, UsedAt: t.UsedAt}, g, nil
}

func (a *Accounts) UseAgentToken(ctx context.Context, tokenHash string, at time.Time) error {
	return a.db.WithContext(ctx).Exec("UPDATE agent_tokens SET used_at = ? WHERE token_hash = ? AND used_at IS NULL", at, tokenHash).Error
}

func (a *Accounts) TouchAgent(ctx context.Context, id string, at time.Time) error {
	return a.db.WithContext(ctx).Exec("UPDATE agents SET last_used_at = ? WHERE id = ?", at, id).Error
}
