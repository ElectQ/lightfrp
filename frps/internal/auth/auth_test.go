package auth_test

import (
	"testing"

	"lightfrp/frps/internal/auth"
)

func TestTokenAuth(t *testing.T) {
	a := auth.NewTokenAuth("secret")

	if err := a.Verify("secret"); err != nil {
		t.Errorf("correct token rejected: %v", err)
	}
	if err := a.Verify("wrong"); err == nil {
		t.Error("wrong token accepted, want error")
	}
	if err := a.Verify(""); err == nil {
		t.Error("empty token accepted, want error")
	}
}
