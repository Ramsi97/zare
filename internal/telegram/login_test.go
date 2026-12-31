package telegram

import (
	"encoding/hex"
	"errors"
	"fmt"
	"testing"
	"time"
)

const testToken = "123456:TEST-token"

// signed builds a widget payload the way Telegram does.
func signed(token string, authDate int64) string {
	check := fmt.Sprintf("auth_date=%d\nfirst_name=Abebe\nid=42\nusername=abebe", authDate)
	return fmt.Sprintf(`{"id":42,"first_name":"Abebe","username":"abebe","auth_date":%d,"hash":"%s"}`,
		authDate, hex.EncodeToString(LoginHash(token, check)))
}

func TestVerifyLogin(t *testing.T) {
	now := time.Unix(1_767_000_000, 0)
	u, err := VerifyLogin(testToken, []byte(signed(testToken, now.Unix()-60)), now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != 42 || u.FirstName != "Abebe" || u.Username != "abebe" {
		t.Fatalf("got %+v", u)
	}
}

func TestVerifyLoginRejects(t *testing.T) {
	now := time.Unix(1_767_000_000, 0)
	cases := map[string]string{
		"other bot's token": signed("999:other", now.Unix()),
		"too old":           signed(testToken, now.Unix()-25*3600),
		"from the future":   signed(testToken, now.Unix()+3600),
		"changed id":        `{"id":43,"first_name":"Abebe","username":"abebe","auth_date":1767000000,"hash":"` + hex.EncodeToString(LoginHash(testToken, "auth_date=1767000000\nfirst_name=Abebe\nid=42\nusername=abebe")) + `"}`,
		"no hash":           `{"id":42,"auth_date":1767000000}`,
		"not json":          `id=42`,
		"nested object":     `{"id":42,"auth_date":1767000000,"x":{},"hash":"00"}`,
	}
	for name, body := range cases {
		if _, err := VerifyLogin(testToken, []byte(body), now, 24*time.Hour); !errors.Is(err, ErrBadLogin) {
			t.Errorf("%s: got %v, want ErrBadLogin", name, err)
		}
	}
	if _, err := VerifyLogin("", []byte(signed(testToken, now.Unix())), now, time.Hour); !errors.Is(err, ErrBadLogin) {
		t.Errorf("empty token accepted")
	}
}
