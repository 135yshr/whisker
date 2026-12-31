package compiler

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/135yshr/whisker/internal/cleanup"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goeffect"
	"github.com/135yshr/whisker/pkg/gopkg"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/types"
)

// goImportPaths lists the Go packages a program imports with `import go`, once
// each, in a settled order.
func goImportPaths(prog *ast.Program) []string {
	var paths []string
	for _, stmt := range prog.Stmts {
		if fs, ok := stmt.(*ast.FetchStmt); ok && fs.Go && !slices.Contains(paths, fs.Path) {
			paths = append(paths, fs.Path)
		}
	}
	slices.Sort(paths)
	return paths
}

// buildSite is the directory a program is built in. It exists before the Go is
// made, because the names a Go package exports are read from it: a package that
// has to be fetched is only reachable once the directory is a module.
type buildSite struct {
	dir string
	// srcPath is the .wsk file being built. The Go module it sits in, if any,
	// is looked for from its directory.
	srcPath string
	// userDir is the directory of the user's own module once it is part of the
	// build's go.mod, and "" while it is not.
	userDir string
	// userPath is the module path of the user's module, set with userDir.
	userPath string
	// goMod is the user's go.mod when its versions are used, or nil.
	goMod *userModule
	// prepared is set once go.mod is written and the pins are fetched, so that
	// finishing the directory does not do it twice.
	prepared bool
	// effects judges the Go of the build, once it is prepared for a program
	// that imports some.
	effects *goeffect.Analyzer
	// modules are the modules the program's Go imports are read from, and deps
	// the packages they are built from (see GoDeps).
	modules []GoModule
	deps    map[string]string
	// file is the user's go.mod, whether or not its versions are used, for
	// what is said of the modules read; nil when there is none to read.
	file *userModule
}

// startsPlainly reports whether the package path, of a module, does nothing
// when the program starts but give its variables their values.
func (s *buildSite) startsPlainly(path string) bool {
	return startsPlainly(s.effects, path)
}

// startEffect is what the package path is known to do when the program starts
// but that, or nil where it was not judged.
func (s *buildSite) startEffect(path string) *goeffect.Effect {
	if s.effects == nil || s.effects.IsStd(path) {
		return nil
	}
	return s.effects.Init(path)
}

// startsPlainly is that judgement, of effects, which is nil where nothing was
// judged: nothing is then known to start so.
func startsPlainly(effects *goeffect.Analyzer, path string) bool {
	return effects != nil && !effects.IsStd(path) && effects.Init(path) == nil
}

// newBuildSite makes a temporary build directory.
func newBuildSite(pattern, srcPath string) (*buildSite, error) {
	// The one who releases the site removes it; an interrupt does where none
	// gets to.
	dir, _, err := cleanup.MkdirTemp(pattern)
	if err != nil {
		return nil, fmt.Errorf("error: Cannot create temp dir: %w", err)
	}
	return &buildSite{dir: dir, srcPath: srcPath}, nil
}

// goEnv gives the generator a way to read the names of the Go packages the
// program imports. It is nil for a program that imports none, which keeps the
// flow it always had.
//
// With a build site, the directory is made a module first, with the program's
// pins fetched and its imports in a stub main.go, so that go list can reach
// whatever the program imports. Without one — the Go is only being shown — the
// standard library is read with go list outside any module, and a package that
// cannot be found that way leaves its members to the spelling rule rather than
// failing, since nothing is being built.
func (c *Compiler) goEnv(prog *ast.Program, site *buildSite) (goEnv, error) {
	paths := goImportPaths(prog)
	if len(paths) == 0 {
		return goEnv{}, nil
	}
	if err := checkGoImportPaths(paths); err != nil {
		return goEnv{}, err
	}
	var src gopkg.Source
	var lister gopkg.Lister
	switch site {
	case nil:
		// Nothing is built, so the packages are read where the command runs,
		// in its own environment: a go.work there is read as go list reads it.
		lister = c.goList(c.dir, c.goCommandEnv())
		src = gopkg.Lenient(gopkg.NewSource(lister, paths...))
	default:
		if err := c.prepareBuildDir(site, paths); err != nil {
			return goEnv{}, site.withGoWorkNote(err)
		}
		site.prepared = true
		lister = c.goList(site.dir, c.buildSiteEnv())
		if c.newGoSource != nil {
			src = c.newGoSource(site.dir)
		} else {
			src = gopkg.NewSource(lister, paths...)
		}
	}
	// The types are read when a member is asked for, from the same directory
	// and in the same environment as the names.
	targetDir := c.dir
	if site != nil {
		targetDir = site.dir
	}
	targetOf := sync.OnceValue(func() goTarget { return c.goTargetOf(targetDir) })
	load := newTypesLoader(lister, targetOf)
	pkgs := newGoPackages(src, load)
	var target goTarget
	if site != nil {
		target = targetOf()
		site.effects = newEffects(site.userPath, paths, target, lister, load)
		pkgs.(*goPackages).effects = site.effects
		pkgs.(*goPackages).modules = site.modules
		pkgs.(*goPackages).deps = site.deps
	}
	switch {
	case site != nil && site.userPath != "":
		pkgs.(*goPackages).reader = newModuleReader(site.userPath, site.userDir, paths, target, lister, load)
	case slices.ContainsFunc(paths, goreader.IsStdPackage):
		// No package of a module of the user's is imported, but one of
		// the standard library whose functions verify models is: a reader
		// of no module reads those. It reads them where nothing is built
		// too, so that what is pure is the same for transpile as for run.
		if site == nil {
			target = targetOf()
		}
		pkgs.(*goPackages).reader = newModuleReader("", "", paths, target, lister, load)
	}
	return goEnv{src: src, pkgs: pkgs}, nil
}

// goEnv is what a program's Go imports are read through: the names for the
// generator and the same packages for the checker. Both are nil for a program
// that imports no Go.
type goEnv struct {
	src  gopkg.Source
	pkgs types.GoPackages
}

// prepareBuildDir makes dir a module that imports paths: go.mod, the pinned
// versions, a main.go that only imports them, and a go mod tidy to resolve
// them. The real main.go replaces the stub later.
func (c *Compiler) prepareBuildDir(site *buildSite, paths []string) error {
	dir := site.dir
	um, err := c.writeSiteGoMod(site, paths)
	if err != nil {
		return err
	}
	if um != nil {
		if err := um.checkPackages(paths); err != nil {
			return err
		}
	}
	if said, err := c.fetchGoPins(dir); err != nil {
		return site.blame(said, err)
	}
	var stub strings.Builder
	stub.WriteString("package main\n\n")
	for _, p := range paths {
		fmt.Fprintf(&stub, "import _ %q\n", p)
	}
	stub.WriteString("\nfunc main() {}\n")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(stub.String()), 0o644); err != nil {
		return fmt.Errorf("error: Cannot write main.go: %w", err)
	}
	if said, err := c.tidy(dir); err != nil {
		return site.blame(said, err)
	}
	if err := c.checkImportsAllowed(dir); err != nil {
		return err
	}
	listed, listErr := c.listDeps(dir, paths)
	if listErr != nil {
		return listErr
	}
	if refused := c.checkPins(dir, listed); refused != nil {
		return refused
	}
	if refused := c.refuseCopyBeside(site.srcPath, listed, paths); refused != nil {
		return refused
	}
	site.deps = depsOf(listed)
	site.modules = c.modulesRead(listed, paths, um, site.goMod, site.file)
	if c.onModules != nil {
		c.onModules(site.modules)
	}
	return nil
}

// checkImportsAllowed refuses an import that Go finds but does not let the
// build module's package make, such as an internal package outside the tree
// it belongs to, or another program's main package. go mod tidy and reading
// the types let both through, and only go build would refuse them: go list
// over the stub, which imports exactly the program's Go packages, finds them
// for check and verify too.
func (c *Compiler) checkImportsAllowed(dir string) error {
	cmd := c.goCommand(dir, "list", "-e", "-f", "{{with .Error}}{{.Err}}{{end}}", ".")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("error: go list failed: %w", err)
	}
	if why := strings.TrimSpace(out.String()); why != "" {
		return fmt.Errorf("error: Go does not allow this program's import: %s", why)
	}
	return nil
}

// writeSiteGoMod writes the build module's go.mod for site, and records in the
// site the user's module when the go.mod holds it, and the user's go.mod when
// what it requires is used. It answers that module, or nil.
//
// The directory is recorded as soon as the program is known to import the
// module, before its go.mod is read, so that a go.mod that cannot be read
// still gets the word on go.work (see withGoWorkNote).
func (c *Compiler) writeSiteGoMod(site *buildSite, paths []string) (*userModule, error) {
	mod, err := c.writeBuildMod(site.dir, site.srcPath, paths)
	site.userDir = mod.dir
	site.goMod = mod.goMod
	site.file = mod.goMod
	if site.file == nil && len(paths) > 0 {
		// Only to say where a version differs from what it requires, so one
		// that cannot be read is passed over, and nothing is said of it.
		if found := findUserModuleDir(site.srcPath); found != "" {
			quiet := c.goStderr
			c.goStderr = &bytes.Buffer{}
			if um, unread := c.readGoMod(site.dir, found); unread == nil {
				site.file = um
			}
			c.goStderr = quiet
		}
	}
	if mod.module != nil {
		site.userPath = mod.module.path
	}
	return mod.module, err
}

// writeGoMod writes the build module's go.mod into dir, for a program in
// srcPath that imports the Go packages paths.
func (c *Compiler) writeGoMod(dir, srcPath string, paths []string) error {
	_, err := c.writeBuildMod(dir, srcPath, paths)
	return err
}

// buildMod is what a build module's go.mod took from the user's.
type buildMod struct {
	// module is the user's module when the program imports it, and dir is its
	// directory once it is known to, even when its go.mod then cannot be read
	// or used.
	module *userModule
	dir    string
	// goMod is the user's go.mod when its versions are used, or nil.
	goMod *userModule
}

// writeBuildMod writes go.mod into dir. When the program imports packages of
// the Go module its .wsk sits in, that module is added (see userModule). When
// it imports none, but imports with no @version a package of a module that
// go.mod requires or replaces, those requirements are added without the module
// (see requirementsAddition). Either way the user's go.sum goes beside it, and
// the user's module is read and never written.
func (c *Compiler) writeBuildMod(dir, srcPath string, paths []string) (mod buildMod, err error) {
	modRoot := c.findModuleRoot()
	// The user's go.mod is read by the Go toolchain only once the program is
	// known to need it: the module path is taken from the text first.
	if found := findUserModuleDir(srcPath); found != "" && len(paths) > 0 {
		var unpinned []string
		for _, p := range paths {
			if c.goPins[p] == "" && !goeffect.IsStdPath(p) {
				unpinned = append(unpinned, p)
			}
		}
		// Where every import names its version, a go.mod that cannot be read
		// is no user module: the build goes on, and fails by itself if an
		// import really needed it.
		text, readErr := os.ReadFile(filepath.Join(found, "go.mod"))
		switch {
		case readErr != nil && len(unpinned) > 0:
			// What it says of them is not known, and the latest version
			// may not be it.
			return mod, fmt.Errorf("error: Cannot read %s: %w\nerror: it says which version to read of what is imported with no @version; make it readable, or name a version with @", filepath.Join(found, "go.mod"), readErr)
		case readErr != nil:
		case importsModule(paths, modulePath(string(text))):
			mod.dir = found
			if mod.module, err = c.readUserModule(dir, found); err != nil {
				return mod, err
			}
			mod.goMod = mod.module
		case len(unpinned) > 0:
			// Which version of them to read is what go.mod says, so one that
			// cannot be read is an error and not the latest version.
			um, readErr := c.readGoMod(dir, found)
			if readErr != nil {
				return mod, fmt.Errorf("%w\nerror: it says which version to read of what is imported with no @version; correct it, or name a version with @", readErr)
			}
			if slices.ContainsFunc(unpinned, func(p string) bool { return um.providerOf(p) != "" }) {
				mod.goMod = um
			}
		}
	}
	module := buildModuleName
	if mod.module != nil {
		module = mod.module.buildModulePath(srcPath)
	}
	modContent, err := buildModContentFor(module, goVersionFor(modRoot), modRoot)
	if err != nil {
		return mod, err
	}
	if um := mod.goMod; um != nil {
		var skip []string
		if modRoot != "" {
			skip = append(skip, whiskerModulePath)
		}
		// A version named with @ is read, whatever go.mod replaces it with.
		pinned, err := c.pinnedReplaces(um, modRoot)
		if err != nil {
			return mod, err
		}
		skip = append(skip, pinned...)
		add := um.requirementsAddition
		if mod.module != nil {
			add = um.goModAddition
		}
		lines, err := add(skip...)
		if err != nil {
			return mod, err
		}
		modContent += lines
		if sum, err := os.ReadFile(filepath.Join(um.dir, "go.sum")); err == nil {
			if err := os.WriteFile(filepath.Join(dir, "go.sum"), sum, 0o644); err != nil {
				return mod, fmt.Errorf("error: Cannot write go.sum: %w", err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(modContent), 0o644); err != nil {
		return mod, fmt.Errorf("error: Cannot write go.mod: %w", err)
	}
	return mod, nil
}

// pinnedReplaces answers the modules that um replaces and that an import with
// an @ is read from. Which module that is, go says for the version named, in a
// directory that holds no replace that could be of it: the start of the path
// does not say, since a module may lie below another. um's other replaces and
// its excludes are there, since what the module imports is found through them.
// It asks only where a replace could be one.
func (c *Compiler) pinnedReplaces(um *userModule, modRoot string) ([]string, error) {
	var specs, paths, could []string
	for p, v := range c.goPins {
		n := len(could)
		for _, r := range um.replaces {
			if importsModule([]string{p}, r.oldPath) {
				could = append(could, r.oldPath)
			}
		}
		if len(could) > n {
			specs, paths = append(specs, p+"@"+v), append(paths, p)
		}
	}
	if len(specs) == 0 {
		return nil, nil
	}
	slices.Sort(specs)
	slices.Sort(paths)
	dir, remove, err := cleanup.MkdirTemp("whisker-pins-*")
	if err != nil {
		return nil, fmt.Errorf("error: Cannot create temp dir: %w", err)
	}
	defer remove()
	var content strings.Builder
	fmt.Fprintf(&content, "module whisker_pins\n\ngo %s\n", goVersionFor(modRoot))
	um.writeReplaces(&content, could)
	if xerr := um.writeExcludes(&content); xerr != nil {
		return nil, xerr
	}
	if werr := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(content.String()), 0o644); werr != nil {
		return nil, fmt.Errorf("error: Cannot write go.mod: %w", werr)
	}
	if gerr := c.goCommand(dir, append([]string{"get"}, specs...)...).Run(); gerr != nil {
		return nil, fmt.Errorf("error: Cannot fetch %s: %w", strings.Join(specs, " "), gerr)
	}
	listed, err := c.listDeps(dir, paths)
	if err != nil {
		return nil, err
	}
	var modules []string
	for m := range c.pinnedModules(listed) {
		modules = append(modules, m)
	}
	slices.Sort(modules)
	return modules, nil
}

// tidy runs go mod tidy in dir, which also writes go.sum. It answers what the
// command wrote of an error too.
func (c *Compiler) tidy(dir string) (said string, err error) {
	said, err = runSaying(c.goCommand(dir, "mod", "tidy"))
	if err != nil {
		return said, fmt.Errorf("error: go mod tidy failed: %w", err)
	}
	return said, nil
}

// runSaying runs cmd, and answers what it wrote to its error stream, which
// still goes where it did.
func runSaying(cmd *exec.Cmd) (string, error) {
	var said bytes.Buffer
	if cmd.Stderr == nil {
		cmd.Stderr = &said
	} else {
		cmd.Stderr = io.MultiWriter(cmd.Stderr, &said)
	}
	err := cmd.Run()
	return said.String(), err
}

// buildFile is a file of the generated program.
type buildFile struct {
	name, text string
}

// finishBuildDir writes the generated files into the site and leaves it ready
// for go build: the module is set up here unless reading the Go names already
// did it, and go mod tidy runs over the real imports either way.
func (c *Compiler) finishBuildDir(site *buildSite, files ...buildFile) error {
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(site.dir, f.name), []byte(f.text), 0o644); err != nil {
			return fmt.Errorf("error: Cannot write %s: %w", f.name, err)
		}
	}
	if !site.prepared {
		if _, err := c.writeSiteGoMod(site, nil); err != nil {
			return err
		}
		if said, err := c.fetchGoPins(site.dir); err != nil {
			return site.withGoWorkNote(site.blame(said, err))
		}
	}
	if said, err := c.tidy(site.dir); err != nil {
		return site.withGoWorkNote(site.blame(said, err))
	}
	return nil
}

// blame adds to the error of a go command what of the user's go.mod it comes
// from. said is what the command wrote. A requirement of go.mod that could not
// be read is named: it may be one that nothing of the program imports, since
// all of them are taken, so that Go settles on the versions it does for the
// module. Otherwise, where the versions of a module the program imports
// nothing of were used, that is said.
func (s *buildSite) blame(said string, err error) error {
	um := s.goMod
	if um == nil {
		return err
	}
	for _, path := range um.requires {
		version := um.requireVersions[path]
		// How go starts what it says of a module it cannot read.
		if !strings.Contains(said, path+"@"+version+": ") && !strings.Contains(said, path+"@"+version+" (replaced by ") {
			continue
		}
		otherwise := ""
		if s.userPath == "" {
			otherwise = "; or name a version with @ on every import of a module that go.mod requires or replaces, and go.mod is not read"
		}
		return fmt.Errorf("%w\nerror: go.mod requires %s %s, which could not be read. Every requirement of go.mod is read, imported or not, so that the versions are the module's\n"+
			"error: make it readable, or take the requirement out of go.mod if nothing needs it%s", err, path, version, otherwise)
	}
	if s.userPath != "" {
		return err
	}
	return fmt.Errorf("%w (the versions go.mod requires are used; name a version with @ to use another)", err)
}
