package token

import "encoding/json"

// Token is a secret that is never written out.
type Token struct{ secret string }

// MarshalJSON writes a token as "***", whatever it holds.
func (t Token) MarshalJSON() ([]byte, error) { return []byte(`"***"`), nil }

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
