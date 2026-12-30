package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goeffect"
)

// userModule is the Go module a .wsk file sits in: the one a program may import
// packages of with `import go`.
type userModule struct {
	path     string // the module path, from its go.mod
	dir      string // the directory holding its go.mod, absolute
	replaces []userReplace
	requires []string // the module paths of its require directives
	// requireVersions is the version each of them is required at.
	requireVersions map[string]string
	// excludes are the versions the module's go.mod excludes, path and
	// version.
	excludes [][2]string
}

// userReplace is one replace directive of the user's go.mod.
type userReplace struct {
	oldPath, oldVersion string
	newPath, newVersion string
}

// findUserModuleDir walks up from the directory of srcPath and answers the
// directory of the first go.mod it meets, or "" when there is none. The whisker
// source tree is not the user's module: it is linked by findModuleRoot, as it
// always was, so it answers "" too.
func findUserModuleDir(srcPath string) string {
	abs, err := filepath.Abs(srcPath)
	if err != nil {
		return ""
	}
	dir := filepath.Dir(abs)
	for {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !info.IsDir() {
			if isWhiskerModuleRoot(dir) {
				return ""
			}
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// importsModule reports whether any of the import paths is the module path or
// lies below it.
func importsModule(paths []string, module string) bool {
	for _, p := range paths {
		if p == module || strings.HasPrefix(p, module+"/") {
			return true
		}
	}
	return false
}

// readUserModule reads the go.mod of the module in dir with `go mod edit
// -json`, which only reads. The command is run in the build directory, not in
// the user's, with the go.mod named by its absolute path and no toolchain
// switch, so nothing is looked up for a go line the local toolchain does not
// know.
func (c *Compiler) readUserModule(buildDir, dir string) (*userModule, error) {
	um, err := c.readGoMod(buildDir, dir)
	if err != nil {
		return nil, err
	}
	if !validModulePath(um.path) {
		return nil, fmt.Errorf("error: %s: the module path %q is not one that can be used", um.goMod(), um.path)
	}
	return um, nil
}

// readGoMod is readUserModule with no rule for the module path, for a program
// that imports nothing of the module and takes only its requirements.
func (c *Compiler) readGoMod(buildDir, dir string) (*userModule, error) {
	gomod := filepath.Join(dir, "go.mod")
	cmd := c.goCommand(buildDir, "mod", "edit", "-json", gomod)
	cmd.Env = append(cmd.Env, "GOTOOLCHAIN=local")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("error: Cannot read %s: %w", gomod, err)
	}
	var mod struct {
		Module  struct{ Path string }
		Require []struct{ Path, Version string }
		Exclude []struct{ Path, Version string }
		Replace []struct {
			Old struct{ Path, Version string }
			New struct{ Path, Version string }
		}
	}
	if err := json.Unmarshal(out.Bytes(), &mod); err != nil {
		return nil, fmt.Errorf("error: Cannot read %s: %w", gomod, err)
	}
	um := &userModule{path: mod.Module.Path, dir: dir, requireVersions: map[string]string{}}
	for _, r := range mod.Replace {
		rep := userReplace{r.Old.Path, r.Old.Version, r.New.Path, r.New.Version}
		if err := rep.check(); err != nil {
			return nil, fmt.Errorf("error: %s: replace %s: %w", gomod, rep, err)
		}
		um.replaces = append(um.replaces, rep)
	}
	for _, x := range mod.Exclude {
		um.excludes = append(um.excludes, [2]string{x.Path, x.Version})
	}
	for _, r := range mod.Require {
		um.requires = append(um.requires, r.Path)
		um.requireVersions[r.Path] = r.Version
	}
	return um, nil
}

// goMod is the path of the module's go.mod.
func (um *userModule) goMod() string { return filepath.Join(um.dir, "go.mod") }

// namedModules are the module paths the user's go.mod names in its require
// and replace directives, its own excepted.
func (um *userModule) namedModules() []string {
	var named []string
	for _, r := range um.requires {
		if r != um.path {
			named = append(named, r)
		}
	}
	for _, r := range um.replaces {
		if r.oldPath != um.path {
			named = append(named, r.oldPath)
		}
	}
	return named
}

// providedByNamedModule reports whether a module the user's go.mod names, one
// with a longer path than the user's module, holds the import path p: such a
// package is reached through that module, as the user's own Go code reaches
// it, and not looked for in the user's directory.
func (um *userModule) providedByNamedModule(p string) bool {
	for _, m := range um.namedModules() {
		if len(m) > len(um.path) && (p == m || strings.HasPrefix(p, m+"/")) {
			return true
		}
	}
	return false
}

// String writes a replace directive the way go.mod does, quoted for a message.
func (r userReplace) String() string {
	s := r.oldPath
	if r.oldVersion != "" {
		s += " " + r.oldVersion
	}
	s += " => " + r.newPath
	if r.newVersion != "" {
		s += " " + r.newVersion
	}
	return fmt.Sprintf("%q", s)
}

// validModulePath reports whether s is a module path as Go writes one: letters,
// digits and -._~+ between slashes, and not a flag. The go.mod it came from is
// the user's, and what is taken from it is written into another go.mod, so
// nothing that could end a line or start another directive passes.
func validModulePath(s string) bool {
	// An empty element would make // in the path, which go.mod reads as a
	// comment, and a leading or trailing slash is no path.
	if s == "" || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "/") || strings.HasSuffix(s, "/") || strings.Contains(s, "//") {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("-._~+/", r):
		default:
			return false
		}
	}
	return true
}

// validDirectory reports whether s can be written as a directory in a
// replace: it is quoted when written, so only what a quoted string cannot hold
// is refused.
func validDirectory(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// check refuses a replace whose parts could not be written safely.
func (r userReplace) check() error {
	if !validModulePath(r.oldPath) {
		return fmt.Errorf("%q is not a module path", r.oldPath)
	}
	if r.oldVersion != "" && !semverLike.MatchString(r.oldVersion) {
		return fmt.Errorf("%q is not a module version", r.oldVersion)
	}
	if r.newVersion == "" {
		if !validDirectory(r.newPath) {
			return fmt.Errorf("%q is not a directory that can be used", r.newPath)
		}
		return nil
	}
	if !validModulePath(r.newPath) {
		return fmt.Errorf("%q is not a module path", r.newPath)
	}
	if !semverLike.MatchString(r.newVersion) {
		return fmt.Errorf("%q is not a module version", r.newVersion)
	}
	return nil
}

// goModAddition is what is added to the build module's go.mod so that the
// user's module can be imported: a require, a replace to its directory, and the
// user's own replace directives, which Go does not read from a module that is
// not the main one. A directory path is made absolute against the user's
// module.
//
// A replace of the user's module itself, or of the whisker runtime when that
// is already replaced, would be a second replacement of one module, so it is
// left out.
func (um *userModule) goModAddition(skip ...string) (string, error) {
	gomod := filepath.Join(um.dir, "go.mod")
	if !validModulePath(um.path) {
		return "", fmt.Errorf("error: %s: the module path %q is not one that can be used", gomod, um.path)
	}
	if !validDirectory(um.dir) {
		return "", fmt.Errorf("error: %s: the directory %q is not one that can be used", gomod, um.dir)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nrequire %s %s\n\nreplace %s => %s\n", um.path, requiredVersion(um.path), um.path, strconv.Quote(um.dir))
	um.writeReplaces(&b, skip)
	if err := um.writeExcludes(&b); err != nil {
		return "", err
	}
	return b.String(), nil
}

// requirementsAddition is what is added to the build module's go.mod for a
// program that imports nothing of the user's module but something the module's
// go.mod requires or replaces: every requirement, the indirect ones included,
// so that Go settles on the versions it does for the module itself, and every
// replace.
func (um *userModule) requirementsAddition(skip ...string) (string, error) {
	if !validDirectory(um.dir) {
		return "", fmt.Errorf("error: %s: the directory %q is not one that can be used", um.goMod(), um.dir)
	}
	var b strings.Builder
	b.WriteString("\n")
	for _, path := range um.requires {
		// The runtime is required at whisker's own version, and a module
		// does not require itself.
		if path == um.path || path == whiskerModulePath {
			continue
		}
		version := um.requireVersions[path]
		if !validModulePath(path) || !semverLike.MatchString(version) {
			return "", fmt.Errorf("error: %s: require %q %q is not one that can be used", um.goMod(), path, version)
		}
		fmt.Fprintf(&b, "require %s %s\n", path, version)
	}
	um.writeReplaces(&b, skip)
	if err := um.writeExcludes(&b); err != nil {
		return "", err
	}
	return b.String(), nil
}

// writeExcludes writes the module's exclude directives to b: without them a
// version the module does not take could be the one selected.
func (um *userModule) writeExcludes(b *strings.Builder) error {
	for _, x := range um.excludes {
		if !validModulePath(x[0]) || !semverLike.MatchString(x[1]) {
			return fmt.Errorf("error: %s: exclude %q %q is not one that can be used", um.goMod(), x[0], x[1])
		}
		fmt.Fprintf(b, "exclude %s %s\n", x[0], x[1])
	}
	return nil
}

// writeReplaces writes the module's replace directives to b, but for those of
// the modules in skip and of the module itself.
func (um *userModule) writeReplaces(b *strings.Builder, skip []string) {
	for _, r := range um.replaces {
		if r.oldPath == um.path || slices.Contains(skip, r.oldPath) {
			continue
		}
		target := r.newPath
		if r.newVersion == "" {
			if !filepath.IsAbs(target) {
				target = filepath.Join(um.dir, filepath.FromSlash(target))
			}
			target = strconv.Quote(target)
		}
		old := r.oldPath
		if r.oldVersion != "" {
			old += " " + r.oldVersion
		}
		if r.newVersion != "" {
			target += " " + r.newVersion
		}
		fmt.Fprintf(b, "replace %s => %s\n", old, target)
	}
}

// providerOf answers the module that the go.mod requires or replaces and that
// holds the import path p, the longest such, or "".
func (um *userModule) providerOf(p string) string {
	best := ""
	for _, m := range um.namedModules() {
		if len(m) > len(best) && (p == m || strings.HasPrefix(p, m+"/")) {
			best = m
		}
	}
	return best
}

// buildModulePath is the module path of the build module when the user's module
// is added to it, for a program in srcPath: a path below the directory of the
// .wsk file, so that the program may import the internal packages a Go file in
// that directory may. Its last element names no file or directory there: a
// package of the user's module at that path would make the build module's own
// package ambiguous. Nor is it a module the user's go.mod names (see
// namesModuleAt), which the build would then take for itself. The first of
// whisker_build, whisker_build2, whisker_build3, ... that is free is taken.
//
// A directory whose path cannot be written as an import path, or that lies in
// a module the go.mod names (see providedByNamedModule), gives a name at the
// module's root instead.
func (um *userModule) buildModulePath(srcPath string) string {
	if abs, err := filepath.Abs(srcPath); err == nil {
		dir := filepath.Dir(abs)
		if rel, err := filepath.Rel(um.dir, dir); err == nil {
			rel = filepath.ToSlash(rel)
			switch {
			case rel == ".":
			case importPathElements(rel) && !um.providedByNamedModule(um.path+"/"+rel):
				return um.freeBuildModulePath(dir, um.path+"/"+rel)
			}
		}
	}
	return um.freeBuildModulePath(um.dir, um.path)
}

// freeBuildModulePath answers the first name prefix/whisker_build[N] that is
// free: nothing at whisker_build[N] in dir, and no module of the go.mod there
// (see namesModuleAt). The directory and the go.mod hold finitely many names,
// so one is free.
func (um *userModule) freeBuildModulePath(dir, prefix string) string {
	name := buildModuleName
	for i := 2; ; i++ {
		path := prefix + "/" + name
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil && !um.namesModuleAt(path) {
			return path
		}
		name = buildModuleName + strconv.Itoa(i)
	}
}

var (
	importPathElement = regexp.MustCompile(`^[A-Za-z0-9_.+~][A-Za-z0-9_.+~\-]*$`)
	windowsShortName  = regexp.MustCompile(`~\d+$`)
)

// importPathElements reports whether each element of the slash-separated rel
// is one Go takes in an import path, with nothing it treats specially: letters,
// digits and -._~+ only, not "." or "..", no leading dash or trailing dot (a
// leading dot, as in .hidden, is one Go takes), no name Windows reserves or
// that looks like a Windows short name (a tilde and digits at the end), and no
// vendor or testdata directory.
func importPathElements(rel string) bool {
	for elem := range strings.SplitSeq(rel, "/") {
		if !importPathElement.MatchString(elem) || strings.HasSuffix(elem, ".") || elem == "vendor" || elem == "testdata" {
			return false
		}
		short, _, _ := strings.Cut(elem, ".")
		if slices.ContainsFunc(windowsReservedNames, func(bad string) bool { return strings.EqualFold(bad, short) }) || windowsShortName.MatchString(short) {
			return false
		}
	}
	return true
}

// windowsReservedNames are the file names Windows reserves, which Go refuses
// as elements of a module path.
var windowsReservedNames = []string{
	"CON", "PRN", "AUX", "NUL",
	"COM0", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
	"LPT0", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9",
}

// namesModuleAt reports whether the user's go.mod names a module (see
// namedModules) at path, below it, or, for one longer than the user's own
// module, above it: a build module there would be that module, or share its
// packages.
func (um *userModule) namesModuleAt(path string) bool {
	for _, m := range um.namedModules() {
		if m == path || strings.HasPrefix(m, path+"/") || len(m) > len(um.path) && strings.HasPrefix(path, m+"/") {
			return true
		}
	}
	return false
}

var (
	majorSuffix = regexp.MustCompile(`/v(\d+)$`)
	gopkgInPath = regexp.MustCompile(`^gopkg\.in/.*\.v(\d+)(-unstable)?$`)
)

// requiredVersion is the version the build module requires the user's module
// at: one of the major version its path names (v2.0.0 for .../v2, v3.0.0 for
// gopkg.in/x.v3), and v0.0.0 for a path that names none.
func requiredVersion(path string) string {
	if m := majorSuffix.FindStringSubmatch(path); len(m) == 2 && m[1] != "0" && m[1] != "1" {
		return "v" + m[1] + ".0.0"
	}
	if m := gopkgInPath.FindStringSubmatch(path); m != nil {
		return "v" + m[1] + ".0.0"
	}
	return "v0.0.0"
}

// checkPackages refuses an import of the user's module that names no package
// in it, before go mod tidy runs: tidy would ask the module proxy for a
// module that provides it. A package of the module is a directory below the
// module's own that holds a Go file other than a test, and is not inside a
// nested module (a directory with a go.mod of its own is another module).
//
// The packages of the module that those packages import, their tests
// included, are checked too, and theirs in turn: tidy looks each of them up
// as well (see packageImports). The packages of modules replaced by a local
// directory are followed on the way, so that an import of the user's module
// that reaches it through one of them is checked as well. A module from the
// module cache is not read.
//
// A path that a longer module named in the user's require or replace
// directives holds, such as a nested module required and replaced in a
// monorepo, belongs to that module: it is left to the copied replace
// directives and to go mod tidy, and not looked for here.
func (um *userModule) checkPackages(paths []string) error {
	type wanted struct{ path, by string }
	queue := make([]wanted, 0, len(paths))
	for _, p := range paths {
		queue = append(queue, wanted{path: p})
	}
	seen := make(map[string]bool)
	for len(queue) > 0 {
		w := queue[0]
		queue = queue[1:]
		if seen[w.path] {
			continue
		}
		seen[w.path] = true
		var dir string
		switch {
		case (w.path == um.path || strings.HasPrefix(w.path, um.path+"/")) && !um.providedByNamedModule(w.path):
			var err error
			if dir, err = um.packageDir(w.path, w.by); err != nil {
				return err
			}
		default:
			// A package of a module replaced by a local directory is read
			// there too, for what it imports from the user's module; one it
			// lacks is left to go mod tidy, as is every other module.
			if dir = um.locallyReplacedDir(w.path); dir == "" || !hasPackageFiles(dir) {
				continue
			}
		}
		for _, imp := range packageImports(dir) {
			queue = append(queue, wanted{path: imp, by: w.path})
		}
	}
	return nil
}

// locallyReplacedDir answers the directory of the package p in a module the
// user's go.mod replaces with a local directory, the longest such module
// that holds p, or "" when none does.
func (um *userModule) locallyReplacedDir(p string) string {
	best, dir := "", ""
	for _, r := range um.replaces {
		if r.newVersion != "" || r.oldPath == um.path || len(r.oldPath) <= len(best) || p != r.oldPath && !strings.HasPrefix(p, r.oldPath+"/") {
			continue
		}
		root := r.newPath
		if !filepath.IsAbs(root) {
			root = filepath.Join(um.dir, filepath.FromSlash(root))
		}
		best = r.oldPath
		dir = filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(p, r.oldPath), "/")))
	}
	return dir
}

// packageDir answers the directory of the package p of the user's module, or
// an error saying why the module has no such package. by is the package of
// the module that imports p, or "" for one the program imports.
func (um *userModule) packageDir(p, by string) (string, error) {
	what := strconv.Quote(p)
	if by != "" {
		what = fmt.Sprintf("%q, which %q imports,", p, by)
	}
	rel := filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(p, um.path), "/"))
	dir := filepath.Join(um.dir, rel)
	if r, err := filepath.Rel(um.dir, dir); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("error: the Go package %s is not in the module %s at %s", what, um.path, um.dir)
	}
	if nested := nestedModuleDir(um.dir, dir); nested != "" {
		return "", fmt.Errorf("error: the Go package %s is not in the module %s at %s: %s has a go.mod of its own; to import it, require that module in %s, with a replace to its directory", what, um.path, um.dir, nested, filepath.Join(um.dir, "go.mod"))
	}
	if !hasPackageFiles(dir) {
		return "", fmt.Errorf("error: the Go package %s is not in the module %s at %s: %s holds no Go files", what, um.path, um.dir, dir)
	}
	return dir, nil
}

// nestedModuleDir answers the directory from dir up to, but not including,
// root that holds a go.mod, or "".
func nestedModuleDir(root, dir string) string {
	for dir != root {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
	return ""
}

// hasPackageFiles reports whether dir holds a Go file that a build reads: not a
// test, and not one whose name starts with _ or ., which go ignores.
func hasPackageFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// checkGoImportPaths refuses an import path that the go command would take for
// a flag.
func checkGoImportPaths(paths []string) error {
	for _, p := range paths {
		if strings.HasPrefix(p, "-") {
			return fmt.Errorf("error: the Go import path %q starts with \"-\", which is not a package path", p)
		}
	}
	return nil
}

// goWorkNear answers the go.work file found in dir or above it, or "".
func goWorkNear(dir string) string {
	for {
		path := filepath.Join(dir, "go.work")
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// withGoWorkNote adds to a failed build in the user's module a word on go.work
// when one exists above the module: it is not read, so what it names has to
// be reached with replace in go.mod.
func (s *buildSite) withGoWorkNote(err error) error {
	if err == nil || s == nil || s.userDir == "" {
		return err
	}
	work := goWorkNear(s.userDir)
	if work == "" {
		return err
	}
	return fmt.Errorf("%w\nnote: %s exists, but go.work is not read; point at the modules this one needs with replace in go.mod", err, work)
}

// pureCallsModule reports whether a pure function of prog names something of a
// Go package that is not one of the standard library.
func pureCallsModule(prog *ast.Program) bool {
	outside := map[string]bool{}
	for _, stmt := range prog.Stmts {
		if fs, ok := stmt.(*ast.FetchStmt); ok && fs.Go && !goeffect.IsStdPath(fs.Path) {
			outside[fs.Name()] = true
		}
	}
	if len(outside) == 0 {
		return false
	}
	names := func(n ast.Node) bool {
		for m := range ast.Preorder(n) {
			if sel, ok := m.(*ast.MemberExpr); ok {
				if pkg, ok := sel.Object.(*ast.Ident); ok && outside[pkg.Name] {
					return true
				}
			}
		}
		return false
	}
	// The clauses are not part of what declares them, and are pure where the
	// function is not.
	clause := func(e ast.Expr) bool { return names(e) }
	for _, stmt := range prog.Stmts {
		for n := range ast.Preorder(stmt) {
			switch n := n.(type) {
			case *ast.FuncStmt:
				if !n.Effect && names(n) || slices.ContainsFunc(n.Requires, clause) || slices.ContainsFunc(n.Ensures, clause) {
					return true
				}
			case *ast.StructStmt:
				if slices.ContainsFunc(n.Requires, clause) {
					return true
				}
			}
		}
	}
	return false
}

// importsUserModule reports whether prog, which came from srcPath, imports a
// package of the Go module its file sits in.
func (c *Compiler) importsUserModule(prog *ast.Program, srcPath string) bool {
	paths := goImportPaths(prog)
	dir := findUserModuleDir(srcPath)
	if len(paths) == 0 || dir == "" {
		return false
	}
	text, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	return err == nil && importsModule(paths, modulePath(string(text)))
}
