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
	var strs []string
	if got := FromGo(strs).String(); got != NewUnit().String() {
		t.Errorf("FromGo(nil []string) = %s", got)
	}
}
