package cli

import (
	"os"
	"strings"
	"sync"
	"testing"
)

// testEnvs holds the runEnv each test set (see setEnv), by the test's name: a
// test sets what its commands run with on its own, and not on the process
// or the package's variables, so that tests run side by side.
var testEnvs = struct {
	sync.Mutex
	byName map[string]*runEnv
}{byName: map[string]*runEnv{}}

// nearestEnv answers the runEnv set by the test called name or by its nearest
// parent, nil when none set one. testEnvs is locked.
func nearestEnv(name string) *runEnv {
	for {
		if e, ok := testEnvs.byName[name]; ok {
			return e
		}
		i := strings.LastIndex(name, "/")
		if i < 0 {
			return nil
		}
		name = name[:i]
	}
}

// envOf answers the runEnv the test t runs the commands with: the one it
// set, or its nearest parent's, or the process's own.
func envOf(t testing.TB) *runEnv {
	testEnvs.Lock()
	defer testEnvs.Unlock()
	if e := nearestEnv(t.Name()); e != nil {
		return e
	}
	return &runEnv{}
}

// setEnv answers the test's own runEnv, for it to set what its commands run
// with: made the first time from its parent's, and dropped when the test
// ends.
func setEnv(t testing.TB) *runEnv {
	t.Helper()
	testEnvs.Lock()
	defer testEnvs.Unlock()
	name := t.Name()
	if e, ok := testEnvs.byName[name]; ok {
		return e
	}
	e := &runEnv{}
	if parent := nearestEnv(name); parent != nil {
		*e = *parent
	}
	testEnvs.byName[name] = e
	t.Cleanup(func() {
		testEnvs.Lock()
		defer testEnvs.Unlock()
		delete(testEnvs.byName, name)
	})
	return e
}

// setenv has the commands of the test read value for the variable name of
// the environment, as t.Setenv would have the whole process read it.
func setenv(t testing.TB, name, value string) {
	t.Helper()
	e := setEnv(t)
	prev := e.getenv
	if prev == nil {
		prev = os.Getenv
	}
	e.getenv = func(n string) string {
		if n == name {
			return value
		}
		return prev(n)
	}
}

// A subtest runs with what its parent set, and what it sets is its own.
func TestASubtestTakesItsParentsEnv(t *testing.T) {
	t.Parallel()
	setenv(t, "WHISKER_ENV_PROBE", "parent")
	t.Run("reads", func(t *testing.T) {
		t.Parallel()
		if got := envOf(t).env("WHISKER_ENV_PROBE"); got != "parent" {
			t.Errorf("the subtest read %q", got)
		}
	})
	t.Run("sets", func(t *testing.T) {
		setenv(t, "WHISKER_ENV_PROBE", "child")
		if got := envOf(t).env("WHISKER_ENV_PROBE"); got != "child" {
			t.Errorf("the subtest read %q", got)
		}
	})
	if got := envOf(t).env("WHISKER_ENV_PROBE"); got != "parent" {
		t.Errorf("the parent read %q", got)
	}
}
