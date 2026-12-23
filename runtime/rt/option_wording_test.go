package rt

import (
	"fmt"
	"strings"
	"testing"
)

func TestGetOnSomethingThatIsNotADictSaysDict(t *testing.T) {
	t.Parallel()
	var got string
	func() {
		defer func() { got = fmt.Sprint(recover()) }()
		Get(NewInt(5), NewString("a"))
	}()
	if !strings.Contains(got, "get needs a Dict, got Int") || strings.Contains(got, "basket") {
		t.Errorf("got %q", got)
	}
}
