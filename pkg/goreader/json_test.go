package goreader_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/goreader"
)

// What encoding/json does beyond Marshal, MarshalIndent, Unmarshal and Valid
// of the types the model reads is refused, with its reason (#121).
func TestWhatJSONDoesBeyondItsModelIsRefused(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	for _, c := range []struct{ name, src, reason string }{
		{"an interface", "func F(v any) bool {\n\t_, err := json.Marshal(v)\n\treturn err == nil\n}", "not read"},
		{"a Decoder", "func F(s string) bool {\n\t_ = json.NewDecoder(nil)\n\treturn true\n}", "a call of json.NewDecoder is not read: a Decoder is not modeled"},
		{"an Encoder", "func F(s string) bool {\n\t_ = json.NewEncoder(nil)\n\treturn true\n}", "a call of json.NewEncoder is not read: an Encoder is not modeled"},
		{"Compact", "func F(s string) bool {\n\treturn json.Compact(nil, []byte(s)) == nil\n}", "json.Compact writes to a bytes.Buffer, which is not modeled"},
		{"time.Time", "type S struct {\n\tAt time.Time `json:\"at\"`\n}\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(S{})\n\treturn err == nil\n}", "encoding/json of time.Time is not read: it is a type of time, outside the module"},
		{"json.Number", "type S struct {\n\tN json.Number `json:\"n\"`\n}\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(S{})\n\treturn err == nil\n}", "encoding/json of json.Number is not read"},
		{"RawMessage", "type S struct {\n\tR json.RawMessage `json:\"r\"`\n}\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(S{})\n\treturn err == nil\n}", "not read"},
		{"a float", "type S struct {\n\tX float64 `json:\"x\"`\n}\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(S{})\n\treturn err == nil\n}", "encoding/json of floating point is not read"},
		{"an array of slices", "type S struct {\n\tA [2][]int `json:\"a\"`\n}\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(S{})\n\treturn err == nil\n}", "encoding/json of an array of slices or of arrays is not read"},
		{"a slice of arrays", "type S struct {\n\tA [][2]int `json:\"a\"`\n}\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(S{})\n\treturn err == nil\n}", "encoding/json of a slice of slices or of arrays is not read"},
		{"a map of slices", "type S struct {\n\tM map[string][]int `json:\"m\"`\n}\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(S{})\n\treturn err == nil\n}", "a map of slices is not read"},
		{"a method of an int", "type Code int\n\nfunc (c Code) MarshalText() ([]byte, error) { return []byte(\"ok\"), nil }\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(Code(n))\n\treturn err == nil\n}", "lib.Code.MarshalText is a method of a type that is not a struct, which is not read"},
		{"packed arguments", "type S struct{ A int }\n\nfunc args() ([]byte, *S) { return nil, &S{} }\n\nfunc F(n int) bool {\n\terr := json.Unmarshal(args())\n\treturn err == nil\n}", "json.Unmarshal is read only with its two arguments written out"},
		{"two errors compared", "func F(s string) bool {\n\tvar x, y int\n\te1 := json.Unmarshal([]byte(s), &x)\n\te2 := json.Unmarshal([]byte(s), &y)\n\treturn e1 == e2\n}", "comparing two errors is read only where one is nil or a sentinel error of the module"},
		{"an error switched on", "func F(s string) bool {\n\tvar x, y int\n\te1 := json.Unmarshal([]byte(s), &x)\n\te2 := json.Unmarshal([]byte(s), &y)\n\tswitch e1 {\n\tcase e2:\n\t\treturn true\n\t}\n\treturn false\n}", "comparing two errors is read only where one is nil or a sentinel error of the module"},
		{"the receiver passed on", "type J struct{ N int }\n\nfunc set(j *J) error { return nil }\n\nfunc (j *J) UnmarshalJSON(b []byte) error { return set(j) }\n\nfunc F(s string) bool {\n\tvar j J\n\terr := json.Unmarshal([]byte(s), &j)\n\treturn err == nil\n}", "the receiver of lib.J.UnmarshalJSON is used but as *j or j.F, which is not read"},
		{"the receiver copied", "type J struct{ N int }\n\nfunc (j *J) UnmarshalJSON(b []byte) error {\n\tk := j\n\tk.N = 1\n\treturn nil\n}\n\nfunc F(s string) bool {\n\tvar j J\n\terr := json.Unmarshal([]byte(s), &j)\n\treturn err == nil\n}", "is used but as *j or j.F"},
		{"a method of the receiver called", "type J struct{ N int }\n\nfunc (j *J) set() {}\n\nfunc (j *J) UnmarshalJSON(b []byte) error {\n\tj.set()\n\treturn nil\n}\n\nfunc F(s string) bool {\n\tvar j J\n\terr := json.Unmarshal([]byte(s), &j)\n\treturn err == nil\n}", "is used but as *j or j.F"},
		{"a value receiver", "type J struct{ N int }\n\nfunc (j J) UnmarshalJSON(b []byte) error { return nil }\n\nfunc F(s string) bool {\n\tvar j J\n\terr := json.Unmarshal([]byte(s), &j)\n\treturn err == nil\n}", "lib.J.UnmarshalJSON has a value receiver, which is not read"},
		{"a write through a pointer the receiver holds", "type In struct{ X int }\n\ntype J struct{ P *In }\n\nfunc (j *J) UnmarshalJSON(b []byte) error {\n\tj.P.X = 1\n\treturn nil\n}\n\nfunc F(s string) bool {\n\tvar j J\n\terr := json.Unmarshal([]byte(s), &j)\n\treturn err == nil\n}", "writing through a pointer is not read, but through the receiver of lib.J.UnmarshalJSON"},
		{"a loop", "type J struct{ N int }\n\nfunc (j *J) UnmarshalJSON(b []byte) error {\n\tfor i := range 3 {\n\t\tj.N += i\n\t}\n\treturn nil\n}\n\nfunc F(s string) bool {\n\tvar j J\n\terr := json.Unmarshal([]byte(s), &j)\n\treturn err == nil\n}", "which encoding/json calls, is read only when it has no loop"},
		{"UnmarshalText of an int", "type J int\n\nfunc (j *J) UnmarshalText(b []byte) error { return nil }\n\nfunc F(s string) bool {\n\tvar j J\n\terr := json.Unmarshal([]byte(s), &j)\n\treturn err == nil\n}", "lib.J.UnmarshalText is a method of a type that is not a struct, which is not read"},
		{"the address of a field given back", "type In struct{ X int }\n\nfunc (i *In) Self() *In { return i }\n\ntype J struct {\n\tF In\n\tP *In\n}\n\nfunc (j *J) UnmarshalJSON(b []byte) error {\n\tj.P = j.F.Self()\n\tj.F.X = 5\n\treturn nil\n}\n\nfunc F(s string) bool {\n\tvar j J\n\terr := json.Unmarshal([]byte(s), &j)\n\treturn err == nil\n}", "a call of lib.In.Self, whose receiver is a pointer, on a variable or a field is not read when it gives a pointer"},
		{"two fields written at once", "type J struct{ A, B int }\n\nfunc (j *J) UnmarshalJSON(b []byte) error {\n\tj.A, j.B = 1, 2\n\treturn nil\n}\n\nfunc F(s string) bool {\n\tvar j J\n\terr := json.Unmarshal([]byte(s), &j)\n\treturn err == nil\n}", "an assignment of several values that writes through the receiver is not read"},
		{"into a slice written out", "func F(s string) bool {\n\tx := []int{}\n\terr := json.Unmarshal([]byte(s), &x)\n\treturn err == nil\n}", "is read only when x is declared with no value"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"lib/lib.go": "package lib\n\nimport (\n\t\"encoding/json\"\n\t\"time\"\n)\n\nvar _ time.Duration\n\n" + c.src}
			_, rej := newReader(t, files).Read(libPath, "F")
			if rej == nil {
				t.Fatal("should be refused")
			}
			if !strings.Contains(rej.Error(), c.reason) {
				t.Errorf("got %q, want it to say %q", rej.Error(), c.reason)
			}
		})
	}
}

// A method called outside encoding/json does not write through its
// receiver: UnmarshalJSON called so is refused where it writes.
func TestUnmarshalJSONCalledByTheModuleIsReadAsAnyMethod(t *testing.T) {
	t.Parallel()
	r := lib(t, "type J struct{ N int }\n\nfunc (j *J) UnmarshalJSON(b []byte) error {\n\tj.N++\n\treturn nil\n}\n\nfunc F(s string) int {\n\tj := &J{}\n\t_ = j.UnmarshalJSON([]byte(s))\n\treturn j.N\n}\n")
	_, rej := r.Read(libPath, "F")
	if rej == nil || !strings.Contains(rej.Error(), "an assignment to anything but a variable is not read") {
		t.Errorf("got %v", rej)
	}
}

// An error is compared with a sentinel switched on, as with one in a case.
func TestAnErrorIsComparedWithASentinelSwitchedOn(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	r := lib(t, "import (\n\t\"encoding/json\"\n\t\"errors\"\n)\n\nvar ErrX = errors.New(\"x\")\n\nfunc F(s string) bool {\n\tvar x int\n\te := json.Unmarshal([]byte(s), &x)\n\tswitch ErrX {\n\tcase e:\n\t\treturn true\n\t}\n\treturn false\n}\n")
	if _, rej := r.Read(libPath, "F"); rej != nil {
		t.Error(rej)
	}
}

// A fresh variable of a struct is decoded into however it is declared, and
// two types of one name in two packages are two plans.
func TestJSONIsReadOfAFreshStructAndOfTypesByTheirPackage(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"a/model/model.go": "package model\n\ntype N int8\n",
		"b/model/model.go": "package model\n\ntype N uint8\n",
		"lib/lib.go": "package lib\n\nimport (\n\t\"encoding/json\"\n\n\ta \"" + module + "/a/model\"\n\tb \"" + module + "/b/model\"\n)\n\n" +
			"type S struct{ A int }\n\nfunc F(s string) int {\n\tvar x = S{}\n\tif err := json.Unmarshal([]byte(s), &x); err != nil {\n\t\treturn 0\n\t}\n\treturn x.A\n}\n\n" +
			"func G() string {\n\tx, _ := json.Marshal(a.N(-1))\n\ty, _ := json.Marshal(b.N(255))\n\treturn string(x) + string(y)\n}\n",
	}
	r := newReader(t, files)
	if _, rej := r.Read(libPath, "F"); rej != nil {
		t.Errorf("F: %v", rej)
	}
	g, rej := r.Read(libPath, "G")
	if rej != nil {
		t.Fatalf("G: %v", rej)
	}
	keys := map[string]bool{}
	for _, st := range g.Body {
		if as, ok := st.(*goreader.Assign); ok {
			if c, ok := as.Values[0].(*goreader.Call); ok && c.Func.Pkg == "encoding/json" {
				keys[c.Func.Name] = true
			}
		}
	}
	if len(keys) != 2 {
		t.Errorf("G calls %v, want two encoders", keys)
	}
}

// What encoding/json does with the tag option string on a string changed in
// Go 1.27.1: it is read only when the Go that builds the module is a Go 1.27
// of a known patch.
func TestTheTagOptionStringOnAStringNeedsTheGoVersion(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	src := "package lib\n\nimport \"encoding/json\"\n\ntype Q struct {\n\tS string `json:\"s,string\"`\n}\n\nfunc F(s string) (Q, error) {\n\tvar q Q\n\terr := json.Unmarshal([]byte(s), &q)\n\treturn q, err\n}\n"
	for _, v := range []string{"go1.27.0", "go1.27.4"} {
		if _, rej := newReaderAt(t, map[string]string{"lib/lib.go": src}, "amd64", v).Read(libPath, "F"); rej != nil {
			t.Errorf("%s: %v", v, rej)
		}
	}
	for _, v := range []string{"", "go1.28.0"} {
		_, rej := newReaderAt(t, map[string]string{"lib/lib.go": src}, "amd64", v).Read(libPath, "F")
		if rej == nil || !strings.Contains(rej.Error(), "changed in Go 1.27.1") {
			t.Errorf("%q: got %v", v, rej)
		}
	}
}

// With the experiment jsonv2 turned off, encoding/json is the one of Go 1.24,
// which is not modeled: no call of it is read. Turned back on, or with other
// experiments, it is.
func TestEncodingJSONIsNotReadWithoutJSONv2(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	src := "package lib\n\nimport \"encoding/json\"\n\ntype Q struct {\n\tS string\n}\n\nfunc F(s string) (Q, error) {\n\tvar q Q\n\terr := json.Unmarshal([]byte(s), &q)\n\treturn q, err\n}\n\nfunc G(q Q) (string, error) {\n\tb, err := json.Marshal(q)\n\treturn string(b), err\n}\n"
	for _, x := range []string{"", "jsonv2", "nojsonv2,jsonv2", "none,jsonv2", "greenteagc"} {
		for _, name := range []string{"F", "G"} {
			t.Run(x+" "+name, func(t *testing.T) {
				t.Parallel()
				if _, rej := newReaderEnv(t, map[string]string{"lib/lib.go": src}, "amd64", "go1.27.4", x).Read(libPath, name); rej != nil {
					t.Errorf("%q %s: %v", x, name, rej)
				}
			})
		}
	}
	for _, x := range []string{"nojsonv2", "none", "jsonv2,nojsonv2", "greenteagc,none"} {
		for _, name := range []string{"F", "G"} {
			t.Run(x+" "+name, func(t *testing.T) {
				t.Parallel()
				_, rej := newReaderEnv(t, map[string]string{"lib/lib.go": src}, "amd64", "go1.27.4", x).Read(libPath, name)
				if rej == nil || !strings.Contains(rej.Error(), "GOEXPERIMENT="+x) {
					t.Errorf("%q %s: got %v", x, name, rej)
				}
			})
		}
	}
}
