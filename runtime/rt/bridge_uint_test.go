package rt_test

import (
	"fmt"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

func TestAUIntGoesIntoAParameterTakingAnything(t *testing.T) {
	t.Parallel()
	show := func(v any) string { return fmt.Sprintf("%T:%v", v, v) }
	if got := rt.CallGo("show", show, rt.NewUInt(7)); got.String() != "uint64:7" {
		t.Errorf("plain: got %q", got.String())
	}
	nested := rt.NewList(rt.NewUInt(1), rt.NewUInt(2))
	if got := rt.CallGo("show", show, nested); got.String() != "[]interface {}:[1 2]" {
		t.Errorf("list: got %q", got.String())
	}
	m := rt.NewMap(map[string]rt.Value{"k": rt.NewUInt(3)})
	if got := rt.CallGo("show", show, m); got.String() != "map[string]interface {}:map[k:3]" {
		t.Errorf("map: got %q", got.String())
	}
}
