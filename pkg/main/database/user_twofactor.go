package database

import (
	"encoding/json"
)

// UserTwoFactor is the second login factor of an account: the
// authenticator app's secret ("" without one), the last time step used and
// the hashes of the unused recovery codes.
type UserTwoFactor struct {
	UserID        uint   `db:"user_id"`
	TOTPSecret    string `db:"totp_secret"`
	TOTPStep      int64  `db:"totp_step"`
	RecoveryCodes string `db:"recovery_codes"` // JSON array of hashes
	UpdatedAt     string `db:"updated_at"`
}

// Recovery are the hashes of the unused recovery codes.
func (u *UserTwoFactor) Recovery() []string {
	var out []string

	_ = json.Unmarshal([]byte(u.RecoveryCodes), &out)

	return out
}

// UserPasskey is a passkey of an account.
type UserPasskey struct {
	ID           uint   `db:"id"`
	UserID       uint   `db:"user_id"`
	CreatedAt    string `db:"created_at"`
	LastUsed     string `db:"last_used"`
	Name         string `db:"name"`
	CredentialID string `db:"credential_id"` // base64url
	PublicKey    []byte `db:"public_key"`
	Alg          int    `db:"alg"`
	SignCount    uint32 `db:"sign_count"`
}

// GetUserTwoFactor is the second factor of the account (a zero value
// without one).
func GetUserTwoFactor(userID *uint) *UserTwoFactor {
	u, err := Structscan[UserTwoFactor](
		"select user_id, totp_secret, totp_step, recovery_codes from user_twofactor where user_id = ?",
		false,
		userID,
	)
	if err != nil || u == nil {
		return &UserTwoFactor{UserID: *userID, RecoveryCodes: "[]"}
	}

	return u
}

// HasTwoFactor reports whether the account logs in with a second factor:
// an authenticator app or a passkey.
func HasTwoFactor(userID *uint) bool {
	return Getdatarow[int](
		false,
		"select (select count() from user_twofactor where user_id = ? and totp_secret != '') + (select count() from user_passkeys where user_id = ?)",
		userID,
		userID,
	) > 0
}

// SetUserTOTP stores the authenticator app's secret ("" turns it off).
func SetUserTOTP(userID *uint, secret *string) error {
	return ExecNErr(
		`insert into user_twofactor (user_id, totp_secret, totp_step) values (?, ?, 0)
		on conflict (user_id) do update set totp_secret = excluded.totp_secret, totp_step = 0, updated_at = current_timestamp`,
		userID,
		secret,
	)
}

// SetUserTOTPStep stores the time step of the code used last.
func SetUserTOTPStep(userID *uint, step *int64) error {
	return ExecNErr("update user_twofactor set totp_step = ? where user_id = ?", step, userID)
}

// SetUserRecoveryCodes replaces the recovery code hashes.
func SetUserRecoveryCodes(userID *uint, hashes []string) error {
	if hashes == nil {
		hashes = make([]string, 0)
	}

	b, err := json.Marshal(hashes)
	if err != nil {
		return err
	}

	codes := string(b)

	return ExecNErr(
		`insert into user_twofactor (user_id, recovery_codes) values (?, ?)
		on conflict (user_id) do update set recovery_codes = excluded.recovery_codes, updated_at = current_timestamp`,
		userID,
		&codes,
	)
}

// DeleteUserTwoFactor removes the account's second factor: app, recovery
// codes and passkeys (an admin's reset, or the account's deletion).
func DeleteUserTwoFactor(userID *uint) error {
	if err := ExecNErr("delete from user_passkeys where user_id = ?", userID); err != nil {
		return err
	}

	return ExecNErr("delete from user_twofactor where user_id = ?", userID)
}

const userPasskeyColumns = "id, user_id, created_at, last_used, name, credential_id, public_key, alg, sign_count"

// UserPasskeys are the account's passkeys, oldest first.
func UserPasskeys(userID *uint) []UserPasskey {
	return StructscanT[UserPasskey](
		false,
		0,
		"select "+userPasskeyColumns+" from user_passkeys where user_id = ? order by id",
		userID,
	)
}

// AddUserPasskey stores a new passkey.
func AddUserPasskey(p *UserPasskey) error {
	return ExecNErr(
		"insert into user_passkeys (user_id, name, credential_id, public_key, alg, sign_count) values (?, ?, ?, ?, ?, ?)",
		&p.UserID,
		&p.Name,
		&p.CredentialID,
		&p.PublicKey,
		&p.Alg,
		&p.SignCount,
	)
}

// UseUserPasskey records a login with the passkey and its new counter.
func UseUserPasskey(id *uint, count *uint32) error {
	return ExecNErr(
		"update user_passkeys set sign_count = ?, last_used = datetime('now','localtime') where id = ?",
		count,
		id,
	)
}

// DeleteUserPasskey removes a passkey of the account.
func DeleteUserPasskey(userID, id *uint) error {
	return ExecNErr("delete from user_passkeys where id = ? and user_id = ?", id, userID)
}

// TwoFactorUserIDs are the accounts (users.id) with a second login factor.
func TwoFactorUserIDs() map[uint]bool {
	ids := GetrowsN[uint](
		false,
		16,
		"select user_id from user_twofactor where totp_secret != '' union select user_id from user_passkeys",
	)

	out := make(map[uint]bool, len(ids))
	for i := range ids {
		out[ids[i]] = true
	}

	return out
}
