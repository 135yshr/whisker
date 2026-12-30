package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/leanprove"
)

// The Lean proofs of a file are kept beside it, with the same base name:
// foo.lean beside foo.wsk. So check finds them with no flag, and they cannot
// be left out of it by forgetting one.

// lookLean answers why lean cannot be run, or nil when it is on the PATH; a
// test gives its own (see runEnv).
var lookLean = func() error {
	_, err := exec.LookPath("lean")
	return err
}

// proofFile is the path of the proof file of the program at path.
func proofFile(path string) string {
	return strings.TrimSuffix(path, dialect.Whisker.Ext) + ".lean"
}

// checkLean runs `prove -check` on the proof file of each file that has one,
// and answers 1 when one fails. With since, it first reports, for each
// theorem, the definitions it reads that changed since that revision. With
// noLean, the proofs are not checked, and stdout says so; without it, a proof
// file with no Lean to check it is a failure. A file with no proof file is
// left alone.
func checkLean(e *runEnv, files []string, since string, noLean bool, stdout, stderr io.Writer) int {
	status := 0
	var proved []string
	for _, f := range files {
		info, err := os.Stat(proofFile(f))
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			cannotRead(stderr, proofFile(f), err)
			status = 1
		case info.IsDir():
			fmt.Fprintf(stderr, "error: %s is a directory, where the proof file of %s goes\n", proofFile(f), f)
			status = 1
		default:
			proved = append(proved, f)
		}
	}
	if len(proved) == 0 {
		return status
	}
	if since != "" {
		s := &leanSince{since: since, at: map[string]*goSince{}}
		defer s.release()
		for _, f := range proved {
			if !s.report(f, stdout, stderr) {
				status = 1
			}
		}
	}
	if noLean {
		for _, f := range proved {
			fmt.Fprintf(stdout, "skipped: the Lean proofs of %s in %s (-no-lean)\n", f, proofFile(f))
		}
		return status
	}
	if err := e.lookLeanFor(); err != nil {
		names := make([]string, len(proved))
		for i, f := range proved {
			names[i] = proofFile(f)
		}
		fmt.Fprintf(stderr, "error: Lean is needed to check the proofs of %s, and lean was not found on the PATH: install Lean 4, or give -no-lean to skip the Lean proofs\n", strings.Join(names, ", "))
		return 1
	}
	for _, f := range proved {
		if runProve(e, []string{"-check", proofFile(f), f}, stdout, stderr) != 0 {
			status = 1
		}
	}
	return status
}

// leanSince is what check reads of a revision to say which theorems read a
// definition that changed since: what changed, and the revision's tree, once
// per repository.
type leanSince struct {
	since string
	at    map[string]*goSince
}

func (s *leanSince) release() {
	for _, g := range s.at {
		g.release()
	}
}

// report prints, for each theorem of the program at path, each definition the
// theorem reads, directly or through others, whose Lean is not what it was at
// the revision: `foo.lean: clamp_ensures_1 reads Go lib.Clamp, which changed
// since HEAD~1`. That is for a person to know, not a failure: Lean checks the
// proofs against the definitions as they are. A program that did not change,
// in a module whose Go did not, has nothing to report, and neither has one
// that is new since. It answers false, with stderr told why, when the
// revision cannot be read.
func (s *leanSince) report(path string, stdout, stderr io.Writer) bool {
	dir, base := filepath.Dir(path), filepath.Base(path)
	if _, err := gitOutput(dir, "rev-parse", "--verify", "--quiet", s.since+"^{commit}"); err != nil {
		fmt.Fprintf(stderr, "error: %s is not a revision of the repository of %s\n", s.since, path)
		return false
	}
	top, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		fmt.Fprintf(stderr, "error: check -since needs a git repository: %v\n", err)
		return false
	}
	prefix, err := gitOutput(dir, "rev-parse", "--show-prefix")
	if err != nil {
		fmt.Fprintf(stderr, "error: check -since needs a git repository: %v\n", err)
		return false
	}
	top, rel := strings.TrimSpace(top), strings.TrimSpace(prefix)+base
	gs, ok := s.at[top]
	if !ok {
		if gs, err = newGoSince(top, s.since); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return false
		}
		s.at[top] = gs
	}
	// A test file's theorems read the file it tests too. Git writes its paths
	// with slashes on every system. What a program imports can be another file
	// with none changed, through a symbolic link.
	imported := importsFiles(path)
	under := isTestFile(path) && slices.Contains(gs.changed, filepath.ToSlash(inferSourceFile(rel)))
	if !imported && !under && !slices.Contains(gs.changed, rel) && len(gs.goChanged(path)) == 0 {
		return true
	}
	if _, err = gitOutput(dir, "cat-file", "-e", s.since+":./"+base); err != nil {
		return true // new since the revision: there is nothing to compare with
	}
	tree, err := gs.oldTree()
	if err != nil {
		fmt.Fprintf(stderr, "error: cannot read the tree at %s: %v\n", s.since, err)
		return false
	}
	now, ok := exportedDefs(path, false)
	if !ok {
		return true // prove -check reports why
	}
	// A program the export cannot write at the revision had none of the
	// definitions: each is new since, and so changed.
	// Its Go is read as guard reads it.
	old := filepath.Join(tree, filepath.FromSlash(rel))
	files := []string{old}
	if isTestFile(old) {
		if src := inferSourceFile(old); fileExists(src) {
			files = []string{src, old}
		}
	}
	var imports []string
	if read, rerr := (&reader{}).program(files...); rerr == nil {
		imports = guardGoImports(read.prog)
	}
	lent, err := gs.lendGoMod(rel, path, imports)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return false
	}
	was, _ := exportedDefs(filepath.Join(lent, filepath.FromSlash(rel)), true)
	f, err := leanprove.Read(now.res.Source)
	if err != nil {
		return true
	}
	for _, th := range f.Theorems {
		read := leanReads(f.Statements[th], now.bodies)
		for _, d := range now.res.Defs {
			if !read[d.Name] || !defChanged(d, was.bodies, now.bodies) {
				continue
			}
			what := d.Name
			switch {
			case d.Go != nil:
				what = "Go " + d.Go.Qualified
			case d.Func != nil:
				what = now.prog.Shown(path, d.Func.Name)
			}
			fmt.Fprintf(stdout, "%s: %s reads %s, which changed since %s\n", proofFile(path), th, what, s.since)
		}
	}
	return true
}

// importsFiles says whether the program at path imports files, itself or, for a
// test file, through the one it tests. What a program that cannot be read
// imports is not known, and prove -check reports why.
func importsFiles(path string) bool {
	files := []string{path}
	if isTestFile(path) {
		src := inferSourceFile(path)
		if info, err := os.Stat(src); err == nil && !info.IsDir() {
			files = append(files, src)
		}
	}
	return len(withImported(files)) > len(files)
}

// defChanged says whether the text of d is not what it was: its own, or that
// of one of its loops, of a table it uses or of its requires, which export lean
// writes apart.
func defChanged(d leanexport.Def, was, now map[string]string) bool {
	if was[d.Name] != now[d.Name] || d.Requires != "" && was[d.Requires] != now[d.Requires] {
		return true
	}
	for _, l := range slices.Concat(d.Loops, d.Tables) {
		if was[l] != now[l] {
			return true
		}
	}
	return false
}

// leanDefs is a file as export lean writes it, with the text of each of its
// definitions by name.
type leanDefs struct {
	res    *leanexport.Result
	prog   *ast.Program
	bodies map[string]string
}

// exportedDefs exports the program at path as prove does, and answers its
// definitions; ok is false when it cannot be exported. old is as
// exportLeanReading takes it.
func exportedDefs(path string, old bool) (d leanDefs, ok bool) {
	ex, release, ok := exportLeanReading(path, io.Discard, old)
	release()
	if !ok {
		return d, false
	}
	return leanDefs{res: ex.res, prog: ex.prog, bodies: defBodies(ex.res.Source)}, true
}

// defLine starts a definition of a file export lean wrote.
var defLine = regexp.MustCompile(`^def (\S+)`)

// defBodies answers the text of each definition of src by its name: its line
// and the lines of its body, which runs to the first line that is blank or
// starts a new declaration.
func defBodies(src string) map[string]string {
	bodies := map[string]string{}
	lines := strings.Split(src, "\n")
	for i := 0; i < len(lines); i++ {
		m := defLine.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		j := i + 1
		for j < len(lines) && lines[j] != "" && strings.HasPrefix(lines[j], " ") {
			j++
		}
		bodies[m[1]] = strings.Join(lines[i:j], "\n")
		i = j - 1
	}
	return bodies
}

// leanName is a name as a Lean file writes it: «quoted», or dotted.
var leanName = regexp.MustCompile(`«[^»]*»|[\p{L}_][\p{L}\p{N}_'!?]*(?:\.[\p{L}_][\p{L}\p{N}_'!?]*)*`)

// leanReads answers the definitions of bodies that text names, and those that
// they name, and so on. A name followed by a field (`lib.Clamp.toInt`) names
// the definition too.
func leanReads(text string, bodies map[string]string) map[string]bool {
	read := map[string]bool{}
	var walk func(string)
	walk = func(text string) {
		for _, name := range leanName.FindAllString(text, -1) {
			for {
				if body, ok := bodies[name]; ok && !read[name] {
					read[name] = true
					walk(body)
				}
				i := strings.LastIndexByte(name, '.')
				if i < 0 {
					break
				}
				name = name[:i]
			}
		}
	}
	walk(text)
	return read
}

// fileExists says whether there is a file, and no directory, at path.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
