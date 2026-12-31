package compiler

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	gotypes "go/types"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/internal/cleanup"
	"github.com/135yshr/whisker/internal/goenv"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goeffect"
	"github.com/135yshr/whisker/pkg/suggest"
	"github.com/135yshr/whisker/runtime/observe"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// GoVersion is a Go package at one version of its module, read for `whisker
// compare`: its functions, what they run, and a directory to build a program
// that calls them in.
type GoVersion struct {
	// Package is as GoFunctions reads it, with the functions that take
	// nothing to generate not left out.
	Package suggest.Package
	// Module is the path of the module the package is of, and Version the one
	// read.
	Module, Version string
	// Others are the other modules the package is built from, a line each, in
	// order.
	Others []string
	// Language is the version of Go the package is written in.
	Language string

	c         *Compiler
	site      *buildSite
	release   func()
	types     *gotypes.Package
	g         *goPackages
	moduleDir string
	// decls are the declarations of the package, once read.
	decls *declared
}

// GoFunction is what compare knows of a function or method of a GoVersion.
type GoFunction struct {
	// Signature is the types of what it takes and gives.
	Signature string
	// Source is a digest of the code a call of it runs (see
	// goeffect.Judgment.Source), and "" where it is not known.
	Source string
	// Strings, Runes and Ints are the literals of that code.
	Strings []string
	Runes   []rune
	Ints    []int64
	// Keeps is what of it changes, or depends on, memory that lasts from one
	// call to the next, and where, and "" for one known not to.
	Keeps string
	// Unsafe is where it uses package unsafe, and how, and "" where it does not.
	Unsafe string
	// Varies is where it may read the clock or a random number, and Seeded where
	// the package or what it imports does as the program starts, and "" where
	// they do not.
	Varies, Seeded string
	// Prints says that it may write to a standard stream.
	Prints bool
}

// ReadGoVersion reads the package importPath at version of its module, as a
// program that names it with @ reads it. Close the answer.
func (c *Compiler) ReadGoVersion(srcPath, importPath, version string) (*GoVersion, error) {
	prog := &ast.Program{Stmts: []ast.Stmt{&ast.FetchStmt{Path: importPath, Go: true, Version: version}}}
	env, site, release, err := c.readGoSite(prog, srcPath)
	if err != nil {
		release()
		return nil, err
	}
	v := &GoVersion{c: c, site: site, release: release}
	if v.Package, v.types, err = goFunctionsOf(env, importPath, true); err != nil {
		release()
		return nil, err
	}
	v.g = env.pkgs.(*goPackages)
	listed, err := c.listDeps(site.dir, []string{importPath})
	if err != nil {
		release()
		return nil, err
	}
	for _, p := range listed {
		if p.ImportPath == importPath && p.Module != nil {
			v.Module, v.Version, v.moduleDir = p.Module.Path, p.Module.Version, p.Module.Dir
		}
	}
	if v.Module == "" {
		release()
		return nil, fmt.Errorf("error: %s is of no module, so it has no versions", importPath)
	}
	for path, from := range depsOf(listed) {
		if from != v.Module && !strings.HasPrefix(from, v.Module+" ") {
			v.Others = append(v.Others, path+": "+from)
		}
	}
	slices.Sort(v.Others)
	v.Language = v.types.GoVersion()
	return v, nil
}

// Close removes what reading v made.
func (v *GoVersion) Close() { v.release() }

// object is the function or method key names.
func (v *GoVersion) object(key string) *gotypes.Func {
	name, method, isMethod := strings.Cut(key, ".")
	obj := v.types.Scope().Lookup(name)
	if !isMethod {
		fn, _ := obj.(*gotypes.Func)
		return fn
	}
	if obj == nil {
		return nil
	}
	m, _, _ := gotypes.LookupFieldOrMethod(gotypes.NewPointer(obj.Type()), false, v.types, method)
	fn, _ := m.(*gotypes.Func)
	return fn
}

// Function is what is known of the function key.
func (v *GoVersion) Function(key string) GoFunction {
	var out GoFunction
	fn := v.object(key)
	if fn == nil {
		return out
	}
	out.Signature = signatureOf(fn)
	within, j, effect := v.g.reach(v.Package.Path, key)
	switch {
	case !within:
		return out
	case effect != nil:
		out.Keeps = effect.Error()
	}
	if j.Unsafe != nil {
		out.Unsafe = j.Unsafe.Error()
	}
	if j.Varies != nil {
		out.Varies = j.Varies.Error()
	}
	if j.Seeded != nil {
		out.Seeded = j.Seeded.Error()
	}
	out.Prints = j.Prints
	out.Source, out.Strings, out.Runes, out.Ints = j.Source, j.Strings, j.Runes, j.Ints
	return out
}

// signatureOf is the types of what fn takes and gives, without the names of its
// parameters and results, and with its type parameters named by their place:
// two that are written so alike are called alike.
func signatureOf(fn *gotypes.Func) string {
	sig := fn.Signature()
	path := func(p *gotypes.Package) string { return p.Path() }
	var names []string
	var params strings.Builder
	for _, list := range []*gotypes.TypeParamList{sig.RecvTypeParams(), sig.TypeParams()} {
		for tp := range list.TypeParams() {
			names = append(names, tp.Obj().Name())
			params.WriteString(" $" + strconv.Itoa(len(names)-1) + " " + gotypes.TypeString(tp.Constraint(), path) + ";")
		}
	}
	list := func(vars *gotypes.Tuple, repeats bool) []string {
		var out []string
		for v := range vars.Variables() {
			out = append(out, gotypes.TypeString(v.Type(), path))
		}
		if repeats {
			out[len(out)-1] = "..." + strings.TrimPrefix(out[len(out)-1], "[]")
		}
		return out
	}
	out := "func(" + strings.Join(list(sig.Params(), sig.Variadic()), ", ") + ")"
	switch results := list(sig.Results(), false); len(results) {
	case 0:
	case 1:
		out += " " + results[0]
	default:
		out += " (" + strings.Join(results, ", ") + ")"
	}
	if recv := sig.Recv(); recv != nil {
		if _, pointer := gotypes.Unalias(recv.Type()).(*gotypes.Pointer); pointer {
			out = "(*) " + out
		}
	}
	if len(names) == 0 {
		return out
	}
	out = "[" + params.String() + "] " + out
	for i, name := range names {
		word := regexp.MustCompile(`(^|[^\w./$])` + regexp.QuoteMeta(name) + `\b`)
		out = word.ReplaceAllString(out, "${1}$$"+strconv.Itoa(i))
	}
	return out
}

// Shown are the types held by what the functions keys give whose String is
// judged to have no side effect.
func (v *GoVersion) Shown(keys []string) []string {
	var found []*gotypes.Named
	seen := map[gotypes.Type]bool{}
	for _, key := range keys {
		if fn := v.object(key); fn != nil {
			heldIn(fn.Type(), v.types, seen, &found)
			if recv := fn.Signature().Recv(); recv != nil {
				heldIn(recv.Type(), v.types, seen, &found)
			}
		}
	}
	// Only what stays in the memory of the program is run at all.
	return slices.DeleteFunc(v.g.shownOf(found), func(shown string) bool {
		at := strings.LastIndex(shown, ".")
		extent, j, _ := v.g.effects.Reach(v.Package.Path, shown[:at], shown[at+1:]+".String")
		return extent == goeffect.Outside || j.Varies != nil || j.Prints
	})
}

// shows reports whether the function key may be called to see what a value
// holds: it gives the same each time, and writes nothing out.
func (v *GoVersion) shows(key string) bool {
	within, j, _ := v.g.reach(v.Package.Path, key)
	return within && j.Varies == nil && !j.Prints
}

// maxLooks is how many methods of a type are called to see what a value holds.
const maxLooks = 8

// Looks are, for each type of the package, the methods that both versions have
// alike and may call, which give something and take nothing but plain values:
// what shows from outside what a value of the type holds. A method is one only
// where what it does is written alike in both, so that one that changed is not
// told as a difference of every function that gives such a value, and where it
// starts no goroutine and waits on no channel.
func Looks(older, newer *GoVersion) map[string][]string {
	out := map[string][]string{}
	scope := older.types.Scope()
	for _, name := range scope.Names() {
		obj, ok := scope.Lookup(name).(*gotypes.TypeName)
		if !ok || obj.IsAlias() || gotypes.IsInterface(obj.Type()) {
			continue
		}
		for m := range gotypes.NewMethodSet(gotypes.NewPointer(obj.Type())).Methods() {
			fn, ok := m.Obj().(*gotypes.Func)
			if !ok || !fn.Exported() || fn.Signature().Results().Len() == 0 || len(out[older.Package.Path+"."+name]) == maxLooks {
				continue
			}
			plain := true
			for p := range fn.Signature().Params().Variables() {
				_, basic := p.Type().Underlying().(*gotypes.Basic)
				plain = plain && basic
			}
			key := name + "." + fn.Name()
			if !plain || fn.Signature().Variadic() || newer.object(key) == nil ||
				older.Function(key).Signature != newer.Function(key).Signature || !older.shows(key) || !newer.shows(key) ||
				!lookedThrough(older, newer, fn) {
				continue
			}
			out[older.Package.Path+"."+name] = append(out[older.Package.Path+"."+name], fn.Name())
		}
	}
	return out
}

// lookedThrough reports whether the method m of the older version does in both
// what it does in the older one, and waits for nothing. A method of another
// package that a type embeds is kept where it is of the standard library.
func lookedThrough(older, newer *GoVersion, m *gotypes.Func) bool {
	if m.Pkg() != older.types {
		return !strings.HasPrefix(m.Pkg().Path()+"/", older.Module+"/")
	}
	recv := gotypes.Unalias(m.Signature().Recv().Type())
	if p, ok := recv.(*gotypes.Pointer); ok {
		recv = gotypes.Unalias(p.Elem())
	}
	n, ok := recv.(*gotypes.Named)
	if !ok {
		return false
	}
	key := n.Obj().Name() + "." + m.Name()
	does := older.does(key)
	return does != "" && does == newer.does(key) && !older.waits(key)
}

// Observed is a function a program of Build calls: its key, and the key of the
// function that makes each of its operands, "" for one written in the call.
type Observed struct {
	Key string
	// Expr is the Go that names it, with its type arguments.
	Expr   string
	Makers []string
	// MakerValues is how many values each maker is given.
	MakerValues []int
	// Recipe says of each operand that it is written as a recipe.
	Recipe []bool
	// Uses are the functions its recipes name.
	Uses []Used
	// History is the place of the operand that is calls made on the receiver
	// first, and 0 where there is none.
	History int
	// Reads are the methods that are called afterwards on the receiver of a
	// method that gives nothing.
	Reads []Used
}

// Used is a function a recipe names: the name it goes by there, the Go that
// names it, and its key.
type Used struct {
	Name, Expr, Key string
	// Aside is a function that is called only before or after the one that is
	// compared, on its receiver.
	Aside bool
	// Import is the package of the standard library Expr names, or "".
	Import string
}

// observer writes the program that calls fns.
func (v *GoVersion) observer(fns []Observed, said []string, looks map[string][]string, errs ErrorNames) string {
	var b strings.Builder
	fmt.Fprintf(&b, "package main\n\nimport (\n\tlib %q\n\t%q\n%s)\n\nfunc main() {\n\tobserve.Serve(%#v, observe.Own{Module: %q, Looks: %#v, Errors: %s}, map[string]observe.Target{\n",
		v.Package.Path, observePackage, errs.imports()+standardImports(fns), said, v.Module, looks, errs.expr())
	for _, f := range fns {
		fmt.Fprintf(&b, "\t\t%q: {Fn: %s, Operands: []observe.Operand{", f.Key, f.Expr)
		for i, maker := range f.Makers {
			switch {
			case f.History > 0 && i == f.History:
				b.WriteString("{History: true},")
			case f.Recipe[i]:
				b.WriteString("{Recipe: true},")
			case maker == "":
				b.WriteString("{},")
			default:
				fmt.Fprintf(&b, "{Maker: lib.%s, N: %s},", maker, strconv.Itoa(f.MakerValues[i]))
			}
		}
		b.WriteString("}")
		if len(f.Uses) > 0 {
			b.WriteString(", Makers: map[string]any{")
			for _, u := range f.Uses {
				fmt.Fprintf(&b, "%q: %s,", u.Name, u.Expr)
			}
			b.WriteString("}")
		}
		if len(f.Reads) > 0 {
			b.WriteString(", Reads: []observe.Read{")
			for _, u := range f.Reads {
				fmt.Fprintf(&b, "{%q, %s},", u.Name, u.Expr)
			}
			b.WriteString("}")
		}
		b.WriteString("},\n")
	}
	b.WriteString("\t})\n}\n")
	return b.String()
}

// standardImports are the imports of the packages the makers of fns name.
func standardImports(fns []Observed) string {
	paths := map[string]bool{}
	for _, f := range fns {
		for _, u := range f.Uses {
			if u.Import != "" {
				paths[u.Import] = true
			}
		}
	}
	var b strings.Builder
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		fmt.Fprintf(&b, "\tstd_%s %q\n", strings.ReplaceAll(path, "/", "_"), path)
	}
	return b.String()
}

// observePackage is the package of the runtime the programs of compare run.
const observePackage = whiskerModulePath + "/runtime/observe"

// Build builds the program that calls fns, said being the types whose String
// it may run, and answers its path. The Go of the package's module counts its
// steps in it, so that a call that does not end is stopped at the same point on
// every machine. It is a *goreader.InitCode where a package it links may reach
// outside the memory of the program when it starts.
func (v *GoVersion) Build(fns []Observed, said []string, looks map[string][]string, errs ErrorNames) (string, error) {
	c, site := v.c, v.site
	if err := c.finishBuildDir(site, buildFile{"main.go", v.observer(fns, said, looks, errs)}); err != nil {
		return "", err
	}
	if err := c.refuseInitCodeBut(site, func(path string) *goeffect.Effect { return v.g.effects.StartReach(v.Package.Path, path) }); err != nil {
		return "", err
	}
	if err := v.copyModule(); err != nil {
		return "", err
	}
	overlay, err := c.countUserSteps(site)
	if err != nil {
		return "", err
	}
	bin := filepath.Join(site.dir, goenv.Exe("observe"))
	build := c.goCommand(site.dir, "build", "-o", bin, "-overlay="+overlay, ".")
	var wrote bytes.Buffer
	build.Stderr = &wrote
	if err := build.Run(); err != nil {
		return "", fmt.Errorf("error: go build failed: %w\n%s", err, strings.TrimSpace(wrote.String()))
	}
	return bin, nil
}

// copyModule has the build read the package's module from a copy of it in the
// build directory: the go command takes no overlay of its cache, and steps are
// counted by one.
func (v *GoVersion) copyModule() error {
	to := filepath.Join(v.site.dir, observe.Counted)
	err := filepath.WalkDir(v.moduleDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(v.moduleDir, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel != "." {
				// Another module, which the build reads where it is.
				if _, missing := os.Stat(filepath.Join(path, "go.mod")); missing == nil {
					return filepath.SkipDir
				}
			}
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), text, 0o644)
	})
	if err != nil {
		return fmt.Errorf("error: Cannot copy %s to count its steps: %w", v.Module, err)
	}
	if _, err := os.Stat(filepath.Join(to, "go.mod")); errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(filepath.Join(to, "go.mod"), []byte("module "+v.Module+"\n"), 0o644); err != nil {
			return fmt.Errorf("error: Cannot write go.mod: %w", err)
		}
	}
	edit := v.c.goCommand(v.site.dir, "mod", "edit", "-replace="+v.Module+"=./"+observe.Counted)
	if said, err := runSaying(edit); err != nil {
		return fmt.Errorf("error: go mod edit failed: %w\n%s", err, strings.TrimSpace(said))
	}
	if said, err := v.c.tidy(v.site.dir); err != nil {
		return fmt.Errorf("%w\n%s", err, said)
	}
	return nil
}

const (
	// compareMemory is how many MiB a call of compare may ask for in all.
	compareMemory = 2048
	// callTime is how long one call may take before the program is ended:
	// only what counts no steps, such as Go outside the package's module,
	// comes near it.
	callTime = 10 * time.Second
	// stoppedTime is how long the calls that were ended so may take in all.
	// Once they did, a call has laterCallTime: a package may have a hundred
	// functions that do not end for some number.
	stoppedTime   = time.Minute
	laterCallTime = time.Second
)

// Observer runs the program of Build and answers its calls. It starts the
// program again after a call that ended it. Close it.
type Observer struct {
	bin, home string
	remove    func()
	run       *exec.Cmd
	drop      func()
	in        io.WriteCloser
	// out and errs are what it writes to standard output and to standard error,
	// and last is what it wrote to standard error after its last answer, once errs
	// is closed.
	out, errs chan written
	last      *string
	// stopped is how long the calls ended for their time took.
	stopped time.Duration
}

// written is what a call wrote to one stream, and what observe.Serve says after
// it.
type written struct {
	text string
	says []byte
}

// writtenTo is what comes of r, in which observe.Serve starts its lines with mark,
// but for what the program wrote as it started.
// last is what it wrote after the last of those lines, once the channel is closed.
func writtenTo(r io.Reader, mark string) (out chan written, last *string) {
	out, last = make(chan written, 1), new(string)
	go func() {
		defer close(out)
		w := observe.NewWritten(r, mark)
		for first := true; ; first = false {
			text, says, err := w.Next()
			if err != nil {
				*last = text
				return
			}
			if !first {
				out <- written{text, says}
			}
		}
	}()
	return out, last
}

// compareEnv is the environment of a program of compare, which a function may
// read: the same for both versions and on every machine. None of its directories
// is made, since nothing that opens one is run. A package that names time.Local as
// it starts would read a file for it were there no TZ.
var compareEnv = []string{
	"HOME=/home/user", "USER=user", "LOGNAME=user", "SHELL=/bin/sh", "PATH=/usr/local/bin:/usr/bin:/bin", "TMPDIR=/tmp",
	"LANG=C.UTF-8", "TERM=xterm", "TZ=UTC", rttesting.EnvTrialMemory + "=" + strconv.Itoa(compareMemory),
}

// NewObserver is the Observer of the program bin.
func NewObserver(bin string) (*Observer, error) {
	home, remove, err := cleanup.MkdirTemp("whisker-compare-run-*")
	if err != nil {
		return nil, fmt.Errorf("error: Cannot create a directory to run in: %w", err)
	}
	return &Observer{bin: bin, home: home, remove: remove}, nil
}

func (o *Observer) start() error {
	run := exec.Command(o.bin)
	run.Args = []string{"observe"} // where the program is differs from run to run
	run.Dir = o.home
	run.Env = compareEnv
	in, err := run.StdinPipe()
	if err != nil {
		return err
	}
	out, err := run.StdoutPipe()
	if err != nil {
		return err
	}
	errs, err := run.StderrPipe()
	if err != nil {
		return err
	}
	if err := run.Start(); err != nil {
		return err
	}
	// No call can write it but by chance.
	mark := "whisker-compare " + rand.Text() + ":"
	// A write that fails is a program that ended, which the read tells.
	_, _ = io.WriteString(in, mark+"\n")
	o.run, o.in = run, in
	o.out, _ = writtenTo(out, mark)
	o.errs, o.last = writtenTo(errs, mark)
	// A call that does not end would otherwise go on after an interrupt.
	o.drop = cleanup.Add(func() { _ = run.Process.Kill() })
	return nil
}

// Call makes the call of the function key with tokens, how being
// observe.Long, observe.Say, both or neither (see observe.Serve).
func (o *Observer) Call(how, key string, tokens []string) observe.Obs {
	if o.run == nil {
		if err := o.start(); err != nil {
			return observe.Obs{Kind: observe.Broken, Text: "the program could not start: " + err.Error()}
		}
	}
	line := strings.Join(append([]string{how + key}, tokens...), "\t") + "\n"
	// A write that fails is a program that ended, which the read tells.
	_, _ = io.WriteString(o.in, line)
	limit := callTime
	if o.stopped >= stoppedTime {
		limit = laterCallTime
	}
	clock := time.NewTimer(limit)
	defer clock.Stop()
	select {
	case answer, ok := <-o.out:
		if !ok {
			return o.ended()
		}
		// It is written before the answer.
		errs, ok := <-o.errs
		if !ok {
			return o.ended()
		}
		var out observe.Obs
		if err := json.Unmarshal(answer.says, &out); err != nil {
			return observe.Obs{Kind: observe.Broken, Text: err.Error()}
		}
		out.Out, out.Err = answer.text, errs.text
		return out
	case <-clock.C:
		o.stopped += limit
		o.stop()
		return observe.Obs{Kind: observe.Stopped}
	}
}

// noMemory is what Go says as it ends a program it gets no memory for.
var noMemory = regexp.MustCompile(`(?m)^(runtime: out of memory|fatal error: .*(out of memory|cannot allocate memory|cannot map pages))`)

// ended is what the call that ended the program did.
func (o *Observer) ended() observe.Obs {
	o.drain()
	err := o.run.Wait()
	o.run = nil
	o.drop()
	// What the machine has no memory for, or ends for it, would run on another.
	if exit, ok := errors.AsType[*exec.ExitError](err); ok &&
		(exit.ExitCode() == rttesting.MemoryStatus || exit.ExitCode() == -1 || noMemory.MatchString(*o.last)) {
		return observe.Obs{Kind: observe.TooMuch}
	}
	return observe.Obs{Kind: observe.Crashed}
}

// Restart has the next call made in a program that made none before.
func (o *Observer) Restart() { o.stop() }

func (o *Observer) stop() {
	if o.run == nil {
		return
	}
	_ = o.run.Process.Kill()
	o.drain()
	_ = o.run.Wait()
	o.run = nil
	o.drop()
}

// drain reads what is left of what the program wrote.
func (o *Observer) drain() {
	for range o.out {
	}
	for range o.errs {
	}
}

// Close ends the program.
func (o *Observer) Close() {
	o.stop()
	o.remove()
}
