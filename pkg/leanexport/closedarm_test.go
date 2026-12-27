package leanexport

import "testing"

func TestAnArmIsClosedOnlyWhereItEndsInAMatch(t *testing.T) {
	t.Parallel()
	for body, open := range map[string]bool{
		"7":                                false,
		"(match n with | 0 => 1 | _ => 2)": false,
		"match n with | 0 => 1 | _ => 2":   true,
		"xs[0]? >>= fun v => match v with | 0 => 1 | _ => 2":            true,
		"if p then match n with | 0 => 1 | _ => 2 else 3":               false,
		"if p then 3 else match n with | 0 => 1 | _ => 2":               true,
		"match n with | 0 => if p then 1 else 2 | _ => 2":               true,
		"let v := match n with | 0 => 1 | _ => 2; v + 1":                false,
		"let v := 1; match n with | 0 => v | _ => 2":                    true,
		`s == " match " && c == '(' && t == "\" match "`:                false,
		`if s == "(" then 1 else match n with | 0 => 1 | _ => 2`:        true,
		"let v := (match n with | 0 => 1 | _ => 2); if p then v else 0": false,
	} {
		want := body
		if open {
			want = "(" + body + ")"
		}
		if got := closedArm(body); got != want {
			t.Errorf("closedArm(%s) = %s", body, got)
		}
	}
}
