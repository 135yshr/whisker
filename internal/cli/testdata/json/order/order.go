package order

import (
	"encoding/json"
	"errors"
)

// Order is an order as the shop's API exchanges it.
type Order struct {
	ID       string `json:"id"`
	Amount   int    `json:"amount"`
	Items    []int  `json:"items"`
	Memo     string `json:"memo,omitempty"`
	Internal string `json:"-"`
}

// ErrNegative is the error of an order whose amount is negative.
var ErrNegative = errors.New("the amount of an order is negative")

// New is the order of the fields given.
func New(id string, amount int, items []int, memo, internal string) Order {
	return Order{ID: id, Amount: amount, Items: items, Memo: memo, Internal: internal}
}

// Encode writes an order as JSON.
func Encode(o Order) (string, error) {
	b, err := json.Marshal(o)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// Decode reads an order from JSON.
func Decode(s string) (Order, error) {
	var o Order
	err := json.Unmarshal([]byte(s), &o)
	if err != nil {
		return Order{}, err
	}
	return o, nil
}

// Parse reads an order from JSON and refuses one whose amount is negative.
func Parse(s string) (Order, error) {
	o, err := Decode(s)
	if err != nil {
		return Order{}, err
	}
	if o.Amount < 0 {
		return Order{}, ErrNegative
	}
	return o, nil
}

// Valid reports whether s is valid JSON.
func Valid(s string) bool { return json.Valid([]byte(s)) }
