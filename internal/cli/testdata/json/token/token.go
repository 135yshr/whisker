package token

import (
	"encoding/json"
	"errors"
)

// ErrMasked is the error of reading a token that was written out.
var ErrMasked = errors.New("the token is masked")

// Token is a secret that is never written out.
type Token struct{ secret string }

// MarshalJSON writes a token as "***", whatever it holds.
func (t Token) MarshalJSON() ([]byte, error) { return []byte(`"***"`), nil }

// UnmarshalJSON reads a token, which is not one written out.
func (t *Token) UnmarshalJSON(b []byte) error {
	if string(b) == `"***"` {
		return ErrMasked
	}
	t.secret = string(b)
	return nil
}

// Login is a user and the user's token.
type Login struct {
	User  string `json:"user"`
	Token Token  `json:"token"`
}

// Encode writes the login of a user with a secret as JSON.
func Encode(user, secret string) (string, error) {
	b, err := json.Marshal(Login{User: user, Token: Token{secret: secret}})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// Decode reads the login of a user from JSON, and answers the user.
func Decode(s string) (string, error) {
	var l Login
	err := json.Unmarshal([]byte(s), &l)
	return l.User, err
}
