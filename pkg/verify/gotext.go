package verify

import (
	"fmt"

	"github.com/135yshr/whisker/pkg/goreader"
)

// The functions of errors, fmt and strconv that goreader reads (see
// goreader/text.go) are translated here.

// madeError is the term of an error a modeled function makes, with the message
// msg: a number no sentinel error has, so it is equal to none and is not nil.
func (t *translator) madeError(msg string) string {
	t.usesStrings = true
	t.need(errorSort)
	return fmt.Sprintf("(goerr %s %s)", bvLit(errorMade, sort{bits: 32}), msg)
}

// stdErrors translates a function of errors.
func (t *translator) stdErrors(e *goreader.Std, args []val) ([]string, error) {
	if e.Name != "New" {
		return nil, unsup("%s: errors.%s is not modeled", e.At, e.Name)
	}
	if err := stdArgs(e, args, stringSort); err != nil {
		return nil, err
	}
	return []string{t.madeError(args[0].term)}, nil
}
