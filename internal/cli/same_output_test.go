package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// sameEachRun fails the test where run prints something else, or ends with
// another status, in one of the runs after the first.
func sameEachRun(t *testing.T, what string, runs int, run func(stdout, stderr io.Writer) int) string {
	t.Helper()
	var first string
	for i := range runs {
		var out, errOut bytes.Buffer
		status := run(&out, &errOut)
		said := fmt.Sprintf("%s%sstatus %d", out.String(), errOut.String(), status)
		if i == 0 {
			first = said
		} else if said != first {
			t.Errorf("%s: run %d says\n%s\nand the first said\n%s", what, i+1, said, first)
			break
		}
	}
	return first
}

// manyReasons is a program each of whose functions gives several reasons, or
// several things to say, in no order of their own: a run that took them in
// the order of a Go map would say another each time.
const manyReasons = `type Small struct {
  a Int
  b Int
} requires a > 0

fn apple[T](x T) T { x }

fn berry[T](x T) T { x }

fn cherry[T](x T) T { x }

fn date(x Int) Int { apple(x) + berry(x) }

fn all(x Int) Int
  ensures result > 0 && apple(x) != berry(x) && cherry(x) != date(x)
{
  date(x) + cherry(x) + berry(x) + apple(x)
}

fn over(x Int) Int { all(x) + date(x) + berry(x) }

fn small(x Int, y Int) Int
  requires x > 0
  ensures result > x
  ensures result > y
{
  x + y
}

fn made(x Int, y Int) Small
  ensures result.a == x
{
  Small(x, y)
}

fn trims(s String, u String) String
  ensures len(result) <= len(s)
{
  trim(s)
}
`

// What export lean writes, and why it leaves a function out, is the same in
// every run, whatever order Go goes through a map in.
func TestExportSaysTheSameEveryRun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeGuardFile(t, dir, "many.wsk", manyReasons)
	paths := []string{filepath.Join(dir, "many.wsk")}
	roots := []string{"testdata", "examples"}
	if testing.Short() {
		roots = nil
	}
	for _, root := range roots {
		err := filepath.WalkDir(filepath.Join("..", "..", root), func(path string, _ fs.DirEntry, err error) error {
			if strings.HasSuffix(path, ".wsk") {
				paths = append(paths, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	runs := 20
	for _, path := range paths {
		var out bytes.Buffer
		runExport([]string{"lean", path}, io.Discard, &out)
		if strings.Contains(out.String(), "go mod tidy failed") {
			// A package is not on this machine, which the go command says in
			// an order of its own.
			continue
		}
		said := sameEachRun(t, path, runs, func(stdout, stderr io.Writer) int {
			return runExport([]string{"lean", path}, stdout, stderr)
		})
		if runs == 20 && strings.Count(said, "which cannot be exported") < 2 {
			t.Errorf("the program has too few reasons to tell:\n%s", said)
		}
		runs = 2
	}
}

// So is what check, verify and prove say of a program with several things
// wrong.
func TestTheChecksSayTheSameEveryRun(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	dir := t.TempDir()
	writeGuardFile(t, dir, "many.wsk", manyReasons)
	path := filepath.Join(dir, "many.wsk")
	for _, file := range []string{path, filepath.Join("..", "..", "testdata", "verifywatch", "evenodd.wsk")} {
		sameEachRun(t, "verify "+file, 2, func(stdout, stderr io.Writer) int {
			return runVerify(envOf(t), []string{file}, stdout, stderr)
		})
		sameEachRun(t, "check "+file, 2, func(stdout, stderr io.Writer) int {
			return runCheck(envOf(t), []string{"-no-lean", file}, stdout, stderr)
		})
	}
	withAI(t, func(context.Context, string) (string, error) {
		return "### proof small_ensures_1\nomega\n### proof small_ensures_2\nsimp\n### proof trims_ensures_1\nrfl", nil
	})
	prove := func(stdout, stderr io.Writer) int {
		return runProve(envOf(t), []string{path, "-tries", "2", "-no-try"}, stdout, stderr)
	}
	prove(io.Discard, io.Discard) // the first on a machine says that it built the library
	said := sameEachRun(t, "prove", 2, prove)
	if !strings.Contains(said, "Proof.lean:") {
		t.Errorf("Lean found nothing wrong:\n%s", said)
	}
}
