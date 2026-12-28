package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

const rangeType = `type Range struct { lo Int, hi Int }
  requires "RANGE-1": lo <= hi
`

func TestVerifyReportsATypeWithClauses(t *testing.T) {
	t.Parallel()
	needZ3(t)
	for name, tc := range map[string]struct {
		src   string
		flags []string
		code  int
		want  []string
	}{
		"proved, with what makes it": {
			src:  rangeType + "fn point(a Int) Range { Range(a, a) }\nfn wide(r Range) Range { { r | lo: r.lo } }\n",
			code: 0,
			want: []string{"proved: point\n", "proved: wide\n", "proved: type Range\n  made in point, wide\n"},
		},
		"a maker without a contract that breaks it": {
			src:  rangeType + "fn swap(a Int) Range { Range(a, 0) }\n",
			code: 1,
			want: []string{
				"counterexample: swap (a = 1)\n  breaks: RANGE-1 (the call Range(a, 0) satisfies requires lo <= hi of Range)\n",
				"unknown: type Range (swap, which makes one, has a counterexample)\n",
			},
		},
		"an update names the ID": {
			src:  rangeType + "fn raise(r Range) Range { { r | lo: 3 } }\n",
			code: 1,
			want: []string{"breaks: RANGE-1 (the update { r | lo: 3 } satisfies requires lo <= hi of Range)"},
		},
		"a run stopped by the clause names the ID": {
			src: rangeType + "fn down(n Int) Range\n  requires n >= 0 && n < 10\n{\n  if n == 0 { Range(1, 0) } else { down(n - 1) }\n}\n" +
				"fn use(a Int) Int\n  requires a == 0\n  ensures result == 1\n{\n  down(a).lo\n}\n",
			code: 1,
			want: []string{"RANGE-1 (", "unknown: type Range ("},
		},
		"no pure function makes one": {
			src:  rangeType + "fn lo(r Range) Int { r.lo }\neffect fn load() Range { Range(1, 2) }\nx := Range(1, 2)\n",
			code: 0,
			want: []string{"proved: type Range\n  no pure function of its file makes one: only that its clauses do not stop is proved\n" +
				"  checked when it runs, not proved: load, the top level (line 5)\n"},
		},
		"a clause that overflows": {
			src:  "type Up struct { a Int }\n  requires a + 1 > a\nfn mk() Up { Up(1) }\n",
			code: 1,
			want: []string{
				"unknown: mk (it relies on the clauses of Up, which are not proved)\n",
				"counterexample: type Up (a = 9223372036854775807)\n  breaks: a + 1 does not overflow\n",
			},
		},
		"a generic type no one verifies at a type": {
			src:  "type Box[T] struct { v T }\n  requires false\nfn one() Int\n  ensures result == 1\n{ 1 }\n",
			code: 0,
			want: []string{"skipped: type Box ("},
		},
		"a skipped maker": {
			src:  rangeType + "fn all(d Dict[Int]) List[Range] {\n  _ := keys(d)\n  [Range(1, 2)]\n}\n",
			code: 0,
			want: []string{"skipped: all (", "unknown: type Range (all, which makes one, is skipped)\n"},
		},
		"a skipped maker, strict": {
			src:   rangeType + "fn all(d Dict[Int]) List[Range] {\n  _ := keys(d)\n  [Range(1, 2)]\n}\n",
			flags: []string{"-strict"},
			code:  1,
			want:  []string{"unknown: type Range (all, which makes one, is skipped)\n"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, code := verifyFile(t, dialect.Whisker, tc.src, tc.flags...)
			if code != tc.code {
				t.Errorf("code %d, want %d:\n%s", code, tc.code, out)
			}
			for _, want := range tc.want {
				if !strings.Contains(withoutAt(out), want) {
					t.Errorf("no %q in:\n%s", want, out)
				}
			}
		})
	}
}

// The example of docs/spec.md.
func TestVerifyTheStore(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, `type Event struct { owner String }

fn known(events Dict[Event], users Dict[Bool], id String) Bool {
  match get(events, id) {
    Some(event) => match get(users, event.owner) {
      Some(_) => true,
      None => false
    },
    None => true
  }
}

fn ownersKnown(events Dict[Event], users Dict[Bool]) Bool {
  filter(keys(events), fn(id) { !known(events, users, id) }) == []
}

type Store struct { events Dict[Event], users Dict[Bool] }
  requires ownersKnown(events, users)

fn addUser(s Store, id String) Store {
  { s | users: put(s.users, id, true) }
}

fn addEvent(s Store, id String, owner String) Store {
  match get(s.users, owner) {
    Some(_) => ({ s | events: put(s.events, id, Event(owner)) }),
    None => s
  }
}

fn removeEvent(s Store, id String) Store {
  { s | events: remove(s.events, id) }
}

fn removeUser(s Store, id String) Store {
  { s | users: remove(s.users, id) }
}
`)
	for _, want := range []string{
		"proved: addUser\n",
		"proved: addEvent\n",
		"proved: removeEvent\n",
		"counterexample: removeUser (s = Store{",
		"breaks: the update { s | users: remove(s.users, id) } satisfies requires ownersKnown(events, users) of Store\n",
		"unknown: type Store (removeUser, which makes one, has a counterexample)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if code != 1 {
		t.Errorf("code %d:\n%s", code, out)
	}
}
