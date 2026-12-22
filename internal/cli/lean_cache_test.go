package cli

// SetLeanCache has prove build Whisker's Lean library in dir, for the tests
// of the package cli_test: TestMain gives them a folder of their own.
func SetLeanCache(dir string) { leanCache = dir }
