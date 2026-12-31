package telegram

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrBadLogin means sign-in data did not come from Telegram, or is too old.
var ErrBadLogin = errors.New("invalid Telegram sign-in")

// LoginUser is the account Telegram vouched for. Only ID is stored by Zare;
// the rest is shown during the session and then forgotten.
type LoginUser struct {
	ID        int64
	FirstName string
	Username  string
	AuthDate  time.Time
}

// VerifyLogin checks data sent by the Telegram Login Widget, as described
// at https://core.telegram.org/widgets/login#checking-authorization:
// the hash must be the HMAC-SHA256 of the sorted "key=value" lines, keyed
// with SHA-256 of the bot token, and the sign-in must be newer than maxAge.
func VerifyLogin(botToken string, body []byte, now time.Time, maxAge time.Duration) (LoginUser, error) {
	if botToken == "" {
		return LoginUser{}, fmt.Errorf("%w: no bot token configured", ErrBadLogin)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return LoginUser{}, fmt.Errorf("%w: %v", ErrBadLogin, err)
	}
	fields := make(map[string]string, len(raw))
	for k, v := range raw {
		switch v := v.(type) {
		case string:
			fields[k] = v
		case json.Number:
			fields[k] = v.String()
		case bool:
			fields[k] = strconv.FormatBool(v)
		case nil:
			// Telegram omits empty fields; a null would not be in its hash.
		default:
			return LoginUser{}, fmt.Errorf("%w: field %q has an unexpected type", ErrBadLogin, k)
		}
	}
	hash := fields["hash"]
	delete(fields, "hash")
	if hash == "" {
		return LoginUser{}, fmt.Errorf("%w: missing hash", ErrBadLogin)
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, len(keys))
	for i, k := range keys {
		lines[i] = k + "=" + fields[k]
	}
	want := LoginHash(botToken, strings.Join(lines, "\n"))
	got, err := hex.DecodeString(hash)
	if err != nil || !hmac.Equal(got, want) {
		return LoginUser{}, fmt.Errorf("%w: hash does not match", ErrBadLogin)
	}

	id, err := strconv.ParseInt(fields["id"], 10, 64)
	if err != nil || id <= 0 {
		return LoginUser{}, fmt.Errorf("%w: bad id", ErrBadLogin)
	}
	ts, err := strconv.ParseInt(fields["auth_date"], 10, 64)
	if err != nil {
		return LoginUser{}, fmt.Errorf("%w: bad auth_date", ErrBadLogin)
	}
	at := time.Unix(ts, 0)
	if now.Sub(at) > maxAge || at.Sub(now) > time.Minute {
		return LoginUser{}, fmt.Errorf("%w: sign-in expired, please try again", ErrBadLogin)
	}
	return LoginUser{ID: id, FirstName: fields["first_name"], Username: fields["username"], AuthDate: at}, nil
}

// LoginHash returns the hash Telegram computes for a data-check string.
// Exported so tests can sign fake sign-ins.
func LoginHash(botToken, dataCheck string) []byte {
	key := sha256.Sum256([]byte(botToken))
	m := hmac.New(sha256.New, key[:])
	m.Write([]byte(dataCheck))
	return m.Sum(nil)
}
