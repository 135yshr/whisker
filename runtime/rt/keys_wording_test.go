package rt

import (
	"fmt"
	"strings"
	"testing"
)

func TestKeysOnSomethingThatIsNotADictSaysDict(t *testing.T) {
	t.Parallel()
	var got string
	func() {
		defer func() { got = fmt.Sprint(recover()) }()
		Keys(NewInt(5))
	}()
	if !strings.Contains(got, "keys requires a Dict, got Int") || strings.Contains(got, "Basket") {
		t.Errorf("got %q", got)
	}
}
