package compiler

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// withEnv is the process's environment with kv set: a later setting of a name
// is the one a command started in it sees.
func withEnv(kv ...string) []string {
	return append(os.Environ(), kv...)
}

// writeScript writes an executable script to path. A file this process has
// just written cannot always be run at once: a command another test starts at
// the same moment is forked with the file still open for writing, and until
// that child execs, running the file fails with "text file busy". So the
// script is written aside and copied into place by another process, whose
// descriptor no fork of this one holds.
func writeScript(t *testing.T, path, text string) {
	t.Helper()
	aside := filepath.Join(t.TempDir(), filepath.Base(path))
	if err := os.WriteFile(aside, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", aside, path).CombinedOutput(); err != nil {
		t.Fatalf("copying the script into place: %v\n%s", err, out)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

// fmtCompiler is a compiler whose commands start in env and whose screen is
// the buffer it answers, so that a test can see what reached the screen.
func fmtCompiler(env []string) (*Compiler, *bytes.Buffer) {
	var screen bytes.Buffer
	c := New(nil)
	c.SetEnv(env)
	c.SetOutput(&screen, &screen)
	return c, &screen
}

// [1b] Every Go command `whisker fmt` starts (go get, go mod tidy, go list) is
// given the offline environment, and what they write to stderr stays off the
// screen. A fake go on the PATH records what it was started with.
func TestFmtStartsGoCommandsOfflineAndQuietly(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the fake go is a shell script")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$1 $2|$GOPROXY|$GOTOOLCHAIN|$GOFLAGS\" >> " + log + "\necho 'noise from go' >&2\nexit 0\n"
	writeScript(t, filepath.Join(dir, "go"), script)
	c, screen := fmtCompiler(withEnv(
		"PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GOFLAGS=-modcacherw",
		"GOPROXY=https://proxy.example",
	))

	src := "import go x \"example.invalid/x@v1.0.0\"\nu := x.make()\nprint(u[\"a\"])\n"
	if got := c.RewriteGoFieldIndexes(src, "t.wsk"); got != src {
		t.Errorf("source changed: %q", got)
	}
	if screen.String() != "" {
		t.Errorf("go's output reached the screen: %q", screen)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for l := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		seen = append(seen, strings.Fields(l)[0])
		if want := "|off|local|-modcacherw -mod=mod"; !strings.HasSuffix(l, want) {
			t.Errorf("%q was not run offline: want it to end %q", l, want)
		}
	}
	for _, sub := range []string{"get", "mod", "list"} {
		if !slices.Contains(seen, sub) {
			t.Errorf("go %s was not run; saw %v", sub, seen)
		}
	}
}

// [2] With the module out of reach (GOPROXY=off and nothing cached), the source
// is answered as it came and nothing is written to stderr: go mod tidy's
// complaint does not mix into the formatted output.
func TestFmtOfUnresolvableModuleIsQuietAndUnchanged(t *testing.T) {
	t.Parallel()
	env := withEnv("GOPROXY=https://proxy.invalid", "GOMODCACHE="+t.TempDir(), "GOFLAGS=-modcacherw")
	for name, src := range map[string]string{
		"unpinned": "import go \"example.com/shape\"\np := shape.origin()\nprint(p[\"x\"])\n",
		"pinned":   "import go \"example.com/shape@v1.0.0\"\np := shape.origin()\nprint(p[\"x\"])\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, screen := fmtCompiler(env)
			if got := c.RewriteGoFieldIndexes(src, "t.wsk"); got != src {
				t.Errorf("got %q, want the source as it came", got)
			}
			if screen.String() != "" {
				t.Errorf("stderr is %q, want nothing", screen)
			}
		})
	}
}

// [2b] Started green: a module already in the cache is read with no network, so
// the rewrite of #309 still happens for a program that has been built before.
func TestFmtRewritesFromModuleCacheWithoutNetwork(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	proxy := fakeModuleProxy(t, "shape", "package shape\n\ntype Point struct{ X int }\n\nfunc Origin() Point { return Point{} }\n")
	// Fill the cache the way an earlier build would have.
	seed := t.TempDir()
	if err := os.WriteFile(filepath.Join(seed, "go.mod"), []byte("module seed\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cached := []string{"GOMODCACHE=" + cache, "GOFLAGS=-modcacherw", "GOSUMDB=off"}
	dl := exec.Command("go", "mod", "download", "example.com/shape@v1.0.0")
	dl.Dir = seed
	dl.Env = withEnv(append(cached, "GOPROXY="+proxy)...)
	if out, err := dl.CombinedOutput(); err != nil {
		t.Fatalf("filling the cache: %v\n%s", err, out)
	}
	// The proxy is gone: only the cache is left.
	c, _ := fmtCompiler(withEnv(append(cached, "GOPROXY=https://proxy.invalid")...))

	src := "import go \"example.com/shape@v1.0.0\"\np := shape.origin()\nprint(p[\"x\"])\n"
	want := "import go \"example.com/shape@v1.0.0\"\np := shape.origin()\nprint(p.x)\n"
	if got := c.RewriteGoFieldIndexes(src, "t.wsk"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The build keeps the environment it always had, less GOROOT: only fmt goes
// offline.
func TestBuildGoCommandsKeepTheirEnvironment(t *testing.T) {
	t.Parallel()
	c := New(nil)
	c.SetEnv(withEnv(
		"GOROOT=/nowhere",
		"GOPROXY=https://proxy.example",
		"GOTOOLCHAIN=local", // as CI sets it
		// Set here rather than inherited: a GOFLAGS of the developer's own
		// would otherwise decide what the test sees.
		"GOFLAGS=-modcacherw",
	))
	env := c.goCommandEnv()
	// What the user set reaches the go command as it was set: fmt's offline
	// settings would have turned GOPROXY off and added -mod=mod to GOFLAGS.
	for _, want := range []string{"GOPROXY=https://proxy.example", "GOTOOLCHAIN=local", "GOFLAGS=-modcacherw"} {
		if !slices.Contains(settled(env), want) {
			t.Errorf("a build's go commands did not get %s: %q", want, env)
		}
	}
	for _, kv := range env {
		if strings.HasPrefix(kv, "GOROOT=") {
			t.Errorf("a build's go commands were given GOROOT: %q", kv)
		}
	}
}
