package auth

import "fmt"

type Authenticator interface {
	Verify(token string) error
}

type TokenAuth struct{ expected string }

func NewTokenAuth(token string) Authenticator {
	return &TokenAuth{expected: token}
}

func (a *TokenAuth) Verify(token string) error {
	if token == "" {
		return fmt.Errorf("token is empty")
	}
	if token != a.expected {
		return fmt.Errorf("invalid token")
	}
	return nil
}
