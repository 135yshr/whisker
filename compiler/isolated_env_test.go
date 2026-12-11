package compiler_test

import "os"

// isolatedEnv is the environment a test binary runs in: the parent's, with the
// property-test case count and seed set to their defaults, so that a
// WHISKER_PROP_COUNT or WHISKER_PROP_SEED in the shell that runs `go test` cannot
// change what a test expects. A test that wants another value appends it.
func isolatedEnv() []string {
	return append(os.Environ(), "WHISKER_PROP_COUNT=100", "WHISKER_PROP_SEED=")
}
