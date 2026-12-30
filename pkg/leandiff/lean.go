package leandiff

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/leanprove"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/runtime/rt"
)

// The Lean side of the comparison is a file: the exported definitions, with no
// theorems, and a #eval! for each input that writes, a line of its own, the
// input's number and what the definition gives on it, written as a token (see
// value.go). The lines go to a file of their own, written as each is worked
// out, so that a definition that does not end on an input is told by the line
// that does not come; what #eval prints, Lean shows only when it is done.

// outFile is the file the #eval lines write to, in the folder Lean runs in.
const outFile = "whisker-compare.out"

// startLine is the line written once the definitions are elaborated, before
// the first input.
const startLine = "start"

// outFunc is the function the #eval lines write with: a name no exported file
// declares at the top level, where it is put.
const outFunc = "«whisker_compare_out»"

// sorryTermination is what a recursive definition is given to be evaluated: a
// proof of its termination is what the AI is asked for, and evaluating it
// does not need one.
const sorryTermination = "decreasing_by all_goals sorry"

// evaluation is one input of a definition, to be evaluated in Lean.
type evaluation struct {
	def  *leanexport.Def
	args []rt.Value
}

// leanFile writes the file that evaluates each of evals, in order, in the
// exported file f, whose definitions defs describe.
func leanFile(f *leanprove.File, defs []leanexport.Def, evals []evaluation) (string, error) {
	terminations := map[string]string{}
	for _, d := range defs {
		if d.Recursive {
			terminations[d.Name] = sorryTermination
		}
		// A Go loop whose definition the export wrote no termination proof
		// under, one with only a condition, is left to the proof too.
		for _, l := range d.OpenLoops {
			terminations[l] = sorryTermination
		}
	}
	src := withoutTheorems(f.Assemble(leanprove.Proofs{Termination: terminations}), f.Namespace)
	var b strings.Builder
	b.WriteString(src)
	if !strings.HasSuffix(src, "\n") {
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "\ndef %s (s : String) : IO Unit := do\n  let h ← IO.FS.Handle.mk %q .append\n  h.putStrLn s\n  h.flush\n\n", outFunc, outFile)
	fmt.Fprintf(&b, "#eval! %s %q\n", outFunc, startLine)
	for i, e := range evals {
		term, err := leanTerm(f.Namespace, e)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "#eval! %s (%q ++ %s)\n", outFunc, strconv.Itoa(i)+"\t", term)
	}
	return b.String(), nil
}

// withoutTheorems takes the theorems out of an exported file: from the
// comment ahead of them to the end of the namespace.
func withoutTheorems(src, namespace string) string {
	start := strings.Index(src, "\n-- Each theorem states a contract")
	end := strings.LastIndex(src, "\nend "+namespace+"\n")
	if start < 0 || end < start {
		return src
	}
	return src[:start+1] + src[end+1:]
}

// leanTerm writes the term that gives, as a token, what the definition of e
// gives on its input.
func leanTerm(ns string, e evaluation) (string, error) {
	call := ns + "." + e.def.Name
	for i, a := range e.args {
		p := e.def.Params[i]
		lit, err := leanLiteral(ns, p.Shape, a)
		if err != nil {
			return "", fmt.Errorf("parameter %s of %s: %w", p.Name, e.def.Name, err)
		}
		call += fmt.Sprintf(" (%s : %s)", lit, leanTypeOf(ns, p.Shape))
	}
	if len(e.args) == 0 {
		call = "(" + call + ")"
	}
	n := 0
	if !e.def.Except {
		return encoder(ns, e.def.Result, "("+call+")", &n), nil
	}
	if e.def.Run {
		// A Run is an Except under an Option. Compiled, one that does not end
		// runs on, as the program does, and gives none never.
		return fmt.Sprintf(`(match ExceptT.run (%s) with | some (.ok v0) => "ok " ++ %s | some (.error e) => "error " ++ reprStr e | none => "none")`,
			call, encoder(ns, e.def.Result, "v0", &n)), nil
	}
	return fmt.Sprintf(`(match %s with | .ok v0 => "ok " ++ %s | .error e => "error " ++ reprStr e)`,
		call, encoder(ns, e.def.Result, "v0", &n)), nil
}

// leanTypeOf writes a shape's type, with the names the file declares in its
// namespace written in full.
func leanTypeOf(ns string, s leanexport.Shape) string {
	switch s.Kind {
	case leanexport.ShapeInt:
		return "Int"
	case leanexport.ShapeNat:
		return "Nat"
	case leanexport.ShapeSigned:
		return fmt.Sprintf("Int%d", s.Bits)
	case leanexport.ShapeUnsigned:
		return fmt.Sprintf("UInt%d", s.Bits)
	case leanexport.ShapeBool:
		return "Bool"
	case leanexport.ShapeRune:
		return "Int32"
	case leanexport.ShapeFloat:
		return "Float"
	case leanexport.ShapeBytes:
		return "(List UInt8)"
	case leanexport.ShapeList:
		return "(List " + leanTypeOf(ns, s.Elems[0]) + ")"
	case leanexport.ShapeOption:
		return "(Option " + leanTypeOf(ns, s.Elems[0]) + ")"
	case leanexport.ShapeTuple:
		parts := make([]string, len(s.Elems))
		for i, e := range s.Elems {
			parts[i] = leanTypeOf(ns, e)
		}
		return "(" + strings.Join(parts, " × ") + ")"
	case leanexport.ShapeError:
		return ns + "." + s.Name
	case leanexport.ShapeStruct, leanexport.ShapeSum:
		name := ns + "." + s.Name
		if s.Type == prelude.Option {
			name = s.Name
		}
		if len(s.Args) == 0 {
			return name
		}
		for _, a := range s.Args {
			name += " " + leanTypeOf(ns, a)
		}
		return "(" + name + ")"
	case leanexport.ShapeMap:
		return "(Option (List ((List UInt8) × " + leanTypeOf(ns, s.Elems[0]) + ")))"
	case leanexport.ShapeDict:
		return "(" + ns + ".Dict " + leanTypeOf(ns, s.Elems[0]) + ")"
	}
	return "Unit"
}

// leanLiteral writes a value of the program as a Lean term of the shape.
func leanLiteral(ns string, s leanexport.Shape, v rt.Value) (string, error) {
	bad := func() (string, error) {
		return "", fmt.Errorf("the value %s is not one of the Lean type %s", rt.PanicReport(v), leanTypeOf(ns, s))
	}
	neg := func(n string) string {
		if strings.HasPrefix(n, "-") {
			return "(" + n + ")"
		}
		return n
	}
	switch s.Kind {
	case leanexport.ShapeRune:
		if c, ok := v.(*rt.Rune); ok {
			return neg(strconv.FormatInt(int64(c.Val), 10)), nil
		}
	case leanexport.ShapeInt, leanexport.ShapeSigned, leanexport.ShapeNat, leanexport.ShapeUnsigned:
		switch n := v.(type) {
		case *rt.Int:
			if n.Val < 0 && (s.Kind == leanexport.ShapeNat || s.Kind == leanexport.ShapeUnsigned) {
				return bad()
			}
			return neg(strconv.FormatInt(n.Val, 10)), nil
		case *rt.UInt:
			return strconv.FormatUint(n.Val, 10), nil
		}
	case leanexport.ShapeBool:
		if b, ok := v.(*rt.Bool); ok {
			return strconv.FormatBool(b.Val), nil
		}
	case leanexport.ShapeFloat:
		if f, ok := v.(*rt.Float); ok {
			return fmt.Sprintf("(Float.ofBits %d)", math.Float64bits(f.Val)), nil
		}
	case leanexport.ShapeBytes:
		if str, ok := v.(*rt.String); ok {
			parts := make([]string, len(str.Val))
			for i := range len(str.Val) {
				parts[i] = strconv.Itoa(int(str.Val[i]))
			}
			return "[" + strings.Join(parts, ", ") + "]", nil
		}
	case leanexport.ShapeList:
		if l, ok := v.(*rt.List); ok {
			return literals(ns, l.Items, func(int) leanexport.Shape { return s.Elems[0] }, "[", "]")
		}
	case leanexport.ShapeTuple:
		if t, ok := v.(*rt.Tuple); ok && len(t.Elems) == len(s.Elems) {
			return literals(ns, t.Elems, func(i int) leanexport.Shape { return s.Elems[i] }, "(", ")")
		}
	case leanexport.ShapeStruct:
		// A struct of Go is a list of its fields; a value of Whisker's
		// carries them by name.
		var items []rt.Value
		switch k := v.(type) {
		case *rt.List:
			items = k.Items
		case *rt.Struct:
			for _, f := range s.Fields {
				items = append(items, k.Fields[f.Source])
			}
		default:
			return bad()
		}
		if len(items) == len(s.Fields) {
			parts := make([]string, len(s.Fields))
			for i, f := range s.Fields {
				lit, err := leanLiteral(ns, f.Shape, items[i])
				if err != nil {
					return "", err
				}
				parts[i] = f.Name + " := " + lit
			}
			return "({ " + strings.Join(parts, ", ") + " } : " + leanTypeOf(ns, s) + ")", nil
		}
	case leanexport.ShapeSum:
		if k, ok := v.(*rt.Struct); ok {
			for _, vr := range s.Variants {
				if vr.Type != k.TypeName {
					continue
				}
				term := ctorIn(ns, s, vr)
				for _, f := range vr.Fields {
					lit, err := leanLiteral(ns, f.Shape, k.Fields[f.Source])
					if err != nil {
						return "", err
					}
					term += " " + lit
				}
				return "(" + term + " : " + leanTypeOf(ns, s) + ")", nil
			}
		}
	case leanexport.ShapeMap:
		// The unit is a nil map, and any other a list of [key, value].
		if _, ok := v.(*rt.UnitValue); ok {
			return "(none : " + leanTypeOf(ns, s) + ")", nil
		}
		if l, ok := v.(*rt.List); ok {
			entry := []leanexport.Shape{{Kind: leanexport.ShapeBytes}, s.Elems[0]}
			parts := make([]string, len(l.Items))
			for i, it := range l.Items {
				kv, ok := it.(*rt.List)
				if !ok || len(kv.Items) != len(entry) {
					return bad()
				}
				lit, err := literals(ns, kv.Items, func(j int) leanexport.Shape { return entry[j] }, "(", ")")
				if err != nil {
					return "", err
				}
				parts[i] = lit
			}
			return "(some [" + strings.Join(parts, ", ") + "] : " + leanTypeOf(ns, s) + ")", nil
		}
	case leanexport.ShapeDict:
		if m, ok := v.(*rt.Map); ok {
			parts := make([]string, 0, m.Len())
			for k, item := range m.All() {
				entry := []rt.Value{rt.NewString(k), item}
				shapes := []leanexport.Shape{{Kind: leanexport.ShapeBytes}, s.Elems[0]}
				lit, err := literals(ns, entry, func(j int) leanexport.Shape { return shapes[j] }, "(", ")")
				if err != nil {
					return "", err
				}
				parts = append(parts, lit)
			}
			return "({ entries := [" + strings.Join(parts, ", ") + "] } : " + leanTypeOf(ns, s) + ")", nil
		}
	case leanexport.ShapeOption:
		if l, ok := v.(*rt.List); ok && len(l.Items) == 0 {
			return "none", nil
		} else if ok && len(l.Items) == 1 {
			lit, err := leanLiteral(ns, s.Elems[0], l.Items[0])
			if err != nil {
				return "", err
			}
			return "(some " + lit + ")", nil
		}
	}
	return bad()
}

// ctorIn is the constructor of a variant as a term outside the namespace
// writes it.
func ctorIn(ns string, s leanexport.Shape, v leanexport.ShapeVariant) string {
	if s.Type == prelude.Option {
		return v.Ctor
	}
	return ns + "." + v.Ctor
}

// literals writes vs, the i-th of the shape of(i), between open and closing.
func literals(ns string, vs []rt.Value, of func(int) leanexport.Shape, open, closing string) (string, error) {
	parts := make([]string, len(vs))
	for i, it := range vs {
		lit, err := leanLiteral(ns, of(i), it)
		if err != nil {
			return "", err
		}
		parts[i] = lit
	}
	return open + strings.Join(parts, ", ") + closing, nil
}

// encoder writes the Lean term that writes x, a term of the shape, as a
// token; n numbers the names it binds.
func encoder(ns string, s leanexport.Shape, x string, n *int) string {
	fresh := func() string {
		*n++
		return "v" + strconv.Itoa(*n)
	}
	switch s.Kind {
	case leanexport.ShapeInt, leanexport.ShapeNat, leanexport.ShapeBool:
		return "(toString " + x + ")"
	case leanexport.ShapeSigned, leanexport.ShapeRune:
		return "(toString " + x + ".toInt)"
	case leanexport.ShapeUnsigned:
		return "(toString " + x + ".toNat)"
	case leanexport.ShapeFloat:
		return `("~" ++ toString ` + x + `.toBits)`
	case leanexport.ShapeBytes:
		return `("#[" ++ String.intercalate "," (List.map (fun (b : UInt8) => toString b.toNat) ` + x + `) ++ "]")`
	case leanexport.ShapeList:
		v := fresh()
		return fmt.Sprintf(`("[" ++ String.intercalate "," (List.map (fun (%s : %s) => %s) %s) ++ "]")`,
			v, leanTypeOf(ns, s.Elems[0]), encoder(ns, s.Elems[0], v, n), x)
	case leanexport.ShapeError:
		at := ns + "." + s.Name
		arms := []string{fmt.Sprintf(`| %s.nil => "nil"`, at)}
		for _, c := range s.Errors {
			if c.Key == "" {
				v := fresh()
				msg := encoder(ns, leanexport.Shape{Kind: leanexport.ShapeBytes}, v, n)
				arms = append(arms, fmt.Sprintf(`| %s.%s%s %s => "error(" ++ %s ++ ")"`, at, c.Name, strings.Repeat(" _", c.Before), v, msg))
				continue
			}
			arms = append(arms, fmt.Sprintf("| %s.%s => %q", at, c.Name, "sentinel("+strconv.Quote(c.Key)+")"))
		}
		return fmt.Sprintf("(match (%s : %s) with %s)", x, at, strings.Join(arms, " "))
	case leanexport.ShapeOption:
		v := fresh()
		return fmt.Sprintf(`(match %s with | none => "nil" | some %s => "&" ++ %s)`, x, v, encoder(ns, s.Elems[0], v, n))
	case leanexport.ShapeTuple:
		// A product nests to the right, as (a, b, c) does.
		names := make([]string, len(s.Elems))
		parts := make([]string, len(s.Elems))
		for i, e := range s.Elems {
			names[i] = fresh()
			parts[i] = encoder(ns, e, names[i], n)
		}
		return fmt.Sprintf(`(match %s with | (%s) => "(" ++ %s ++ ")")`, x, strings.Join(names, ", "), strings.Join(parts, ` ++ "," ++ `))
	case leanexport.ShapeSum:
		arms := make([]string, len(s.Variants))
		for i, vr := range s.Variants {
			pat := ctorIn(ns, s, vr)
			parts := make([]string, len(vr.Fields))
			for j, f := range vr.Fields {
				v := fresh()
				pat += " " + v
				parts[j] = encoder(ns, f.Shape, v, n)
			}
			token := fmt.Sprintf("%q", "@"+vr.Name+"{}")
			if len(parts) > 0 {
				token = fmt.Sprintf(`%q ++ %s ++ "}"`, "@"+vr.Name+"{", strings.Join(parts, ` ++ "," ++ `))
			}
			arms[i] = "| " + pat + " => " + token
		}
		return fmt.Sprintf("(match (%s : %s) with %s)", x, leanTypeOf(ns, s), strings.Join(arms, " "))
	case leanexport.ShapeMap:
		entries, e := fresh(), fresh()
		key := encoder(ns, leanexport.Shape{Kind: leanexport.ShapeBytes}, e+".1", n)
		return fmt.Sprintf(`(match %s with | none => "nil" | some %s => "{" ++ String.intercalate "," (List.map (fun (%s : (List UInt8) × %s) => %s ++ ":" ++ %s) %s) ++ "}")`,
			x, entries, e, leanTypeOf(ns, s.Elems[0]), key, encoder(ns, s.Elems[0], e+".2", n), entries)
	case leanexport.ShapeDict:
		e := fresh()
		key := encoder(ns, leanexport.Shape{Kind: leanexport.ShapeBytes}, e+".1", n)
		return fmt.Sprintf(`("%%{" ++ String.intercalate "," (List.map (fun (%s : (List UInt8) × %s) => %s ++ ":" ++ %s) (%s).entries) ++ "}")`,
			e, leanTypeOf(ns, s.Elems[0]), key, encoder(ns, s.Elems[0], e+".2", n), x)
	case leanexport.ShapeStruct:
		v := fresh()
		parts := make([]string, len(s.Fields))
		for i, f := range s.Fields {
			parts[i] = encoder(ns, f.Shape, v+"."+f.Name, n)
		}
		if len(parts) == 0 {
			return `"{}"`
		}
		return fmt.Sprintf(`(match (%s : %s) with | %s => "{" ++ %s ++ "}")`, x, leanTypeOf(ns, s), v, strings.Join(parts, ` ++ "," ++ `))
	}
	return `"?"`
}

// Eval evaluates the file that src is, run in a folder of its own, and
// answers the lines its #eval lines wrote. Lean is stopped where it takes
// longer than the limits give it: to take the definitions, up to the start
// line, or to evaluate one input, after it. Nothing else bounds it, so it ends
// within the time to take the definitions and that of each input.
type Eval func(ctx context.Context, src string, limits Limits) (Evaluated, error)

// Limits are the times an Eval gives Lean: Start to take the definitions, and
// PerInput to evaluate each input.
type Limits struct {
	Start, PerInput time.Duration
}

// Evaluated is what an Eval came to.
type Evaluated struct {
	// Lines are the lines the #eval lines wrote, in order.
	Lines []string
	// Stuck says that Lean was stopped, as the evaluation after the last line
	// took longer than it is given; NotStarted that it was stopped before
	// the start line, as it took longer to take the definitions.
	Stuck, NotStarted bool
	// Output is what Lean printed, and Status what it ended with.
	Output string
	Status int
}

// pollEvery is how often the lines written are looked at.
const pollEvery = 50 * time.Millisecond

// RunEval evaluates with the lean program at bin, in a new folder in dir for
// each file, with Whisker's Lean library built at lib (see
// leanprove.BuildLibrary), when it is not "", on Lean's path. Lean is given a
// large stack, as the program is: a definition that calls itself deep is
// evaluated as deep as Go runs it.
func RunEval(bin, dir, lib string) Eval {
	return func(ctx context.Context, src string, limits Limits) (Evaluated, error) {
		work, err := os.MkdirTemp(dir, "compare-*")
		if err != nil {
			return Evaluated{}, err
		}
		defer os.RemoveAll(work)
		if werr := os.WriteFile(filepath.Join(work, "Compare.lean"), []byte(src), 0o600); werr != nil {
			return Evaluated{}, werr
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "--tstack=1048576", "Compare.lean")
		cmd.Dir = work
		cmd.Env = leanprove.LeanEnv(lib)
		cmd.WaitDelay = 10 * time.Second
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if serr := cmd.Start(); serr != nil {
			return Evaluated{}, serr
		}
		// done is closed once Lean has ended, with werr what it ended with.
		var werr error
		done := make(chan struct{})
		go func() {
			werr = cmd.Wait()
			close(done)
		}()
		path := filepath.Join(work, outFile)
		var lines []string
		began := time.Now()
		last := began
		tick := time.NewTicker(pollEvery)
		defer tick.Stop()
		// stop stops Lean, whose end then says nothing more.
		stop := func() {
			cancel()
			<-done
		}
		for {
			select {
			case <-done:
				lines = readLines(path)
				if ctx.Err() != nil {
					return Evaluated{Lines: lines, Output: out.String()}, ctx.Err()
				}
				ev := Evaluated{Lines: lines, Output: out.String()}
				if exit, ok := errors.AsType[*exec.ExitError](werr); ok {
					ev.Status = exit.ExitCode()
				} else if werr != nil {
					return Evaluated{}, werr
				}
				return ev, nil
			case <-tick.C:
				now := readLines(path)
				if len(now) > len(lines) {
					lines, last = now, time.Now()
				}
				// The time an input has starts once the definitions are
				// elaborated, which has a time of its own.
				switch {
				case len(lines) == 0 && time.Since(began) > limits.Start:
					stop()
					return Evaluated{NotStarted: true, Output: out.String()}, nil
				case len(lines) > 0 && time.Since(last) > limits.PerInput:
					stop()
					return Evaluated{Lines: lines, Stuck: true, Output: out.String()}, nil
				}
			}
		}
	}
}

// readLines reads the whole lines of the file at path: the last, until it
// ends with a line break, is being written.
func readLines(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var lines []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<26)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if len(data) > 0 && data[len(data)-1] != '\n' && len(lines) > 0 {
		lines = lines[:len(lines)-1]
	}
	return lines
}
