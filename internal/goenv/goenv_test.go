package goenv_test

import (
	"slices"
	"testing"

	"github.com/135yshr/whisker/internal/goenv"
)

func TestEnvironDropsGorootOnly(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"no GOROOT", []string{"PATH=/bin", "HOME=/home/cat"}, []string{"PATH=/bin", "HOME=/home/cat"}},
		{"GOROOT set", []string{"PATH=/bin", "GOROOT=/usr/local/go1.27.3", "GOPATH=/go"}, []string{"PATH=/bin", "GOPATH=/go"}},
		{"GOROOT set twice", []string{"GOROOT=/a", "PATH=/bin", "GOROOT=/b"}, []string{"PATH=/bin"}},
		{"empty GOROOT", []string{"GOROOT=", "PATH=/bin"}, []string{"PATH=/bin"}},
		{"names that only start like it", []string{"GOROOT_FINAL=/x", "GOROOTX=/y"}, []string{"GOROOT_FINAL=/x", "GOROOTX=/y"}},
		{"nothing", nil, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := goenv.Environ(tt.in); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCurrentLeavesGorootOut(t *testing.T) {
	// Not parallel: Current reads the process's environment, which the test sets.
	t.Setenv("GOROOT", "/nowhere")
	t.Setenv("WHISKER_GOENV_PROBE", "kept")
	got := goenv.Current()
	for _, kv := range got {
		if len(kv) >= 7 && kv[:7] == "GOROOT=" {
			t.Errorf("GOROOT was passed on: %q", kv)
		}
	}
	if !slices.Contains(got, "WHISKER_GOENV_PROBE=kept") {
		t.Errorf("the rest of the environment was not kept: %q", got)
	}
}
