package verify

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/internal/goenv"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// GoBuild is where the comparison program is built: Dir is a directory of a Go
// module from which the packages of the functions read can be imported (the
// build directory a check reads the program's Go packages in), and Go makes a
// go command to run in a directory, in the environment of that build.
// Harmless, when it is not nil, says of a package with initialization code
// that it is shown to do nothing but set the variables of its package (see
// goeffect.Analyzer.Init); any other such package is not run.
type GoBuild struct {
	Dir      string
	Go       func(dir string, args ...string) *exec.Cmd
	Harmless func(importPath string) bool
}

// GoRunner runs Go functions of the user's module compiled: a program, built
// once, that calls any of the functions it was built for on the inputs it is
// given. Functions behind internal boundaries no one program may cross are
// run by programs of their own.
type GoRunner struct {
	// bins is the program that runs the functions of each package, by its
	// import path.
	bins map[string]string
	// timeout is how long one run of a program may take; RunTime when it is
	// zero.
	timeout time.Duration
}

// evalSteps is the fewest steps (see Limit) z3 is given to evaluate a model on
// one input. It works out values, a search with one answer, and the most that
// was seen to take is 12 million; running out of them is an error, never a
// proof.
const evalSteps = 30_000_000

// goDiffDir names the directories of the comparison programs under the build
// directory, and the last element of their import paths; goDiffVar is the
// variable each package is given to hand its functions over by.
const (
	goDiffDir = "whiskergodiff"
	goDiffVar = "WhiskerGoDiffFuncs"
)

// goDiffPkg is a package whose functions a comparison program runs.
type goDiffPkg struct {
	path, name, dir string
	// files are the names of the Go files the package is built from, in dir.
	files []string
	funcs []string
	// exprs are how the package writes each of funcs, by name: a method
	// with a pointer receiver as (*T).M.
	exprs map[string]string
	// inouts are the parameters each of funcs writes through, by name.
	inouts map[string][]int
}

// BuildGoRunner builds the comparison program for funcs.
//
// A function may be unexported, and so may its parameters' types, so the
// program cannot name them: each package is given one more file, through an
// overlay that leaves the package's own files as they are, holding a table of
// its functions, which the program calls by reflection.
//
// A package behind an internal boundary, as calc/internal/helper is, may only
// be imported from below the directory that holds the internal element, calc.
// So the program is a module of its own in the build directory, its go.mod the
// build module's under another path: one below every boundary of the packages
// it runs. Packages behind boundaries that do not nest, as a/internal/x and
// b/internal/y, are run by one program each.
func BuildGoRunner(b GoBuild, funcs []*goreader.Func) (*GoRunner, error) {
	byPkg := map[string][]string{}
	exprs := map[string]string{}
	// inouts are the parameters each function writes through, which the
	// program gives it by pointer.
	inouts := map[string][]int{}
	var paths []string
	for _, f := range funcs {
		if _, ok := byPkg[f.Pkg]; !ok {
			paths = append(paths, f.Pkg)
		}
		if n := runnerName(f); !slices.Contains(byPkg[f.Pkg], n) {
			byPkg[f.Pkg] = append(byPkg[f.Pkg], n)
			exprs[f.Pkg+"."+n] = funcExpr(f)
			if len(f.InOut) > 0 {
				inouts[f.Pkg+"."+n] = f.InOut
			}
		}
	}
	slices.Sort(paths)

	// Where each package is, its name and its files, as JSON, which holds any
	// path as it is: a tab in the name of a directory does not hide a package.
	// The packages they import are listed too, for the names they declare.
	list := b.Go(b.Dir, append([]string{"list", "-deps", "-json=ImportPath,Name,Dir,GoFiles,CgoFiles"}, paths...)...)
	var listed bytes.Buffer
	list.Stdout = &listed
	var listErr bytes.Buffer
	list.Stderr = &listErr
	if err := list.Run(); err != nil {
		return nil, fmt.Errorf("error: go list failed for the comparison program: %w\n%s", err, strings.TrimSpace(listErr.String()))
	}
	var pkgs []goDiffPkg
	names := map[string]string{}
	for dec := json.NewDecoder(&listed); ; {
		var lp struct {
			ImportPath, Name, Dir string
			GoFiles, CgoFiles     []string
		}
		if err := dec.Decode(&lp); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("error: go list gave what is not a package for the comparison program: %w", err)
		}
		names[lp.ImportPath] = lp.Name
		if _, ok := byPkg[lp.ImportPath]; !ok {
			continue
		}
		files := slices.Concat(lp.GoFiles, lp.CgoFiles)
		pkgs = append(pkgs, goDiffPkg{path: lp.ImportPath, name: lp.Name, dir: lp.Dir, files: files, funcs: byPkg[lp.ImportPath], exprs: exprs, inouts: inouts})
	}
	if len(pkgs) != len(paths) {
		return nil, fmt.Errorf("error: go list did not find every package of %s", strings.Join(paths, ", "))
	}
	// What a package of the module does when the program starts was never
	// read, so a program that would do it is not built, unless it is shown to
	// only set the variables of its package.
	found, err := goreader.FindInitCode(b.Go, b.Dir, paths, nil, b.Harmless)
	if err != nil {
		return nil, err
	}
	if found != nil {
		return nil, found
	}

	gomod, err := os.ReadFile(filepath.Join(b.Dir, "go.mod"))
	if err != nil {
		return nil, fmt.Errorf("error: Cannot read the build module: %w", err)
	}
	buildPath := modulePathOf(string(gomod))
	if buildPath == "" {
		return nil, errors.New("error: the build module names no module path")
	}
	// The sentinel errors the functions may give, which a run names.
	var sentinels []*goreader.Sentinel
	for _, f := range funcs {
		for _, s := range sentinelsOf(f) {
			if !slices.Contains(sentinels, s) {
				sentinels = append(sentinels, s)
			}
		}
	}
	r := &GoRunner{bins: map[string]string{}}
	for i, g := range internalGroups(pkgs) {
		bin, err := buildGoProgram(b, gomod, buildPath, g, i, names, sentinels)
		if err != nil {
			return nil, err
		}
		for _, p := range g.pkgs {
			r.bins[p.path] = bin
		}
	}
	return r, nil
}

// goDiffGroup is packages one comparison program runs, and the import path it
// has to be below to import them all: "" when none is behind a boundary.
type goDiffGroup struct {
	root string
	pkgs []goDiffPkg
}

// internalGroups puts the packages in as few groups as their internal
// boundaries allow: a package goes with those whose boundary is below its own
// or the same. One behind no boundary goes with the first group.
func internalGroups(pkgs []goDiffPkg) []goDiffGroup {
	sorted := slices.Clone(pkgs)
	// The deepest boundaries first, so each starts a group the shallower
	// ones join.
	slices.SortStableFunc(sorted, func(a, b goDiffPkg) int {
		return strings.Count(internalRoot(b.path), "/") - strings.Count(internalRoot(a.path), "/")
	})
	var groups []goDiffGroup
	var free []goDiffPkg
	for _, p := range sorted {
		root := internalRoot(p.path)
		if root == "" {
			free = append(free, p)
			continue
		}
		joined := false
		for i := range groups {
			if pathWithin(groups[i].root, root) {
				groups[i].pkgs = append(groups[i].pkgs, p)
				joined = true
				break
			}
		}
		if !joined {
			groups = append(groups, goDiffGroup{root: root, pkgs: []goDiffPkg{p}})
		}
	}
	if len(groups) == 0 {
		return []goDiffGroup{{pkgs: free}}
	}
	groups[0].pkgs = append(groups[0].pkgs, free...)
	return groups
}

// internalRoot is the import path a package that imports path has to be at or
// below: the path before its last internal element, "" when it has none.
func internalRoot(path string) string {
	elems := strings.Split(path, "/")
	for i := len(elems) - 1; i > 0; i-- {
		if elems[i] == "internal" {
			return strings.Join(elems[:i], "/")
		}
	}
	return ""
}

// pathWithin reports whether the import path p is root or below it.
func pathWithin(p, root string) bool {
	return p == root || strings.HasPrefix(p, root+"/")
}

// modulePathOf is the module path a go.mod declares, "" when it declares none.
func modulePathOf(gomod string) string {
	for line := range strings.SplitSeq(gomod, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			path := strings.TrimSpace(rest)
			if unquoted, err := strconv.Unquote(path); err == nil {
				path = unquoted
			}
			return path
		}
	}
	return ""
}

// namedModules is the module paths a go.mod names in its require and replace
// lines, a block's included: what is required, what is replaced, and what
// replaces it when that is a module rather than a directory.
func namedModules(gomod string) []string {
	var paths []string
	block := ""
	for line := range strings.SplitSeq(gomod, "\n") {
		line, _, _ = strings.Cut(line, "//")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		verb := block
		switch {
		case block != "" && fields[0] == ")":
			block = ""
			continue
		case block == "" && (fields[0] == "require" || fields[0] == "replace"):
			verb = fields[0]
			if len(fields) == 2 && fields[1] == "(" {
				block = verb
				continue
			}
			fields = fields[1:]
		case block == "":
			continue
		}
		if len(fields) == 0 {
			continue
		}
		named := []string{fields[0]}
		if verb == "replace" {
			if at := slices.Index(fields, "=>"); at >= 0 && at+1 < len(fields) {
				named = append(named, fields[at+1])
			}
		}
		for _, p := range named {
			if unquoted, err := strconv.Unquote(p); err == nil {
				p = unquoted
			}
			// A directory replaces a module with no path of its own.
			if strings.HasPrefix(p, ".") || filepath.IsAbs(p) || strings.HasPrefix(p, "/") {
				continue
			}
			paths = append(paths, p)
		}
	}
	return paths
}

// buildGoProgram builds the comparison program for the packages of g, the
// i-th, in a module of its own in the build directory, and answers its file.
// names are the names the packages they import declare, by import path.
func buildGoProgram(b GoBuild, gomod []byte, buildPath string, g goDiffGroup, i int, names map[string]string, sentinels []*goreader.Sentinel) (string, error) {
	dir, err := os.MkdirTemp(b.Dir, goDiffDir+"-")
	if err != nil {
		return "", fmt.Errorf("error: Cannot create the directory of the comparison program: %w", err)
	}
	// Its import path is below the boundaries of its packages, or below the
	// build module's when they have none; its last element names nothing in
	// the user's module there, so no package of the module is ambiguous with
	// it, and no module the go.mod requires or replaces is at it or below it,
	// which the program would otherwise take for itself.
	under, near := buildPath, ""
	if g.root != "" {
		under = g.root
		for _, p := range g.pkgs {
			if pathWithin(p.path, g.root) {
				near = rootDir(p, g.root)
				break
			}
		}
	}
	modPath := under + "/" + freeElem(near, under, namedModules(string(gomod)))
	text := strings.Replace(string(gomod), "module "+buildPath, "module "+modPath, 1)
	if quoted := "module " + strconv.Quote(buildPath); strings.Contains(string(gomod), quoted) {
		text = strings.Replace(string(gomod), quoted, "module "+strconv.Quote(modPath), 1)
	}
	text += fmt.Sprintf("\nrequire %s v0.0.0\n\nreplace %s => ./steps\n", goStepsModule, goStepsModule)
	if werr := os.Mkdir(filepath.Join(dir, "steps"), 0o755); werr != nil {
		return "", fmt.Errorf("error: Cannot write the comparison program: %w", werr)
	}
	if werr := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(text), 0o644); werr != nil {
		return "", fmt.Errorf("error: Cannot write the comparison program: %w", werr)
	}
	if sum, readErr := os.ReadFile(filepath.Join(b.Dir, "go.sum")); readErr == nil {
		if werr := os.WriteFile(filepath.Join(dir, "go.sum"), sum, 0o644); werr != nil {
			return "", fmt.Errorf("error: Cannot write the comparison program: %w", werr)
		}
	}

	var paths []string
	for _, p := range g.pkgs {
		paths = append(paths, p.path)
	}
	overlay, err := goreader.CountSteps(b.Go, b.Dir, paths, goStepsModule, dir)
	if err != nil {
		return "", err
	}
	var main strings.Builder
	main.WriteString("package main\n\nimport (\n")
	var tables strings.Builder
	// named are the sentinels the tables of the packages hold, and foreign the
	// packages of the others, which the program imports.
	named := map[*goreader.Sentinel]bool{}
	var foreign []string
	for n, p := range g.pkgs {
		// The table is named by nothing else of the package, and its type is
		// written with no name the package may declare for itself, as any or
		// string: it holds the functions in order, and the driver their names.
		name, nerr := tableName(p, names)
		if nerr != nil {
			return "", nerr
		}
		var table strings.Builder
		fmt.Fprintf(&table, "package %s\n\n// %s is the functions verify compares with their model.\nvar %s = []interface{}{\n", p.name, name, name)
		for _, fn := range p.funcs {
			fmt.Fprintf(&table, "\t%s,\n", p.exprs[p.path+"."+fn])
		}
		table.WriteString("}\n")
		var own []*goreader.Sentinel
		for _, s := range sentinels {
			if s.Pkg == p.path {
				own, named[s] = append(own, s), true
			}
		}
		if len(own) > 0 {
			fmt.Fprintf(&table, "\nvar %sErrors = []interface{}{\n", name)
			for _, s := range own {
				fmt.Fprintf(&table, "\t&%s,\n", s.Name)
			}
			table.WriteString("}\n")
			for i, s := range own {
				fmt.Fprintf(&tables, "\tsentinel(%q, p%d.%sErrors[%d])\n", sentinelKey(s), n, name, i)
			}
		}
		file := filepath.Join(dir, fmt.Sprintf("table%d.go.txt", n))
		if werr := os.WriteFile(file, []byte(table.String()), 0o644); werr != nil {
			return "", fmt.Errorf("error: Cannot write the comparison program: %w", werr)
		}
		overlay[freeName(p.dir)] = file
		fmt.Fprintf(&main, "\tp%d %q\n", n, p.path)
		fmt.Fprintf(&tables, "\tadd(%q, %#v, p%d.%s)\n", p.path, p.funcs, n, name)
		for _, fn := range p.funcs {
			if at := p.inouts[p.path+"."+fn]; at != nil {
				fmt.Fprintf(&tables, "\tinouts[%q] = %#v\n", p.path+"."+fn, at)
			}
		}
	}
	// A sentinel of another package is named where the program may import
	// it: an exported one of the standard library, or of the module behind no
	// boundary. One that is not named is read as its message, which differs
	// from the model's.
	for _, s := range sentinels {
		std := s.At.Line == 0
		if named[s] || !token.IsExported(s.Name) || !std && internalRoot(s.Pkg) != "" && !pathWithin(g.root, internalRoot(s.Pkg)) ||
			std && internalRoot(s.Pkg) != "" {
			continue
		}
		at := slices.Index(foreign, s.Pkg)
		if at < 0 {
			at = len(foreign)
			foreign = append(foreign, s.Pkg)
			fmt.Fprintf(&main, "\ts%d %q\n", at, s.Pkg)
		}
		fmt.Fprintf(&tables, "\tsentinel(%q, &s%d.%s)\n", sentinelKey(s), at, s.Name)
	}
	main.WriteString(")\n\nfunc init() {\n")
	main.WriteString(tables.String())
	main.WriteString("}\n")
	// The driver is the same for every program: tables.go only lists the
	// tables it calls into.
	for name, text := range map[string]string{"tables.go": main.String(), "driver.go": goDriver,
		"steps/go.mod": "module " + goStepsModule + "\n", "steps/steps.go": fmt.Sprintf(goSteps, rttesting.CallSteps)} {
		if werr := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(text), 0o644); werr != nil {
			return "", fmt.Errorf("error: Cannot write the comparison program: %w", werr)
		}
	}
	data, err := json.Marshal(map[string]any{"Replace": overlay})
	if err != nil {
		return "", err
	}
	overlayFile := filepath.Join(dir, "overlay.json")
	if werr := os.WriteFile(overlayFile, data, 0o644); werr != nil {
		return "", fmt.Errorf("error: Cannot write the comparison program: %w", werr)
	}
	bin := filepath.Join(dir, goenv.Exe(fmt.Sprintf("compare%d", i)))
	build := b.Go(dir, "build", "-overlay="+overlayFile, "-o", bin, ".")
	var buildErr bytes.Buffer
	build.Stderr = &buildErr
	if err := build.Run(); err != nil {
		return "", fmt.Errorf("error: the program that compares the Go functions with their model did not build: %w\n%s", err, strings.TrimSpace(buildErr.String()))
	}
	return bin, nil
}

// sentinelKey is what a run of RunEach names a sentinel error by.
func sentinelKey(s *goreader.Sentinel) string { return s.Pkg + "." + s.Name }

// runnerName is the name the program that compares f with its model knows f
// by: its name, but for a method read as writing what its receiver points
// at, which is another function than the method read as any is.
func runnerName(f *goreader.Func) string {
	if f.WritesRecv {
		return f.Name + "#writes"
	}
	return f.Name
}

// funcExpr is how the package of f writes f as a value: a method as a method
// expression, of the pointer type for a pointer receiver; a method read as
// writing what its receiver points at, as a function of that and of what the
// method takes, which gives what its receiver points at when it returns and
// what it gives (see goreader.Func.WritesRecv).
func funcExpr(f *goreader.Func) string {
	if f.WritesRecv {
		typ, method, _ := strings.Cut(f.Name, ".")
		return fmt.Sprintf("func(x %s, b []byte) (%s, error) { err := x.%s(b); return x, err }", typ, typ, method)
	}
	// The receiver of a method that writes through it is read as what it
	// points at (see goreader.Func.InOut).
	if f.Recv != nil && (f.Recv.Type.Kind == goreader.PointerKind || slices.Contains(f.InOut, 0)) {
		typ, method, _ := strings.Cut(f.Name, ".")
		return "(*" + typ + ")." + method
	}
	return f.Name
}

// rootDir is the directory of the import path root, which holds the package p.
func rootDir(p goDiffPkg, root string) string {
	dir := p.dir
	for range strings.Count(strings.TrimPrefix(p.path, root), "/") {
		dir = filepath.Dir(dir)
	}
	return dir
}

// freeElem is a name for the last element of a comparison program's import
// path, below under, that nothing in dir has, and that no module of modules
// is at or below; dir "" has nothing.
func freeElem(dir, under string, modules []string) string {
	for i := 0; ; i++ {
		name := goDiffDir
		if i > 0 {
			name += strconv.Itoa(i)
		}
		if slices.ContainsFunc(modules, func(m string) bool { return pathWithin(m, under+"/"+name) }) {
			continue
		}
		if dir == "" {
			return name
		}
		if _, err := os.Stat(filepath.Join(dir, name)); errors.Is(err, os.ErrNotExist) {
			return name
		}
	}
}

// tableName is a name for the table of p's functions that p does not declare
// at its top level, nor take for an import in one of its files: goDiffVar, or
// goDiffVar with a number after it. The same holds of the name with Errors after
// it, which the table of p's errors has. An import with no name of its own takes
// the name its package declares, in names by import path, which need not be
// the last element of the path; both are kept from.
func tableName(p goDiffPkg, names map[string]string) (string, error) {
	taken := map[string]bool{}
	fset := token.NewFileSet()
	for _, name := range p.files {
		file, err := parser.ParseFile(fset, filepath.Join(p.dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return "", fmt.Errorf("error: %s: %w", filepath.Join(p.dir, name), err)
		}
		for _, imp := range file.Imports {
			if imp.Name != nil {
				taken[imp.Name.Name] = true
			} else if path, uerr := strconv.Unquote(imp.Path.Value); uerr == nil {
				taken[path[strings.LastIndex(path, "/")+1:]] = true
				if name, ok := names[path]; ok {
					taken[name] = true
				}
			}
		}
		for _, d := range file.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					taken[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch spec := spec.(type) {
					case *ast.ValueSpec:
						for _, n := range spec.Names {
							taken[n.Name] = true
						}
					case *ast.TypeSpec:
						taken[spec.Name.Name] = true
					}
				}
			}
		}
	}
	for i := 0; ; i++ {
		name := goDiffVar
		if i > 0 {
			name += strconv.Itoa(i)
		}
		if !taken[name] && !taken[name+"Errors"] {
			return name, nil
		}
	}
}

// freeName is a file name in dir that no file has.
func freeName(dir string) string {
	for i := 0; ; i++ {
		name := filepath.Join(dir, fmt.Sprintf("zz_whisker_godiff_%d.go", i))
		if _, err := os.Stat(name); errors.Is(err, os.ErrNotExist) {
			return name
		}
	}
}

// runnerInput is the input of the comparison program that runs f on each
// of cases: a line of its key and its arguments for each.
func runnerInput(f *goreader.Func, cases [][]rt.Value) string {
	var in strings.Builder
	key := f.Pkg + "." + runnerName(f)
	for _, c := range cases {
		in.WriteString(key)
		for i, v := range c {
			in.WriteString(" " + argToken(f, i, v))
		}
		in.WriteString("\n")
	}
	return in.String()
}

// readGoOutcome reads a line the comparison program wrote of f.
func readGoOutcome(f *goreader.Func, line string) (GoOutcome, error) {
	kind, rest, _ := strings.Cut(line, " ")
	switch kind {
	case "ok":
		return GoOutcome{Results: strings.Fields(rest)}, nil
	case "slow":
		return GoOutcome{Slow: true}, nil
	case "panic":
		what, msg, _ := strings.Cut(rest, " ")
		text, err := strconv.Unquote(msg)
		if err != nil {
			text = msg
		}
		return GoOutcome{Panic: what, Message: text}, nil
	}
	return GoOutcome{}, fmt.Errorf("error: the comparison program could not run %s: %s", f.Qualified, line)
}

// Run implements GoRun: every input is a line of the program's input, and
// every outcome a line of what it writes.
func (r *GoRunner) Run(f *goreader.Func, cases [][]rt.Value) ([]GoOutcome, error) {
	bin, ok := r.bins[f.Pkg]
	if !ok {
		return nil, fmt.Errorf("error: the comparison program was not built for %s", f.Qualified)
	}
	timeout := r.timeout
	if timeout == 0 {
		timeout = RunTime
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// It runs in a directory of its own, with nothing of the environment
	// but what a program needs.
	home, err := os.MkdirTemp("", "whisker-compare-*")
	if err != nil {
		return nil, fmt.Errorf("error: Cannot create a directory to run the comparison program in: %w", err)
	}
	defer os.RemoveAll(home)
	cmd := exec.CommandContext(ctx, bin)
	// TZ is empty, so Local is UTC: the model's Local is any zone, and is
	// compared with Go's as UTC (see timeLocalAsUTC).
	cmd.Dir, cmd.Env = home, append(goreader.RunEnv(home), "TZ=")
	cmd.WaitDelay = time.Second
	cmd.Stdin = strings.NewReader(runnerInput(f, cases))
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, RunOutOfTime("the program that compares "+f.Qualified+" with its model", timeout)
	}
	if stopped := RunInterrupted("the program that compares "+f.Qualified+" with its model", err, errs.Bytes()); stopped != nil {
		return nil, stopped
	}
	if err != nil {
		return nil, fmt.Errorf("error: the comparison program stopped on %s: %w\n%s", f.Qualified, err, strings.TrimSpace(errs.String()))
	}
	var outcomes []GoOutcome
	sc := bufio.NewScanner(&out)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		o, err := readGoOutcome(f, sc.Text())
		if err != nil {
			return nil, err
		}
		if o.Slow {
			return nil, fmt.Errorf("error: %s did not return within %d steps on %s", f.Qualified, rttesting.CallSteps, goArgs(f, cases[len(outcomes)]))
		}
		outcomes = append(outcomes, o)
	}
	if len(outcomes) != len(cases) {
		return nil, fmt.Errorf("error: the comparison program answered %d of %d inputs of %s", len(outcomes), len(cases), f.Qualified)
	}
	return outcomes, nil
}

// RunEach runs f on each of cases as Run does, but gives each input as much
// stack as a call of a Whisker function has (rttesting.CallStack): an input that
// ends the program, as a stack that overflows does, is answered so
// (GoOutcome.Ended), and the inputs after it are run by the program started
// again. So is one that makes all its steps (GoOutcome.Slow). The error is a
// program that could not be run, that answered what it was not asked, or that
// did not answer an input within perInput or was ended (*Interrupted).
func (r *GoRunner) RunEach(f *goreader.Func, cases [][]rt.Value, perInput time.Duration) ([]GoOutcome, error) {
	bin, ok := r.bins[f.Pkg]
	if !ok {
		return nil, fmt.Errorf("error: the comparison program was not built for %s", f.Qualified)
	}
	var out []GoOutcome
	for len(out) < len(cases) {
		got, err := runEachFrom(bin, f, cases[len(out):], perInput)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

// runEachFrom runs the program once on cases, and answers the outcomes up to
// and with the first that ended the program, or of all of them.
func runEachFrom(bin string, f *goreader.Func, cases [][]rt.Value, perInput time.Duration) ([]GoOutcome, error) {
	home, err := os.MkdirTemp("", "whisker-compare-*")
	if err != nil {
		return nil, fmt.Errorf("error: Cannot create a directory to run the comparison program in: %w", err)
	}
	defer os.RemoveAll(home)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-each="+strconv.Itoa(rttesting.CallStack))
	cmd.Dir, cmd.Env = home, append(goreader.RunEnv(home), "TZ=")
	cmd.WaitDelay = time.Second
	cmd.Stdin = strings.NewReader(runnerInput(f, cases))
	var errs bytes.Buffer
	cmd.Stderr = &errs
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, fmt.Errorf("error: the comparison program could not start for %s: %w", f.Qualified, err)
	}
	lines := make(chan string)
	// readErr is what stopped the reading of a line, once lines is closed,
	// which it is before what is left is drained: a run after it that does
	// not end does not hold the error up.
	var readErr error
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		for sc.Scan() {
			lines <- sc.Text()
		}
		readErr = sc.Err()
		close(lines)
		// What is left unread would hold the program up.
		_, _ = io.Copy(io.Discard, stdout)
	}()
	var out []GoOutcome
	timer := time.NewTimer(perInput)
	defer timer.Stop()
	for len(out) < len(cases) {
		select {
		case line, ok := <-lines:
			if !ok {
				if readErr != nil {
					// The program may still be running an input: it is
					// stopped, not waited for.
					cancel()
					_ = cmd.Wait()
					return nil, fmt.Errorf("error: the comparison program wrote what cannot be read for %s: %w", f.Qualified, readErr)
				}
				werr := cmd.Wait()
				if stopped := RunInterrupted("the program that runs "+f.Qualified, werr, errs.Bytes()); stopped != nil {
					return nil, stopped
				}
				if werr == nil {
					return nil, fmt.Errorf("error: the comparison program answered %d of %d inputs of %s", len(out), len(cases), f.Qualified)
				}
				said, _, _ := strings.Cut(strings.TrimSpace(errs.String()), "\n")
				if said == "" {
					said = werr.Error()
				}
				return append(out, GoOutcome{Ended: true, Message: said}), nil
			}
			o, err := readGoOutcome(f, line)
			if err != nil {
				return nil, err
			}
			out = append(out, o)
			timer.Reset(perInput)
		case <-timer.C:
			cancel()
			_ = cmd.Wait()
			return nil, RunOutOfTime("a run of "+f.Qualified, perInput)
		}
	}
	cancel()
	_ = cmd.Wait()
	return out, nil
}

// goStepsModule is a module beside each comparison program, which any package
// may import, whatever internal boundary it is behind: its Step is what the
// functions compared count their steps with (see goreader.CountSteps).
const goStepsModule = "whisker.invalid/steps"

// goSteps is that module, given how many steps an input has. The program runs
// one input at a time.
const goSteps = `package steps

import (
	"reflect"
	"sync/atomic"
)

var (
	left atomic.Int64
	// counting is set by the first Reset: what runs before it, as
	// initialization code does, is not counted, as in a trial.
	counting atomic.Bool
)

type out struct{}

// Reset gives the next input its steps, and Spent says that they were all made.
func Reset() {
	left.Store(%d)
	counting.Store(true)
}

func Spent() bool { return left.Load() < 0 }

// Step counts one, and panics on the one after the last.
func Step() { take(1) }

func take(n int) {
	if counting.Load() && left.Add(-int64(n)) < 0 {
		panic(out{})
	}
}

// Size is that of whisker's runtime/steps.
func Size(x interface{}) { take(sizeOf(x)) }

func Text(s string) string {
	Size(s)
	return s
}

func sizeOf(x interface{}) int {
	switch x := x.(type) {
	case string:
		return len(x) / 256
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return 0
	}
	switch v := reflect.ValueOf(x); v.Kind() {
	case reflect.String:
		return v.Len() / 256
	case reflect.Slice:
		return v.Len() * int(v.Type().Elem().Size()) / 512
	}
	return 0
}
`

// goDriver reads lines of a function's key and its arguments, calls the
// function, and writes what it returned or how it panicked.
const goDriver = `// The program verify compares Go functions with their model by.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"whisker.invalid/steps"
)

var funcs = map[string]reflect.Value{}

// inouts are the parameters of a function that it writes through, counted
// with no context: each is given a pointer to the value of its line, and what
// that holds after is written before the results.
var inouts = map[string][]int{}

// sentinels are the variables of the sentinel errors, by the key each is
// named by; byName has a result that is one written by its key.
var sentinels = map[string]*error{}
var keys []string
var byName bool

func sentinel(key string, at any) {
	sentinels[key] = at.(*error)
	keys = append(keys, key)
}

// add makes the functions of the package path callable by path.name: the
// table holds them in the order of names.
func add(path string, names []string, table []any) {
	for i, name := range names {
		funcs[path+"."+name] = reflect.ValueOf(table[i])
	}
}

// main answers every line of its input.
func main() {
	// The comparison reads Local as UTC (see timeLocalAsUTC): so does the run, on
	// every system, Windows included, whose Go ignores TZ. Local stays a
	// location of its own, as with TZ empty; it is loaded first, so the load
	// does not undo this.
	_ = time.Local.String()
	*time.Local = *time.UTC
	// -each=<bytes> answers each input as soon as it is called, with a stack
	// of that many bytes at most: a run that stops is told by the answer
	// that does not come.
	each := false
	if len(os.Args) > 1 {
		if n, ok := strings.CutPrefix(os.Args[1], "-each="); ok {
			stack, err := strconv.Atoi(n)
			if err != nil {
				fmt.Fprintln(os.Stderr, "error: -each takes a number of bytes")
				os.Exit(2)
			}
			debug.SetMaxStack(stack)
			each, byName = true, true
		}
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64*1024), 1<<20)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	for in.Scan() {
		fields := strings.Fields(in.Text())
		if len(fields) == 0 {
			continue
		}
		fn, ok := funcs[fields[0]]
		if !ok {
			fmt.Fprintf(out, "error no function %s\n", fields[0])
			continue
		}
		steps.Reset()
		said := call(fn, fields[1:], inouts[fields[0]])
		if steps.Spent() {
			said = "slow"
		}
		fmt.Fprintln(out, said)
		if each {
			out.Flush()
		}
	}
}

var (
	errorType = reflect.TypeFor[error]()
	timeType  = reflect.TypeFor[time.Time]()
	locType   = reflect.TypeFor[*time.Location]()
	ctxType   = reflect.TypeFor[context.Context]()
)

// unixToInternal is the seconds from January 1 of year 1 to the Unix epoch:
// a time is written with the seconds since year 1, as Go holds it.
const unixToInternal int64 = (1969*365 + 1969/4 - 1969/100 + 1969/400) * 86400

// parseLoc reads a location: U (UTC), L (Local), N (nil), or F, the name
// quoted, a colon and the offset (FixedZone).
func parseLoc(s string) (*time.Location, string, error) {
	switch {
	case strings.HasPrefix(s, "U"):
		return time.UTC, s[1:], nil
	case strings.HasPrefix(s, "L"):
		return time.Local, s[1:], nil
	case strings.HasPrefix(s, "N"):
		return nil, s[1:], nil
	case strings.HasPrefix(s, "F"):
		q, err := strconv.QuotedPrefix(s[1:])
		if err != nil {
			return nil, "", err
		}
		name, err := strconv.Unquote(q)
		if err != nil {
			return nil, "", err
		}
		rest := s[1+len(q):]
		if !strings.HasPrefix(rest, ":") {
			return nil, "", errors.New("a zone with no offset: " + s)
		}
		rest = rest[1:]
		end := strings.IndexAny(rest, ",)}]")
		if end < 0 {
			end = len(rest)
		}
		off, err := strconv.Atoi(rest[:end])
		if err != nil {
			return nil, "", err
		}
		return time.FixedZone(name, off), rest[end:], nil
	}
	return nil, "", errors.New("not a location: " + s)
}

// parseTime reads a time: T(the seconds since year 1,the nanoseconds,the
// location).
func parseTime(s string) (time.Time, string, error) {
	if !strings.HasPrefix(s, "T(") {
		return time.Time{}, "", errors.New("not a time: " + s)
	}
	parts := strings.SplitN(s[2:], ",", 3)
	if len(parts) != 3 {
		return time.Time{}, "", errors.New("not a time: " + s)
	}
	sec, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return time.Time{}, "", err
	}
	nsec, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return time.Time{}, "", err
	}
	loc, rest, err := parseLoc(parts[2])
	if err != nil {
		return time.Time{}, "", err
	}
	if !strings.HasPrefix(rest, ")") {
		return time.Time{}, "", errors.New("a time does not end: " + s)
	}
	// Unix adds unixToInternal back, wrapping as it was taken off.
	t := time.Unix(int64(uint64(sec)-uint64(unixToInternal)), nsec)
	switch loc {
	case time.UTC:
		t = t.UTC()
	case time.Local, nil:
	default:
		t = t.In(loc)
	}
	return t, rest[1:], nil
}

// writeLoc writes a location as parseLoc reads one.
func writeLoc(l *time.Location) string {
	switch l {
	case nil:
		return "N"
	case time.UTC:
		return "U"
	case time.Local:
		return "L"
	}
	name, off := time.Unix(0, 0).In(l).Zone()
	return "F" + quote(name) + ":" + strconv.Itoa(off)
}

// parse sets v from the token s, and answers what is left of s: a number,
// true or false, a string quoted as Go quotes it, a struct as {its fields,
// by commas}, a pointer as nil or & and what it points at, a map as nil or
// {its keys, each a string, a colon and its value, by commas}, or a slice as
// [its elements, by commas].
func parse(v reflect.Value, s string) (string, error) {
	switch v.Type() {
	case timeType:
		t, rest, err := parseTime(s)
		if err != nil {
			return "", err
		}
		v.Set(reflect.ValueOf(t))
		return rest, nil
	case locType:
		l, rest, err := parseLoc(s)
		if err != nil {
			return "", err
		}
		v.Set(reflect.ValueOf(l))
		return rest, nil
	}
	switch v.Kind() {
	case reflect.Bool:
		switch {
		case strings.HasPrefix(s, "true"):
			v.SetBool(true)
			return s[4:], nil
		case strings.HasPrefix(s, "false"):
			return s[5:], nil
		}
		return "", errors.New("not a bool: " + s)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		end := strings.IndexAny(s, ",}]")
		if end < 0 {
			end = len(s)
		}
		if v.Kind() >= reflect.Uint && v.Kind() <= reflect.Uint64 {
			n, err := strconv.ParseUint(s[:end], 10, 64)
			if err != nil {
				return "", err
			}
			v.SetUint(n)
		} else {
			n, err := strconv.ParseInt(s[:end], 10, 64)
			if err != nil {
				return "", err
			}
			v.SetInt(n)
		}
		return s[end:], nil
	case reflect.String:
		q, err := strconv.QuotedPrefix(s)
		if err != nil {
			return "", err
		}
		text, err := strconv.Unquote(q)
		if err != nil {
			return "", err
		}
		v.SetString(text)
		return s[len(q):], nil
	case reflect.Pointer:
		if strings.HasPrefix(s, "nil") {
			return s[3:], nil
		}
		if !strings.HasPrefix(s, "&") {
			return "", errors.New("not a pointer: " + s)
		}
		p := reflect.New(v.Type().Elem())
		rest, err := parse(p.Elem(), s[1:])
		if err != nil {
			return "", err
		}
		v.Set(p)
		return rest, nil
	case reflect.Map:
		if strings.HasPrefix(s, "nil") {
			return s[3:], nil
		}
		if !strings.HasPrefix(s, "{") {
			return "", errors.New("not a map: " + s)
		}
		s = s[1:]
		v.Set(reflect.MakeMap(v.Type()))
		for !strings.HasPrefix(s, "}") {
			if v.Len() > 0 {
				if !strings.HasPrefix(s, ",") {
					return "", errors.New("a map ends early: " + s)
				}
				s = s[1:]
			}
			k := reflect.New(v.Type().Key()).Elem()
			rest, err := parse(k, s)
			if err != nil {
				return "", err
			}
			if !strings.HasPrefix(rest, ":") {
				return "", errors.New("a key with no value: " + rest)
			}
			e := reflect.New(v.Type().Elem()).Elem()
			rest, err = parse(e, rest[1:])
			if err != nil {
				return "", err
			}
			v.SetMapIndex(k, e)
			s = rest
		}
		return s[1:], nil
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			// A slice of bytes is a string to the model, and is written as one.
			q, err := strconv.QuotedPrefix(s)
			if err != nil {
				return "", err
			}
			text, err := strconv.Unquote(q)
			if err != nil {
				return "", err
			}
			v.SetBytes([]byte(text))
			return s[len(q):], nil
		}
		if !strings.HasPrefix(s, "[") {
			return "", errors.New("not a slice: " + s)
		}
		s = s[1:]
		v.Set(reflect.MakeSlice(v.Type(), 0, 0))
		for !strings.HasPrefix(s, "]") {
			if v.Len() > 0 {
				if !strings.HasPrefix(s, ",") {
					return "", errors.New("a slice ends early: " + s)
				}
				s = s[1:]
			}
			e := reflect.New(v.Type().Elem()).Elem()
			rest, err := parse(e, s)
			if err != nil {
				return "", err
			}
			v.Set(reflect.Append(v, e))
			s = rest
		}
		return s[1:], nil
	case reflect.Array:
		if !strings.HasPrefix(s, "[") {
			return "", errors.New("not an array: " + s)
		}
		s = s[1:]
		for i := range v.Len() {
			if i > 0 {
				if !strings.HasPrefix(s, ",") {
					return "", errors.New("an array ends early: " + s)
				}
				s = s[1:]
			}
			rest, err := parse(v.Index(i), s)
			if err != nil {
				return "", err
			}
			s = rest
		}
		if !strings.HasPrefix(s, "]") {
			return "", errors.New("an array is too long: " + s)
		}
		return s[1:], nil
	case reflect.Struct:
		if !strings.HasPrefix(s, "{") {
			return "", errors.New("not a struct: " + s)
		}
		s = s[1:]
		for i := range v.NumField() {
			if i > 0 {
				if !strings.HasPrefix(s, ",") {
					return "", errors.New("a struct ends early: " + s)
				}
				s = s[1:]
			}
			// A field need not be exported: it is set where it is.
			f := v.Field(i)
			f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
			rest, err := parse(f, s)
			if err != nil {
				return "", err
			}
			s = rest
		}
		if !strings.HasPrefix(s, "}") {
			return "", errors.New("a struct does not end: " + s)
		}
		return s[1:], nil
	}
	return "", errors.New("a value of kind " + v.Kind().String())
}

// quote writes a string as a token: no space is left in it.
func quote(s string) string {
	return strings.ReplaceAll(strconv.QuoteToASCII(s), " ", "\\x20")
}

// write writes v as a token, as parse reads one; an error is nil or
// error(its message), a slice of bytes a string, and any other slice, nil or
// not, [its elements, by commas].
func write(v reflect.Value) (string, error) {
	if v.Type() == errorType {
		if v.IsNil() {
			return "nil", nil
		}
		if byName {
			// Which sentinel it is, told by the value and not by its message.
			for _, k := range keys {
				if v.Interface() == any(*sentinels[k]) {
					return "sentinel(" + quote(k) + ")", nil
				}
			}
		}
		return "error(" + quote(v.Interface().(error).Error()) + ")", nil
	}
	switch v.Type() {
	case timeType:
		t := v.Interface().(time.Time)
		sec := int64(uint64(t.Unix()) + uint64(unixToInternal))
		return "T(" + strconv.FormatInt(sec, 10) + "," + strconv.Itoa(t.Nanosecond()) + "," + writeLoc(t.Location()) + ")", nil
	case locType:
		return writeLoc(v.Interface().(*time.Location)), nil
	}
	switch v.Kind() {
	case reflect.Bool:
		return strconv.FormatBool(v.Bool()), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10), nil
	case reflect.String:
		return quote(v.String()), nil
	case reflect.Pointer:
		if v.IsNil() {
			return "nil", nil
		}
		p, err := write(v.Elem())
		if err != nil {
			return "", err
		}
		return "&" + p, nil
	case reflect.Struct:
		parts := make([]string, v.NumField())
		for i := range v.NumField() {
			f := v.Field(i)
			if !f.CanInterface() {
				if !f.CanAddr() {
					c := reflect.New(v.Type()).Elem()
					c.Set(v)
					f = c.Field(i)
				}
				f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
			}
			p, err := write(f)
			if err != nil {
				return "", err
			}
			parts[i] = p
		}
		return "{" + strings.Join(parts, ",") + "}", nil
	case reflect.Map:
		if v.IsNil() {
			return "nil", nil
		}
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
		parts := make([]string, len(keys))
		for i, k := range keys {
			p, err := write(v.MapIndex(k))
			if err != nil {
				return "", err
			}
			parts[i] = quote(k.String()) + ":" + p
		}
		return "{" + strings.Join(parts, ",") + "}", nil
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 {
			return quote(string(v.Bytes())), nil
		}
		parts := make([]string, v.Len())
		for i := range v.Len() {
			p, err := write(v.Index(i))
			if err != nil {
				return "", err
			}
			parts[i] = p
		}
		return "[" + strings.Join(parts, ",") + "]", nil
	}
	return "", errors.New("a result of kind " + v.Kind().String())
}

func call(fn reflect.Value, args []string, inout []int) (line string) {
	t := fn.Type()
	// A context is given to a function that takes one, and is no argument: it
	// comes first, or after the receiver of a method.
	at := slices.IndexFunc(slices.Collect(t.Ins()), func(p reflect.Type) bool { return p == ctxType })
	if at >= 0 && at <= len(args) {
		args = slices.Insert(args, at, "")
	}
	if len(args) != t.NumIn() {
		return fmt.Sprintf("error %d arguments for %d parameters", len(args), t.NumIn())
	}
	in := make([]reflect.Value, len(args))
	for i, a := range args {
		if i == at {
			in[i] = reflect.ValueOf(context.Background())
			continue
		}
		k := i
		if at >= 0 && i > at {
			k--
		}
		v := reflect.New(t.In(i)).Elem()
		to := v
		var buffer io.StringWriter
		if slices.Contains(inout, k) {
			p := reflect.New(t.In(i).Elem())
			v.Set(p)
			to = p.Elem()
			if isBuffer(to.Type()) {
				buffer = p.Interface().(io.StringWriter)
				to = reflect.New(reflect.TypeFor[string]()).Elem()
			}
		}
		rest, err := parse(to, a)
		if err != nil {
			return "error " + err.Error()
		}
		if rest != "" {
			return "error more than a value: " + a
		}
		if buffer != nil {
			buffer.WriteString(to.String())
		}
		in[i] = v
	}
	defer func() {
		if r := recover(); r != nil {
			kind := "panic"
			if e, ok := r.(runtime.Error); ok {
				switch {
				case strings.Contains(e.Error(), "divide by zero"):
					kind = "divide"
				case strings.Contains(e.Error(), "negative shift amount"):
					kind = "shift"
				default:
					kind = "runtime"
				}
			}
			line = "panic " + kind + " " + strconv.Quote(fmt.Sprint(r))
		}
	}()
	parts := []string{"ok"}
	results := fn.Call(in)
	var written []reflect.Value
	for _, k := range inout {
		i := k
		if at >= 0 && i >= at {
			i++
		}
		p := in[i].Elem()
		if isBuffer(p.Type()) {
			p = reflect.ValueOf(in[i].Interface().(fmt.Stringer).String())
		}
		written = append(written, p)
	}
	for _, o := range append(written, results...) {
		p, err := write(o)
		if err != nil {
			return "error " + err.Error()
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, " ")
}

// isBuffer reports whether t is strings.Builder or bytes.Buffer.
func isBuffer(t reflect.Type) bool {
	return t.PkgPath() == "bytes" && t.Name() == "Buffer" || t.PkgPath() == "strings" && t.Name() == "Builder"
}
`
