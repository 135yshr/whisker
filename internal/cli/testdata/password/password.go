package password

import "errors"

type Password struct{ value string }

var (
	ErrInvalidCharacter = errors.New("password contains a character that cannot be used")
	ErrInvalidLength    = errors.New("password length is out of range")
)

func NewPassword(s string) (Password, error) {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x21 || s[i] > 0x7e {
			return Password{}, ErrInvalidCharacter
		}
	}
	if len(s) < 12 || len(s) > 64 {
		return Password{}, ErrInvalidLength
	}
	return Password{value: s}, nil
}

func (p Password) String() string { return p.value }
