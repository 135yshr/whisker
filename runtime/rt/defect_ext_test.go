package rt_test

import "github.com/135yshr/whisker/runtime/rt"

// defectAsFurball runs fn and answers with what it gave; a defect it ends in
// is answered as a *Furball with the defect's message, so that a test can ask
// what a misuse said without a recover of its own.
func defectAsFurball(fn func() rt.Value) (result rt.Value) {
	defer func() {
		if r := recover(); r != nil {
			v, ok := rt.AsViolation(r)
			if !ok || v.Kind != rt.KindDefect {
				panic(r)
			}
			result = &rt.Furball{Message: v.Message}
		}
	}()
	return fn()
}
