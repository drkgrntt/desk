package sender

import (
	"errors"
	"testing"
	"time"
)

func TestOpen(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tok, err := Seal("s1", PurposeEnter, Identity{Email: "A@Example.test", Expires: now.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if id, err := Open("s1", PurposeEnter, tok, now); err != nil || id.Email != "a@example.test" {
		t.Fatalf("got %+v, %v", id, err)
	}
	for name, try := range map[string]func() (Identity, error){
		"wrong secret":  func() (Identity, error) { return Open("s2", PurposeEnter, tok, now) },
		"wrong purpose": func() (Identity, error) { return Open("s1", PurposeSession, tok, now) },
		"expired":       func() (Identity, error) { return Open("s1", PurposeEnter, tok, now.Add(time.Minute)) },
		"changed":       func() (Identity, error) { return Open("s1", PurposeEnter, "A"+tok[1:]+"x", now) },
		"empty":         func() (Identity, error) { return Open("s1", PurposeEnter, "", now) },
	} {
		if _, err := try(); !errors.Is(err, ErrBadToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
