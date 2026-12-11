package rt_test

import (
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

func TestWhiff(t *testing.T) {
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
			got := rt.Whiff(rt.NewString(tt.s), rt.NewString(tt.sub))
			if got.String() != tt.want {
				t.Errorf("got %q, want %q", got.String(), tt.want)
			}
		})
	}
}

func TestTrack(t *testing.T) {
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
			got := rt.Track(rt.NewString(tt.s), rt.NewString(tt.sub))
			if got.String() != tt.want {
				t.Errorf("got %q, want %q", got.String(), tt.want)
			}
		})
	}
}

func TestShred(t *testing.T) {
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
			got := rt.Shred(rt.NewString(tt.s), rt.NewString(tt.sep))
			if got.String() != tt.want {
				t.Errorf("got %q, want %q", got.String(), tt.want)
			}
		})
	}
}

// Track and Nibble must agree on their unit, so that the offset Track reports
// can be handed straight to Nibble. Byte offsets would break that on
// multi-byte text.
func TestTrackAgreesWithNibble(t *testing.T) {
	s := rt.NewString("にゃんこ meow")
	sub := rt.NewString("meow")

	at := rt.Track(s, sub)
	if at.String() != "5" {
		t.Fatalf("expected a character offset of 5, got %s", at.String())
	}
	got := rt.Nibble(s, at, rt.NewInt(9))
	if got.String() != "meow" {
		t.Errorf("got %q, want %q", got.String(), "meow")
	}
}

func TestTangleInvertsShred(t *testing.T) {
	original := "a,b,c"
	parts := rt.Shred(rt.NewString(original), rt.NewString(","))
	got := rt.Tangle(parts, rt.NewString(","))
	if got.String() != original {
		t.Errorf("got %q, want %q", got.String(), original)
	}
}

func TestTangleRejectsNonStringElements(t *testing.T) {
	list := rt.NewList(rt.NewString("a"), rt.NewInt(1))
	if _, ok := defectAsFurball(func() rt.Value { return rt.Tangle(list, rt.NewString(",")) }).(*rt.Furball); !ok {
		t.Error("expected a Furball for a non-String element")
	}
}

func TestNibble(t *testing.T) {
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
		{"multibyte", "にゃんこ", 1, 3, "ゃん"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rt.Nibble(rt.NewString(tt.s), rt.NewInt(tt.start), rt.NewInt(tt.end))
			if got.String() != tt.want {
				t.Errorf("got %q, want %q", got.String(), tt.want)
			}
		})
	}
}

func TestStringBuiltinsRejectNonStrings(t *testing.T) {
	num := rt.NewInt(1)
	str := rt.NewString("a")

	tests := []struct {
		name string
		got  func() rt.Value
	}{
		{"contains haystack", func() rt.Value { return rt.Whiff(num, str) }},
		{"contains needle", func() rt.Value { return rt.Whiff(str, num) }},
		{"indexOf haystack", func() rt.Value { return rt.Track(num, str) }},
		{"split value", func() rt.Value { return rt.Shred(num, str) }},
		{"join list", func() rt.Value { return rt.Tangle(num, str) }},
		{"slice value", func() rt.Value { return rt.Nibble(num, rt.NewInt(0), rt.NewInt(1)) }},
		{"slice bounds", func() rt.Value { return rt.Nibble(str, str, rt.NewInt(1)) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, ok := defectAsFurball(tt.got).(*rt.Furball); !ok {
				t.Errorf("expected a Furball, got %s", defectAsFurball(tt.got).String())
			}
		})
	}
}
