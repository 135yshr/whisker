package verify

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/runtime/rt"
)

// GoBuild is where the comparison program is built: Dir is a directory of a Go
// module from which the packages of the functions read can be imported (the
// build directory a check reads the program's Go packages in), and Go makes a
// go command to run in a directory, in the environment of that build.
type GoBuild struct {
	Dir string
	Go  func(dir string, args ...string) *exec.Cmd
}

// GoRunner runs Go functions of the user's module compiled: one program, built
// once, that calls any of the functions it was built for on the inputs it is
// given.
type GoRunner struct {
	bin string
	// timeout is how long one run of the program may take; GoRunTimeout
	// when it is zero.
	timeout time.Duration
}

// GoRunTimeout is how long the comparison program is given to answer every
// input of one function. The functions it runs have no loops, so it answers
// at once unless something is wrong.
const GoRunTimeout = 30 * time.Second

// goDiffDir is the directory of the comparison program under the build
// directory, and goDiffVar the variable each package is given to hand its
// functions over by.
const (
	goDiffDir = "whiskergodiff"
	goDiffVar = "WhiskerGoDiffFuncs"
)

// BuildGoRunner builds the comparison program for funcs.
//
// A function may be unexported, and so may its parameters' types, so the
// program cannot name them: each package is given one more file, through an
// overlay that leaves the package's own files as they are, holding a table of
// its functions, which the program calls by reflection.
func BuildGoRunner(b GoBuild, funcs []*goreader.Func) (*GoRunner, error) {
	byPkg := map[string][]string{}
	var pkgs []string
	for _, f := range funcs {
		if _, ok := byPkg[f.Pkg]; !ok {
			pkgs = append(pkgs, f.Pkg)
		}
		if !slices.Contains(byPkg[f.Pkg], f.Name) {
			byPkg[f.Pkg] = append(byPkg[f.Pkg], f.Name)
		}
	}
	slices.Sort(pkgs)
	dir := filepath.Join(b.Dir, goDiffDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("error: Cannot create the directory of the comparison program: %w", err)
	}

	// Where each package is, and its name.
	list := b.Go(b.Dir, append([]string{"list", "-f", "{{.ImportPath}}\t{{.Name}}\t{{.Dir}}"}, pkgs...)...)
	var listed bytes.Buffer
	list.Stdout = &listed
	var listErr bytes.Buffer
	list.Stderr = &listErr
	if err := list.Run(); err != nil {
		return nil, fmt.Errorf("error: go list failed for the comparison program: %w\n%s", err, strings.TrimSpace(listErr.String()))
	}
	overlay := map[string]string{}
	var main strings.Builder
	main.WriteString("package main\n\nimport (\n")
	var tables strings.Builder
	n := 0
	for line := range strings.SplitSeq(strings.TrimSpace(listed.String()), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 {
			continue
		}
		path, name, pkgDir := fields[0], fields[1], fields[2]
		var table strings.Builder
		fmt.Fprintf(&table, "package %s\n\n// %s is the functions verify compares with their model.\nvar %s = map[string]any{\n", name, goDiffVar, goDiffVar)
		for _, fn := range byPkg[path] {
			fmt.Fprintf(&table, "\t%q: %s,\n", fn, fn)
		}
		table.WriteString("}\n")
		file := filepath.Join(dir, fmt.Sprintf("table%d.go.txt", n))
		if err := os.WriteFile(file, []byte(table.String()), 0o644); err != nil {
			return nil, fmt.Errorf("error: Cannot write the comparison program: %w", err)
		}
		overlay[freeName(pkgDir)] = file
		fmt.Fprintf(&main, "\tp%d %q\n", n, path)
		fmt.Fprintf(&tables, "\tadd(%q, p%d.%s)\n", path, n, goDiffVar)
		n++
	}
	if n != len(pkgs) {
		return nil, fmt.Errorf("error: go list did not find every package of %s", strings.Join(pkgs, ", "))
	}
	main.WriteString(")\n\nfunc init() {\n")
	main.WriteString(tables.String())
	main.WriteString("}\n")
	// The driver is the same for every program: tables.go only lists the
	// tables it calls into.
	for name, text := range map[string]string{"tables.go": main.String(), "driver.go": goDriver} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			return nil, fmt.Errorf("error: Cannot write the comparison program: %w", err)
		}
	}
	data, err := json.Marshal(map[string]any{"Replace": overlay})
	if err != nil {
		return nil, err
	}
	overlayFile := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlayFile, data, 0o644); err != nil {
		return nil, fmt.Errorf("error: Cannot write the comparison program: %w", err)
	}
	bin := filepath.Join(dir, "compare")
	build := b.Go(dir, "build", "-overlay="+overlayFile, "-o", bin, ".")
	var buildErr bytes.Buffer
	build.Stderr = &buildErr
	if err := build.Run(); err != nil {
		return nil, fmt.Errorf("error: the program that compares the Go functions with their model did not build: %w\n%s", err, strings.TrimSpace(buildErr.String()))
	}
	return &GoRunner{bin: bin}, nil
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

// Run implements GoRun: every input is a line of the program's input, and
// every outcome a line of what it writes.
func (r *GoRunner) Run(f *goreader.Func, cases [][]rt.Value) ([]GoOutcome, error) {
	var in strings.Builder
	key := f.Pkg + "." + f.Name
	for _, c := range cases {
		in.WriteString(key)
		for _, v := range c {
			in.WriteString(" " + goValue(v))
		}
		in.WriteString("\n")
	}
	timeout := r.timeout
	if timeout == 0 {
		timeout = GoRunTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.bin)
	cmd.WaitDelay = time.Second
	cmd.Stdin = strings.NewReader(in.String())
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("error: the comparison program did not answer within %s on %s", timeout, f.Qualified)
	}
	if err != nil {
		return nil, fmt.Errorf("error: the comparison program stopped on %s: %w\n%s", f.Qualified, err, strings.TrimSpace(errs.String()))
	}
	var outcomes []GoOutcome
	sc := bufio.NewScanner(&out)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		kind, rest, _ := strings.Cut(sc.Text(), " ")
		switch kind {
		case "ok":
			outcomes = append(outcomes, GoOutcome{Results: strings.Fields(rest)})
		case "panic":
			what, msg, _ := strings.Cut(rest, " ")
			text, err := strconv.Unquote(msg)
			if err != nil {
				text = msg
			}
			outcomes = append(outcomes, GoOutcome{Panic: what, Message: text})
		default:
			return nil, fmt.Errorf("error: the comparison program could not run %s: %s", f.Qualified, sc.Text())
		}
	}
	if len(outcomes) != len(cases) {
		return nil, fmt.Errorf("error: the comparison program answered %d of %d inputs of %s", len(outcomes), len(cases), f.Qualified)
	}
	return outcomes, nil
}

// goDriver reads lines of a function's key and its arguments, calls the
// function, and writes what it returned or how it panicked.
const goDriver = `// The program verify compares Go functions with their model by.
package main

import (
	"bufio"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
)

var funcs = map[string]reflect.Value{}

// add makes the functions of the package path callable by path.name.
func add(path string, table map[string]any) {
	for name, f := range table {
		funcs[path+"."+name] = reflect.ValueOf(f)
	}
}

// main answers every line of its input.
func main() {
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
		fmt.Fprintln(out, call(fn, fields[1:]))
	}
}

func call(fn reflect.Value, args []string) (line string) {
	t := fn.Type()
	if len(args) != t.NumIn() {
		return fmt.Sprintf("error %d arguments for %d parameters", len(args), t.NumIn())
	}
	in := make([]reflect.Value, len(args))
	for i, a := range args {
		v := reflect.New(t.In(i)).Elem()
		switch v.Kind() {
		case reflect.Bool:
			v.SetBool(a == "true")
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			n, err := strconv.ParseInt(a, 10, 64)
			if err != nil {
				return "error " + err.Error()
			}
			v.SetInt(n)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			n, err := strconv.ParseUint(a, 10, 64)
			if err != nil {
				return "error " + err.Error()
			}
			v.SetUint(n)
		default:
			return "error a parameter of kind " + v.Kind().String()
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
	for _, o := range fn.Call(in) {
		switch o.Kind() {
		case reflect.Bool:
			parts = append(parts, strconv.FormatBool(o.Bool()))
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			parts = append(parts, strconv.FormatInt(o.Int(), 10))
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			parts = append(parts, strconv.FormatUint(o.Uint(), 10))
		default:
			return "error a result of kind " + o.Kind().String()
		}
	}
	return strings.Join(parts, " ")
}
`
