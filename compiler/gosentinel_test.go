package compiler_test

import (
	"path/filepath"
	"testing"
)

// tokenGo is a package of the user's module with sentinel errors, a struct, a
// method with a value receiver and one with a pointer receiver that only reads.
const tokenGo = `package token

import "errors"

type Token struct{ word string }

var (
	ErrEmpty   = errors.New("token is empty")
	ErrTooLong = errors.New("token is too long")
)

func NewToken(s string) (Token, error) {
	if len(s) == 0 {
		return Token{}, ErrEmpty
	}
	if len(s) > 8 {
		return Token{}, ErrTooLong
	}
	return Token{word: s}, nil
}

func (t Token) Word() string { return t.word }

func Short() *Token { return &Token{word: "hi"} }

func (t *Token) Len() int { return len(t.word) }
`

// A sentinel error of the user's module is a String, its message, at run time
// as in verify, so a pure fn compares the error of a Result with it; methods
// read completely are pure.
func TestASentinelOfTheUsersModuleIsItsMessage(t *testing.T) {
	offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":         "module example.com/app\n\ngo 1.27\n",
		"token/token.go": tokenGo,
		"main.wsk": `import go "example.com/app/token"

fn describe(s String) String {
  match token.newToken(s) {
    Ok(t) => "token " + t.word()
    Err(e) => if e == token.errEmpty { "empty" } else { "error: " + e }
  }
}

fn shortLen() Int { token.short().len() }

print(token.errTooLong)
print(describe("cat"))
print(describe(""))
print(describe("caterpillar"))
print(shortLen())
`,
	})
	out, err := buildAndRunFile(t, filepath.Join(dir, "main.wsk"))
	want := "token is too long\ntoken cat\nempty\nerror: token is too long\n2\n"
	if err != nil || out != want {
		t.Fatalf("got %q, %v\nwant %q", out, err, want)
	}
}

// A package variable that is assigned in the module is no sentinel: it keeps
// the type it had, and is not a String.
func TestAnAssignedErrorVariableIsNoSentinel(t *testing.T) {
	offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":         "module example.com/app\n\ngo 1.27\n",
		"token/token.go": "package token\n\nimport \"errors\"\n\nvar ErrEmpty = errors.New(\"token is empty\")\n\nfunc Reset() { ErrEmpty = errors.New(\"other\") }\n",
		"main.wsk":       "import go \"example.com/app/token\"\n\nfn empty() String { token.errEmpty }\nprint(empty())\n",
	})
	_, err := buildAndRunFile(t, filepath.Join(dir, "main.wsk"))
	if err == nil {
		t.Fatal("an assigned error variable should not be a String")
	}
}
