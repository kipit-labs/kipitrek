package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/kipit-labs/kipitid/accounts"
	"gorm.io/gorm"
)

// The second factors: an authenticator app (users.totp_secret), recovery codes and passkeys.

// SetTOTP stores the authenticator app's secret, sealed by the module, and its recovery codes' hashes; "" turns it off.
func (a *Accounts) SetTOTP(ctx context.Context, userID, secret string, recoveryHashes []string) error {
	user, err := uid(userID)
	if err != nil {
		return err
	}
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := changed(tx.Exec("UPDATE users SET totp_secret = ?, totp_step = 0 WHERE id = ?", secret, user)); err != nil {
			return err
		}
		del := "DELETE FROM recovery_codes WHERE user_id = ?"
		if secret == "" { // off: the codes stay while a passkey does
			del += " AND NOT EXISTS (SELECT 1 FROM passkeys WHERE user_id = recovery_codes.user_id)"
		}
		if err := tx.Exec(del, user).Error; err != nil {
			return err
		}
		for _, h := range recoveryHashes {
			if err := tx.Exec("INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?)", user, h).Error; err != nil {
				return mapErr(err)
			}
		}
		return nil
	})
}

// AddRecoveryCodes stores hashes as the user's recovery codes when it has none. The account's row is locked first: two
// passkeys added at once can't both.
func (a *Accounts) AddRecoveryCodes(ctx context.Context, userID string, hashes []string) (bool, error) {
	user, err := uid(userID)
	if err != nil {
		return false, err
	}
	added := false
	err = a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockUser(tx, user); err != nil {
			return err
		}
		var n int64
		if err := tx.Table("recovery_codes").Where("user_id = ?", user).Count(&n).Error; err != nil || n > 0 {
			return err
		}
		for _, h := range hashes {
			if err := tx.Exec("INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?)", user, h).Error; err != nil {
				return mapErr(err)
			}
		}
		added = len(hashes) > 0
		return nil
	})
	return added, err
}

func (a *Accounts) RemoveSecondFactors(ctx context.Context, userID string) error {
	user, err := uid(userID)
	if err != nil {
		return err
	}
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := changed(tx.Exec("UPDATE users SET totp_secret = '', totp_step = 0 WHERE id = ?", user)); err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM passkeys WHERE user_id = ?", user).Error; err != nil {
			return err
		}
		return tx.Exec("DELETE FROM recovery_codes WHERE user_id = ?", user).Error
	})
}

// UseTOTPStep moves the user's last step forward only: two requests with one code can't both pass.
func (a *Accounts) UseTOTPStep(ctx context.Context, userID string, step int64) error {
	user, err := uid(userID)
	if err != nil {
		return err
	}
	res := a.db.WithContext(ctx).Exec("UPDATE users SET totp_step = ? WHERE id = ? AND totp_step < ?", step, user, step)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errConflict
	}
	return nil
}

func (a *Accounts) UseRecoveryCode(ctx context.Context, userID, hash string) error {
	user, err := uid(userID)
	if err != nil {
		return err
	}
	return changed(a.db.WithContext(ctx).Exec("DELETE FROM recovery_codes WHERE user_id = ? AND code_hash = ?", user, hash))
}

func (a *Accounts) CountRecoveryCodes(ctx context.Context, userID string) (int, error) {
	user, ok := parsed(userID)
	if !ok {
		return 0, nil
	}
	var n int64
	err := a.db.WithContext(ctx).Table("recovery_codes").Where("user_id = ?", user).Count(&n).Error
	return int(n), err
}

type passkeyRow struct {
	ID           uuid.UUID  `gorm:"column:id"`
	UserID       uuid.UUID  `gorm:"column:user_id"`
	Name         string     `gorm:"column:name"`
	CredentialID string     `gorm:"column:credential_id"`
	Credential   []byte     `gorm:"column:credential"`
	Synced       bool       `gorm:"column:synced"`
	CreatedAt    time.Time  `gorm:"column:created_at"`
	LastUsedAt   *time.Time `gorm:"column:last_used_at"`
}

func (r passkeyRow) domain() accounts.Passkey {
	return accounts.Passkey{ID: r.ID.String(), UserID: r.UserID.String(), Name: r.Name, CredentialID: r.CredentialID,
		Credential: r.Credential, Synced: r.Synced, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt}
}

func (a *Accounts) passkeys(ctx context.Context, query string, args ...any) ([]accounts.Passkey, error) {
	var rows []passkeyRow
	if err := a.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]accounts.Passkey, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, nil
}

func (a *Accounts) CreatePasskey(ctx context.Context, p accounts.Passkey) (accounts.Passkey, error) {
	user, err := uid(p.UserID)
	if err != nil {
		return accounts.Passkey{}, err
	}
	r := passkeyRow{ID: uuid.New(), UserID: user, Name: p.Name, CredentialID: p.CredentialID,
		Credential: append([]byte{}, p.Credential...), // NOT NULL
		Synced:     p.Synced, CreatedAt: stamp()}
	err = a.db.WithContext(ctx).Exec(`INSERT INTO passkeys (id, user_id, name, credential_id, credential, synced, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, r.ID, r.UserID, r.Name, r.CredentialID, r.Credential, r.Synced, r.CreatedAt).Error
	if err != nil {
		return accounts.Passkey{}, mapErr(err)
	}
	return r.domain(), nil
}

func (a *Accounts) ListPasskeys(ctx context.Context, userID string) ([]accounts.Passkey, error) {
	user, ok := parsed(userID)
	if !ok {
		return []accounts.Passkey{}, nil
	}
	return a.passkeys(ctx, "SELECT * FROM passkeys WHERE user_id = ? ORDER BY created_at, id", user)
}

func (a *Accounts) GetPasskeyByCredentialID(ctx context.Context, credentialID string) (accounts.Passkey, error) {
	ps, err := a.passkeys(ctx, "SELECT * FROM passkeys WHERE credential_id = ?", credentialID)
	if err != nil {
		return accounts.Passkey{}, err
	}
	if len(ps) == 0 {
		return accounts.Passkey{}, errNotFound
	}
	return ps[0], nil
}

func (a *Accounts) RenamePasskey(ctx context.Context, userID, id, name string) error {
	user, err := uid(userID)
	if err != nil {
		return err
	}
	p, err := uid(id)
	if err != nil {
		return err
	}
	return changed(a.db.WithContext(ctx).Exec("UPDATE passkeys SET name = ? WHERE user_id = ? AND id = ?", name, user, p))
}

// DeletePasskey also deletes the recovery codes when it leaves the account no second factor.
func (a *Accounts) DeletePasskey(ctx context.Context, userID, id string) (accounts.Passkey, error) {
	user, err := uid(userID)
	if err != nil {
		return accounts.Passkey{}, err
	}
	p, err := uid(id)
	if err != nil {
		return accounts.Passkey{}, err
	}
	var rows []passkeyRow
	err = a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// One factor change at a time: two last passkeys deleted at once each see the other, and leave the codes.
		if _, err := lockUser(tx, user); err != nil {
			return err
		}
		if err := tx.Raw("DELETE FROM passkeys WHERE user_id = ? AND id = ? RETURNING *", user, p).Scan(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return errNotFound
		}
		return tx.Exec(`DELETE FROM recovery_codes WHERE user_id = ? AND NOT EXISTS (SELECT 1 FROM passkeys WHERE user_id = ?)
			AND (SELECT totp_secret FROM users WHERE id = ?) = ''`, user, user, user).Error
	})
	if err != nil {
		return accounts.Passkey{}, err
	}
	return rows[0].domain(), nil
}

func (a *Accounts) PasskeyUsed(ctx context.Context, id string, credential []byte, at time.Time) error {
	p, err := uid(id)
	if err != nil {
		return err
	}
	return changed(a.db.WithContext(ctx).Exec("UPDATE passkeys SET credential = ?, last_used_at = ? WHERE id = ?", credential, at, p))
}
