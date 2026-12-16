package goreader_test

import (
	"strings"
	"testing"
)

// What encoding/json does beyond Marshal, MarshalIndent, Unmarshal and Valid
// of the types the model reads is refused, with its reason (#121).
func TestWhatJSONDoesBeyondItsModelIsRefused(t *testing.T) {
	for _, c := range []struct{ name, src, reason string }{
		{"an interface", "func F(v any) bool {\n\t_, err := json.Marshal(v)\n\treturn err == nil\n}", "not read"},
		{"a Decoder", "func F(s string) bool {\n\t_ = json.NewDecoder(nil)\n\treturn true\n}", "a call of json.NewDecoder is not read: a Decoder is not modeled"},
		{"an Encoder", "func F(s string) bool {\n\t_ = json.NewEncoder(nil)\n\treturn true\n}", "a call of json.NewEncoder is not read: an Encoder is not modeled"},
		{"Compact", "func F(s string) bool {\n\treturn json.Compact(nil, []byte(s)) == nil\n}", "json.Compact writes to a bytes.Buffer, which is not modeled"},
		{"time.Time", "type S struct {\n\tAt time.Time `json:\"at\"`\n}\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(S{})\n\treturn err == nil\n}", "encoding/json of time.Time is not read: it is a type of time, outside the module"},
		{"json.Number", "type S struct {\n\tN json.Number `json:\"n\"`\n}\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(S{})\n\treturn err == nil\n}", "encoding/json of json.Number is not read"},
		{"RawMessage", "type S struct {\n\tR json.RawMessage `json:\"r\"`\n}\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(S{})\n\treturn err == nil\n}", "not read"},
		{"a float", "type S struct {\n\tX float64 `json:\"x\"`\n}\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(S{})\n\treturn err == nil\n}", "encoding/json of floating point is not read"},
		{"a map", "type S struct {\n\tM map[string]int `json:\"m\"`\n}\n\nfunc F(n int) bool {\n\t_, err := json.Marshal(S{})\n\treturn err == nil\n}", "encoding/json of a map is not read"},
	} {
		t.Run(c.name, func(t *testing.T) {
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
