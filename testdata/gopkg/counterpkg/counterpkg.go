// Package counterpkg is a small Go package the golden tests call with a model
// of its interface.
package counterpkg

import "errors"

// ErrNegative is what Add answers for a number below zero.
var ErrNegative = errors.New("cannot add a negative number")

// Counter keeps a total.
type Counter interface {
	Get() int
	Add(n int) error
}

// Bump adds n to c and answers the total afterwards.
func Bump(c Counter, n int) (int, error) {
	if err := c.Add(n); err != nil {
		return 0, err
	}
	return c.Get(), nil
}

// Twice adds n to c two times, ignoring what Add answers.
func Twice(c Counter, n int) {
	_ = c.Add(n)
	_ = c.Add(n)
}
