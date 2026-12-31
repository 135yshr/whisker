package rt

import "testing"

// A []byte is a String to the checker, which is never (): a nil one is the
// empty text. A nil slice of anything else is a List, and stays ().
func TestANilByteSliceIsTheEmptyText(t *testing.T) {
	t.Parallel()
	var none []byte
	if got, ok := FromGo(none).(*String); !ok || got.Val != "" {
		t.Errorf("FromGo(nil []byte) = %v", FromGo(none))
	}
	lines := [][]byte{nil}
	if got := FromGo(lines).String(); got != NewList(NewString("")).String() {
		t.Errorf("a nil []byte in a list: %s", got)
	}
	type raw []byte
	var declared raw
	if got := FromGo(declared); got.String() != "" || got.Type() != NewString("").Type() {
		t.Errorf("FromGo(nil of a declared byte slice) = %v", got)
	}
	var strs []string
	if got := FromGo(strs).String(); got != NewUnit().String() {
		t.Errorf("FromGo(nil []string) = %s", got)
	}
}
