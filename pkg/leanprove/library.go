package leanprove

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	leanlib "github.com/135yshr/whisker/lean"
)

// Whisker's Lean library (see the package lean) is what every file export
// lean writes imports. Its sources are in the binary; the first prove with a
// Lean builds them in a folder of the user's cache of its own, keyed by
// whisker's version, the Lean toolchain and the sources, and every prove after
// it with that Lean finds them built there. The build runs the user's lean on
// each module, after those it imports: it needs no network, and no Lake.

// LibraryOptions say which Lean the library is built with, and where it is
// kept.
type LibraryOptions struct {
	// Lean is the lean program, the toolchain's own (see ResolveLean), and
	// LeanVersion what it says its version is (see LeanVersion).
	Lean, LeanVersion string
	// Version is whisker's version.
	Version string
	// Cache is the folder the library is built in, a folder of its own for
	// each key: whisker/lean in the user's cache folder when "".
	Cache string
	// compile builds the module at src, in the package root, into olean and
	// ilean, with leanPath on Lean's path; Lean's when nil.
	compile func(ctx context.Context, root, src, olean, ilean, leanPath string) error
}

// LeanRequiredEnv names the environment variable that makes the tests which
// need Lean fail, rather than skip, when the Lean on the PATH is missing or
// one the library is not built with. .githooks/pre-push sets it to 1 for a
// push that changes what they test, so that they cannot pass by skipping.
const LeanRequiredEnv = "WHISKER_REQUIRE_LEAN"

// LeanRequired says whether LeanRequiredEnv is set to 1.
func LeanRequired() bool { return os.Getenv(LeanRequiredEnv) == "1" }

// Library is the library built for one Lean.
type Library struct {
	// Path is the folder Lean finds the library in, to go on LEAN_PATH.
	Path string
	// Built says that this call built it: it was not built before.
	Built bool
}

// leanVersion is the version in what `lean --version` says.
var leanVersion = regexp.MustCompile(`\bversion (\d+)\.(\d+)\.(\d+)(\S*?)[,)\s]`)

// SupportedRange is the range of Lean versions the library is built and
// tested with, as a message says it.
func SupportedRange() string {
	v := func(n [3]int) string { return fmt.Sprintf("%d.%d.%d", n[0], n[1], n[2]) }
	return v(leanlib.MinVersion) + " up to, but not including, " + v(leanlib.BelowVersion)
}

// SupportedLean says whether the library is built and tested with the Lean
// whose --version says version, and why not when it is not. A release
// candidate or a nightly of the version that ends the range is outside it.
func SupportedLean(version string) error {
	m := leanVersion.FindStringSubmatch(version + " ")
	if m == nil {
		return fmt.Errorf("whisker's Lean library needs Lean %s, and the version of this Lean could not be read (it says %q)", SupportedRange(), strings.TrimSpace(version))
	}
	var n [3]int
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	if slices.Compare(n[:], leanlib.MinVersion[:]) < 0 || slices.Compare(n[:], leanlib.BelowVersion[:]) >= 0 {
		return fmt.Errorf("whisker's Lean library needs Lean %s, and this is Lean %s%s: install a Lean of that range, or give its path with -lean", SupportedRange(), strings.Join(m[1:4], "."), m[4])
	}
	return nil
}

// BuildLibrary answers the library built for the Lean of opts, building it
// first when it is not built for this version of whisker and this Lean. A
// Lean outside the supported range is refused, and so is a library that did
// not build, with what Lean said; nothing of it is kept.
func BuildLibrary(ctx context.Context, opts LibraryOptions) (Library, error) {
	if err := SupportedLean(opts.LeanVersion); err != nil {
		return Library{}, err
	}
	cache := opts.Cache
	if cache == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			return Library{}, fmt.Errorf("there is no cache folder to build whisker's Lean library in: %w", err)
		}
		cache = filepath.Join(dir, "whisker", "lean")
	}
	sources, err := librarySources()
	if err != nil {
		return Library{}, err
	}
	dir := filepath.Join(cache, libraryKey(opts, sources))
	lib := Library{Path: filepath.Join(dir, "build")}
	if info, statErr := os.Stat(lib.Path); statErr == nil && info.IsDir() {
		return lib, nil
	}
	if err = os.MkdirAll(cache, 0o755); err != nil {
		return Library{}, fmt.Errorf("cannot make the folder for whisker's Lean library: %w", err)
	}
	// The library is built in a folder of its own, then renamed into place:
	// a folder of the key is a library that built whole, and two proves that
	// build it at once each answer one.
	tmp, err := os.MkdirTemp(cache, ".build-*")
	if err != nil {
		return Library{}, fmt.Errorf("cannot make the folder for whisker's Lean library: %w", err)
	}
	defer os.RemoveAll(tmp)
	if err := buildLibrary(ctx, opts, sources, tmp); err != nil {
		return Library{}, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		if info, serr := os.Stat(lib.Path); serr == nil && info.IsDir() {
			return lib, nil
		}
		return Library{}, fmt.Errorf("cannot keep whisker's Lean library in %s: %w", dir, err)
	}
	lib.Built = true
	return lib, nil
}

// librarySources reads the sources of the library, by their paths.
func librarySources() (map[string][]byte, error) {
	sources := map[string][]byte{}
	err := fs.WalkDir(leanlib.Sources, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := leanlib.Sources.ReadFile(p)
		sources[p] = data
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("cannot read whisker's Lean library: %w", err)
	}
	return sources, nil
}

// libraryKey names the folder of the library built for opts: whisker's
// version and Lean's, and a hash of the sources and of what Lean says it is,
// commit and platform included.
func libraryKey(opts LibraryOptions, sources map[string][]byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00", opts.Version, opts.LeanVersion)
	for _, p := range sortedPaths(sources) {
		fmt.Fprintf(h, "%s\x00%d\x00", p, len(sources[p]))
		h.Write(sources[p])
	}
	version := "dev"
	if opts.Version != "" {
		version = opts.Version
	}
	lean := "unknown"
	if m := leanVersion.FindStringSubmatch(opts.LeanVersion + " "); m != nil {
		lean = strings.Join(m[1:4], ".") + m[4]
	}
	return safeName(version) + "-lean" + safeName(lean) + "-" + hex.EncodeToString(h.Sum(nil))[:12]
}

// safeName keeps the letters, digits, dots and dashes of s, for a folder's
// name.
func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
			return r
		}
		return '_'
	}, s)
}

func sortedPaths(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// importLine is a module a source imports.
var importLine = regexp.MustCompile(`(?m)^import (\S+)`)

// buildLibrary writes the sources to dir/src and builds each module into
// dir/build, after the modules of the library it imports.
func buildLibrary(ctx context.Context, opts LibraryOptions, sources map[string][]byte, dir string) error {
	root, out := filepath.Join(dir, "src"), filepath.Join(dir, "build")
	for p, data := range sources {
		file := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			return err
		}
	}
	compile := opts.compile
	if compile == nil {
		compile = leanCompile(opts.Lean)
	}
	done := map[string]bool{}
	var visit func(p string) error
	visit = func(p string) error {
		if done[p] {
			return nil
		}
		done[p] = true
		for _, m := range importLine.FindAllStringSubmatch(string(sources[p]), -1) {
			dep := strings.ReplaceAll(m[1], ".", "/") + ".lean"
			if _, ok := sources[dep]; ok {
				if err := visit(dep); err != nil {
					return err
				}
			}
		}
		stem := filepath.Join(out, filepath.FromSlash(strings.TrimSuffix(p, path.Ext(p))))
		if err := compile(ctx, root, filepath.Join(root, filepath.FromSlash(p)), stem+".olean", stem+".ilean", out); err != nil {
			return fmt.Errorf("whisker's Lean library did not build with %s: %w", strings.TrimSpace(opts.LeanVersion), err)
		}
		return nil
	}
	for _, p := range sortedPaths(sources) {
		if err := visit(p); err != nil {
			return err
		}
	}
	return nil
}

// leanCompile builds a module with the lean program at bin.
func leanCompile(bin string) func(ctx context.Context, root, src, olean, ilean, leanPath string) error {
	return func(ctx context.Context, root, src, olean, ilean, leanPath string) error {
		if err := os.MkdirAll(filepath.Dir(olean), 0o755); err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, bin, "-R", root, "-o", olean, "-i", ilean, src)
		cmd.Dir = root
		cmd.Env = LeanEnv(leanPath)
		cmd.WaitDelay = waitDelay
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			return fmt.Errorf("lean did not finish: %w", ctx.Err())
		}
		if err != nil {
			if msg := strings.TrimSpace(string(out)); msg != "" {
				return errors.New(msg)
			}
			return err
		}
		return nil
	}
}

// leanVariables are the variables Lean, or the elan that starts it, is given
// of the user's environment: where programs, libraries and temporary files
// are, and its own settings. Lean reads a file others may have written, so
// what else the environment holds, a token or a password, stays out of it.
var leanVariables = []string{
	"PATH", "HOME", "TMPDIR", "LD_LIBRARY_PATH", "DYLD_LIBRARY_PATH", "LANG", "LC_ALL",
	"NIX_LD", "NIX_LD_LIBRARY_PATH", "LOCALE_ARCHIVE",
	// Windows.
	"SYSTEMROOT", "SYSTEMDRIVE", "WINDIR", "COMSPEC", "PATHEXT", "TEMP", "TMP", "USERPROFILE", "APPDATA", "LOCALAPPDATA",
}

// LeanEnv is the environment Lean is run in: leanVariables and the variables
// of Lean and elan alone, with lib, when it is not "", ahead of what LEAN_PATH
// holds already.
func LeanEnv(lib string) []string {
	return leanEnv(os.Environ(), lib)
}

func leanEnv(environ []string, lib string) []string {
	var out []string
	value := lib
	for _, kv := range environ {
		name, old, _ := strings.Cut(kv, "=")
		// Windows takes a name in any case.
		name = strings.ToUpper(name)
		switch {
		case name == "LEAN_PATH":
			if value != "" && old != "" {
				value += string(filepath.ListSeparator)
			}
			value += old
		case slices.Contains(leanVariables, name), strings.HasPrefix(name, "LEAN_"), strings.HasPrefix(name, "ELAN_"):
			out = append(out, kv)
		}
	}
	if value != "" {
		out = append(out, "LEAN_PATH="+value)
	}
	return out
}
