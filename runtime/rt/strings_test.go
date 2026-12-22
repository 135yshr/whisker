package rt_test

import (
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

func TestContains(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		s    string
		sub  string
		want string
	}{
		{"present", "hello,world", "world", "true"},
		{"absent", "hello,world", "dog", "false"},
		{"empty needle", "hello", "", "true"},
		{"empty haystack", "", "x", "false"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := rt.Contains(rt.NewString(tt.s), rt.NewString(tt.sub))
			if got.String() != tt.want {
				t.Errorf("got %q, want %q", got.String(), tt.want)
			}
		})
	}
}

func TestIndexOf(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		s    string
		sub  string
		want string
	}{
		{"found", "hello,world", "world", "6"},
		{"at start", "hello", "he", "0"},
		{"absent reports -1", "hello", "dog", "-1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := rt.IndexOf(rt.NewString(tt.s), rt.NewString(tt.sub))
			if got.String() != tt.want {
				t.Errorf("got %q, want %q", got.String(), tt.want)
			}
		})
	}
}

func TestSplit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		s    string
		sep  string
		want string
	}{
		{"comma separated", "a,b,c", ",", "[a, b, c]"},
		{"separator absent", "abc", ",", "[abc]"},
		{"empty separator splits characters", "abc", "", "[a, b, c]"},
		{"empty input", "", ",", "[]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := rt.Split(rt.NewString(tt.s), rt.NewString(tt.sep))
			if got.String() != tt.want {
				t.Errorf("got %q, want %q", got.String(), tt.want)
			}
		})
	}
}

// IndexOf and Slice must agree on their unit, so that the offset IndexOf reports
// can be handed straight to Slice. Byte offsets would break that on
// multi-byte text.
func TestIndexOfAgreesWithSlice(t *testing.T) {
	t.Parallel()
	s := rt.NewString("あいうえ tama")
	sub := rt.NewString("tama")

	at := rt.IndexOf(s, sub)
	if at.String() != "5" {
		t.Fatalf("expected a character offset of 5, got %s", at.String())
	}
	got := rt.Slice(s, at, rt.NewInt(9))
	if got.String() != "tama" {
		t.Errorf("got %q, want %q", got.String(), "tama")
	}
}

func TestJoinInvertsSplit(t *testing.T) {
	t.Parallel()
	original := "a,b,c"
	parts := rt.Split(rt.NewString(original), rt.NewString(","))
	got := rt.Join(parts, rt.NewString(","))
	if got.String() != original {
		t.Errorf("got %q, want %q", got.String(), original)
	}
}

func TestJoinRejectsNonStringElements(t *testing.T) {
	t.Parallel()
	list := rt.NewList(rt.NewString("a"), rt.NewInt(1))
	if _, ok := defectAsFailure(func() rt.Value { return rt.Join(list, rt.NewString(",")) }).(*rt.Failure); !ok {
		t.Error("expected a Failure for a non-String element")
	}
}

func TestSlice(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		s          string
		start, end int64
		want       string
	}{
		{"prefix", "hello,world", 0, 5, "hello"},
		{"middle", "hello,world", 6, 11, "world"},
		{"negative start counts from the end", "hello,world", -5, 11, "world"},
		{"end clamped past the length", "hello", 0, 99, "hello"},
		{"start clamped before zero", "hello", -99, 2, "he"},
		{"inverted range is empty", "hello", 4, 2, ""},
		{"equal bounds are empty", "hello", 2, 2, ""},
		// Counted in characters, so multi-byte text behaves the way it reads.
		{"multibyte", "あいうえ", 1, 3, "いう"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := rt.Slice(rt.NewString(tt.s), rt.NewInt(tt.start), rt.NewInt(tt.end))
			if got.String() != tt.want {
				t.Errorf("got %q, want %q", got.String(), tt.want)
			}
		})
	}
}

func TestStringBuiltinsRejectNonStrings(t *testing.T) {
	t.Parallel()
	num := rt.NewInt(1)
	str := rt.NewString("a")

	tests := []struct {
		name string
		got  func() rt.Value
	}{
		{"contains haystack", func() rt.Value { return rt.Contains(num, str) }},
		{"contains needle", func() rt.Value { return rt.Contains(str, num) }},
		{"indexOf haystack", func() rt.Value { return rt.IndexOf(num, str) }},
		{"split value", func() rt.Value { return rt.Split(num, str) }},
		{"join list", func() rt.Value { return rt.Join(num, str) }},
		{"slice value", func() rt.Value { return rt.Slice(num, rt.NewInt(0), rt.NewInt(1)) }},
		{"slice bounds", func() rt.Value { return rt.Slice(str, str, rt.NewInt(1)) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, ok := defectAsFailure(tt.got).(*rt.Failure); !ok {
				t.Errorf("expected a Failure, got %s", defectAsFailure(tt.got).String())
			}
		})
	}
}

func TestToBytes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		s    string
		want []int64
	}{
		{"empty", "", []int64{}},
		{"ascii", "ab", []int64{97, 98}},
		{"two bytes", "é", []int64{195, 169}},
		{"three bytes", "日", []int64{230, 151, 165}},
		{"not utf-8", "\xff\x00\xc3", []int64{255, 0, 195}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			list, ok := rt.ToBytes(rt.NewString(tt.s)).(*rt.List)
			if !ok || list.Len() != len(tt.want) {
				t.Fatalf("got %v, want %v", rt.ToBytes(rt.NewString(tt.s)), tt.want)
			}
			for i, want := range tt.want {
				if got := list.Items[i].(*rt.Int).Val; got != want {
					t.Errorf("byte %d: got %d, want %d", i, got, want)
				}
			}
		})
	}
}

func TestToBytesOfANonStringIsADefect(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("toBytes(1) did not stop")
		}
	}()
	rt.ToBytes(rt.NewInt(1))
}
