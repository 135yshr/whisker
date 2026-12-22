package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// exportGo writes src to dir/name and runs export go on it, with the flags
// given after the file.
func exportGo(t *testing.T, name, src string, flags ...string) (stdout, stderr string, code int) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	code = runExport(append([]string{"go", path}, flags...), &out, &errBuf)
	return out.String(), errBuf.String(), code
}

// readGo reads the one Go file export go wrote into dir.
func readGo(t *testing.T, dir string) (name, src string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("want one Go file in %s, got %v (%v)", dir, matches, err)
	}
	data, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Base(matches[0]), string(data)
}

const addWsk = "fn add(a Int, b Int) Int { a + b }\n"

func TestExportGoNamesThePackageAfterTheFile(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "rules")
	_, errs, code := exportGo(t, "order-rules.wsk", addWsk, "-o", dir)
	if code != 0 {
		t.Fatalf("code %d:\n%s", code, errs)
	}
	name, src := readGo(t, dir)
	if name != "orderrules.go" || !strings.Contains(src, "\npackage orderrules\n") || !strings.Contains(src, "func Add(a int64, b int64) int64") {
		t.Errorf("%s:\n%s", name, src)
	}
}

func TestExportGoPackageFlagNamesThePackage(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "out")
	_, errs, code := exportGo(t, "order-rules.wsk", addWsk, "-o", dir, "-package", "rules")
	if code != 0 {
		t.Fatalf("code %d:\n%s", code, errs)
	}
	if name, src := readGo(t, dir); name != "rules.go" || !strings.Contains(src, "\npackage rules\n") {
		t.Errorf("%s:\n%s", name, src)
	}
}

func TestExportGoRefusesAPackageNameGoCannotUse(t *testing.T) {
	t.Parallel()
	// rules_test.go is a test file and rules_windows.go is built only on
	// Windows, and go build leaves out _rules.go: the package is written to a
	// file named after it, which would not be built as the package.
	for _, name := range []string{"main", "init", "type", "9lives", "two words", "Ünï-côdé",
		"rules_test", "rules_windows", "rules_amd64", "rules_linux_arm64", "rules_wasm_test", "_rules"} {
		_, errs, code := exportGo(t, "rules.wsk", addWsk, "-o", t.TempDir(), "-package", name)
		if code == 0 || !strings.Contains(errs, "error:") {
			t.Errorf("-package %q: code %d:\n%s", name, code, errs)
		}
	}
	_, errs, code := exportGo(t, "123.wsk", addWsk, "-o", t.TempDir())
	if code == 0 || !strings.Contains(errs, "-package") {
		t.Errorf("a file whose name makes no Go name should be told to use -package; code %d:\n%s", code, errs)
	}
}

// Go builds a package called init, but cannot import it unless it is renamed
// there ("cannot import package as init - init must be a func"), so the name
// is refused, given with -package or made from the file's name.
func TestExportGoRefusesAPackageCalledInit(t *testing.T) {
	t.Parallel()
	_, errs, code := exportGo(t, "rules.wsk", addWsk, "-o", t.TempDir(), "-package", "init")
	if code == 0 || !strings.Contains(errs, `Cannot name the package "init"`) || !strings.Contains(errs, "init must be a func") {
		t.Errorf("-package init: code %d:\n%s", code, errs)
	}
	_, errs, code = exportGo(t, "init.wsk", addWsk, "-o", t.TempDir())
	if code == 0 || !strings.Contains(errs, "-package") || !strings.Contains(errs, "init must be a func") {
		t.Errorf("init.wsk: code %d:\n%s", code, errs)
	}
}

func TestExportGoTakesAPackageNameWithAnUnderscore(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"order_rules", "linux", "rules_v2"} {
		dir := t.TempDir()
		_, errs, code := exportGo(t, "rules.wsk", addWsk, "-o", dir, "-package", name)
		if code != 0 {
			t.Errorf("-package %q: code %d:\n%s", name, code, errs)
		}
	}
}

func TestExportGoRefusesABindingWithSideEffects(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "rules")
	src := addWsk + "\neffect fn loud(n Int) Int {\n  print(n)\n  n\n}\n\nbase := loud(3)\n"
	_, errs, code := exportGo(t, "rules.wsk", src, "-o", dir)
	if code == 0 || !strings.Contains(errs, "base") || !strings.Contains(errs, "loud") {
		t.Errorf("code %d:\n%s", code, errs)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Errorf("nothing should be written when the package cannot be")
	}
}

// A Go call made by a binding runs as the package is loaded, as any effect
// does: a method of a Go value, called or piped into, and a function of a Go
// package are refused, while a function that only calls one is kept.
func TestExportGoRefusesABindingThatCallsGo(t *testing.T) {
	t.Parallel()
	for _, binding := range []string{
		`written := os.stdout.writeString("loaded")`,
		`written := "loaded" |> os.stdout.writeString`,
		`home := os.getenv("HOME")`,
	} {
		dir := filepath.Join(t.TempDir(), "rules")
		src := "import go \"os\"\n\n" + addWsk + "\n" + binding + "\n"
		_, errs, code := exportGo(t, "rules.wsk", src, "-o", dir)
		name, _, _ := strings.Cut(binding, " :=")
		if code == 0 || !strings.Contains(errs, "Cannot export the binding "+name) || !strings.Contains(errs, "os.") {
			t.Errorf("%s: code %d:\n%s", binding, code, errs)
		}
		if _, err := os.Stat(dir); err == nil {
			t.Errorf("%s: nothing should be written when the package cannot be", binding)
		}
	}
	dir := t.TempDir()
	src := "import go \"os\"\n\n" + addWsk + "\neffect fn greet() {\n  _ := os.stdout.writeString(\"hello\")\n}\n"
	if _, errs, code := exportGo(t, "rules.wsk", src, "-o", dir); code != 0 || !strings.Contains(errs, "skipped: greet (") {
		t.Errorf("a function that calls a Go method is skipped, not refused; code %d:\n%s", code, errs)
	}
}

// noteWsk is a function that calls a method of a Go value, which cannot be
// shown to have no side effects, and a binding that calls it.
const noteWsk = `import go "os"

fn note(s String) Int {
  _ := os.stdout.writeString(s)
  1
}

loaded := note("loaded\n")

fn add(a Int) Int { a + loaded }
`

// export go checks the file as whisker check does, strictly: a function that
// calls a method of a Go value is not pure unless declared effect fn, so it is
// neither exported as pure nor run as the package is loaded.
func TestExportGoRefusesAnUnmarkedFunctionThatCallsAGoMethod(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "rules")
	_, errs, code := exportGo(t, "rules.wsk", noteWsk, "-o", dir)
	if code == 0 || !strings.Contains(errs, "function note is pure") || !strings.Contains(errs, "declare it as effect fn") {
		t.Errorf("code %d:\n%s", code, errs)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Errorf("nothing should be written when the file does not check")
	}
}

// Declared effect fn, the function is skipped, and the package written.
func TestExportGoSkipsAnEffectFunctionThatCallsAGoMethod(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := strings.Replace(noteWsk, "fn note(", "effect fn note(", 1)
	src = strings.Replace(src, "loaded := note(\"loaded\\n\")\n", "loaded := 1\n", 1)
	_, errs, code := exportGo(t, "rules.wsk", src, "-o", dir)
	if code != 0 || !strings.Contains(errs, "skipped: note (has side effects") {
		t.Fatalf("code %d:\n%s", code, errs)
	}
	if _, out := readGo(t, dir); strings.Contains(out, "func Note(") || !strings.Contains(out, "func Add(") {
		t.Errorf("note should be skipped and add exported:\n%s", out)
	}
}

// A binding that calls such an effect fn is refused, naming the binding.
func TestExportGoRefusesABindingThatCallsAnEffectFunctionThatCallsGo(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "rules")
	src := strings.Replace(noteWsk, "fn note(", "effect fn note(", 1)
	_, errs, code := exportGo(t, "rules.wsk", src, "-o", dir)
	if code == 0 || !strings.Contains(errs, "Cannot export the binding loaded") || !strings.Contains(errs, "note") {
		t.Errorf("code %d:\n%s", code, errs)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Errorf("nothing should be written when the package cannot be")
	}
}

// The help says purity is checked strictly while contracts are left to whisker
// check, and that a function that cannot be shown pure has to be declared
// effect fn.
func TestExportGoHelpSaysTheFileIsCheckedStrictly(t *testing.T) {
	t.Parallel()
	help := strings.Join(strings.Fields(helpText(t, "export")), " ")
	for _, want := range []string{"purity checked strictly", "run whisker check to verify its contracts", "until it is declared effect fn, and is then skipped"} {
		if !strings.Contains(help, want) {
			t.Errorf("whisker help lacks %q:\n%s", want, help)
		}
	}
}

// errors.As panics given a pointer to a string or a record, so the help says
// that an Err is recovered as an *Error[E], whose Value is the E, and as the E
// itself only when E is a sum type, as the spec does.
func TestExportGoHelpSaysHowAnErrIsRecovered(t *testing.T) {
	t.Parallel()
	help := strings.Join(strings.Fields(helpText(t, "export")), " ")
	if strings.Contains(help, "errors.As gives the E back") {
		t.Errorf("errors.As cannot give back any E:\n%s", help)
	}
	for _, want := range []string{"*Error[E]", "Value", "sum type"} {
		if !strings.Contains(help, want) {
			t.Errorf("whisker help lacks %q:\n%s", want, help)
		}
	}
}

func TestExportGoNeedsADirectory(t *testing.T) {
	t.Parallel()
	_, errs, code := exportGo(t, "rules.wsk", addWsk)
	if code == 0 || !strings.Contains(errs, "-o") {
		t.Errorf("code %d:\n%s", code, errs)
	}
}

func TestExportGoSaysAnEffectFunctionIsNotExported(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_, errs, code := exportGo(t, "rules.wsk", addWsk+"\neffect fn shout(s String) {\n  print(s)\n}\n", "-o", dir)
	if code != 0 || !strings.Contains(errs, "skipped: shout (") {
		t.Fatalf("code %d:\n%s", code, errs)
	}
	if _, src := readGo(t, dir); strings.Contains(src, "func Shout(") {
		t.Errorf("shout should not be exported:\n%s", src)
	}
}

func TestExportGoSaysAGenericFunctionIsNotExported(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := "fn pick[T](cond Bool, a T, b T) T { if cond { a } else { b } }\n\nfn clamp(n Int) Int { pick(n > 100, 100, n) }\n"
	_, errs, code := exportGo(t, "rules.wsk", src, "-o", dir)
	if code != 0 || !strings.Contains(errs, "skipped: pick (is generic") {
		t.Fatalf("a generic function should be reported as skipped, and not fail the command; code %d:\n%s", code, errs)
	}
	if _, src := readGo(t, dir); strings.Contains(src, "func Pick") || !strings.Contains(src, "func Clamp(n int64) int64") {
		t.Errorf("pick should not be exported, and clamp should:\n%s", src)
	}
}

func TestExportGoSaysWhatOfTheTopLevelIsLeftOut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := addWsk + "\nlimit := 8\n\nprint(add(1, limit))\n\nfn exampleAdd() {\n  print(add(1, 2))\n  // Output: 3\n}\n"
	_, errs, code := exportGo(t, "rules.wsk", src, "-o", dir)
	if code != 0 || !strings.Contains(errs, "skipped: the statement at line 5 (") || !strings.Contains(errs, "skipped: exampleAdd (is a test") {
		t.Fatalf("the print and the example should be reported as skipped; code %d:\n%s", code, errs)
	}
	if strings.Contains(errs, "limit") {
		t.Errorf("a pure binding is kept, not skipped:\n%s", errs)
	}
	_, out := readGo(t, dir)
	_, init, _ := strings.Cut(out, "func init()")
	init, _, _ = strings.Cut(init, "\n}\n")
	if strings.Contains(init, "rt.Print") || !strings.Contains(init, "limit = ") || strings.Contains(out, "func ExampleAdd(") {
		t.Errorf("the binding should run as the package is loaded, and the print and the example be left out:\n%s", out)
	}
}

func TestExportGoFailsOnATypeGoCannotBeHanded(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "rules")
	_, errs, code := exportGo(t, "rules.wsk", addWsk+"\nfn apply(f fn(Int) Int, x Int) Int { f(x) }\n", "-o", dir)
	if code == 0 || !strings.Contains(errs, "apply") || !strings.Contains(errs, "fn(Int) Int") {
		t.Errorf("code %d:\n%s", code, errs)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Errorf("nothing should be written when the package cannot be")
	}
}

func TestExportGoReportsAFileThatDoesNotCheck(t *testing.T) {
	t.Parallel()
	_, errs, code := exportGo(t, "rules.wsk", "fn add(a Int, b Int) Int { a + \"b\" }\n", "-o", t.TempDir())
	if code == 0 || errs == "" {
		t.Errorf("code %d:\n%s", code, errs)
	}
}
