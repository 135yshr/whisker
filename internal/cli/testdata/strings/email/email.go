package email

import (
	"errors"
	"strings"
)

// Address is an email address taken apart at its first @.
type Address struct {
	local, domain string
}

// ErrNoAt is the error of an address with no @.
var ErrNoAt = errors.New("the address has no @")

// Normalize is s without the spaces around it, in lower case.
func Normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// Parse normalizes s and takes it apart at its first @.
func Parse(s string) (Address, error) {
	local, domain, ok := strings.Cut(Normalize(s), "@")
	if !ok {
		return Address{}, ErrNoAt
	}
	return Address{local: local, domain: domain}, nil
}

// String is the address put back together.
func (a Address) String() string { return a.local + "@" + a.domain }
