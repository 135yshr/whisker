package goeffect

import (
	"go/types"
	"slices"
	"strings"
)

// contained is what is known of a package of the standard library that stays in
// the memory of the program (see Extent).
type contained struct {
	// only are the functions and variables that do, and nil stands for all but
	// those of not.
	only, not []string
	// types are the types whose methods do, all of them, and nil stands for
	// all but those of notTypes. A value of any other type is refused.
	types, notTypes []string
	// gives are the functions and methods that give, or put in an interface, a
	// part of a value whose type nothing names.
	gives []string
}

func (c *contained) knows(name string) bool {
	return c != nil && !slices.Contains(c.not, name) && (c.only == nil || slices.Contains(c.only, name))
}

func (c *contained) knowsType(name string) bool {
	return c != nil && !slices.Contains(c.notTypes, name) && (c.types == nil || slices.Contains(c.types, name))
}

// containedPackages are the packages of the standard library that code may use
// and stay in the memory of the program: no file, network, process,
// environment, standard stream, clock or random number is reached by what they
// list, whatever it is given, but through a method or a function it is given.
// What is not listed is refused. It differs from stdPackages in what it allows:
// what changes memory, keeps something for later or depends on what ran before.
//
// A function that gives a value of a type its package does not list here behind
// an interface is not to be listed: the type is what tells that a value is safe
// to call.
var containedPackages = map[string]*contained{
	"archive/zip":      {not: []string{"OpenReader"}, notTypes: []string{"ReadCloser"}},
	"bufio":            {},
	"bytes":            {},
	"cmp":              {},
	"compress/bzip2":   {},
	"compress/flate":   {},
	"compress/gzip":    {},
	"compress/lzw":     {},
	"compress/zlib":    {},
	"container/heap":   {},
	"container/list":   {},
	"container/ring":   {},
	"context":          {only: []string{"Background", "TODO", "WithCancel", "WithCancelCause", "WithValue", "WithoutCancel", "Cause", "Canceled", "DeadlineExceeded"}},
	"crypto/ed25519":   {only: []string{"NewKeyFromSeed", "Sign", "Verify", "VerifyWithOptions"}},
	"crypto/hmac":      {},
	"crypto/md5":       {},
	"crypto/sha1":      {},
	"crypto/sha256":    {},
	"crypto/sha3":      {},
	"crypto/sha512":    {},
	"crypto/subtle":    {},
	"embed":            {},
	"encoding":         {},
	"encoding/ascii85": {},
	"encoding/asn1":    {},
	"encoding/base32":  {},
	"encoding/base64":  {},
	"encoding/binary":  {},
	"encoding/csv":     {},
	"encoding/hex":     {},
	"encoding/json":    {},
	"encoding/pem":     {},
	"encoding/xml":     {},
	"errors":           {},
	// The others read standard input or write to standard output.
	"fmt": {not: []string{"Print", "Printf", "Println", "Scan", "Scanf", "Scanln"}},
	"database/sql": {only: []string{"ErrNoRows", "ErrTxDone", "ErrConnDone"}, types: []string{"NullBool", "NullByte", "NullFloat64",
		"NullInt16", "NullInt32", "NullInt64", "NullString", "NullTime", "Null", "RawBytes", "NamedArg", "Out"}},
	"database/sql/driver": {},
	"go/version":          {},
	"hash":                {},
	"hash/adler32":        {},
	"hash/crc32":          {},
	"hash/crc64":          {},
	"hash/fnv":            {},
	"html":                {},
	"html/template": {only: []string{"HTMLEscape", "HTMLEscapeString", "HTMLEscaper", "JSEscape", "JSEscapeString", "JSEscaper", "URLQueryEscaper"},
		types: []string{"CSS", "HTML", "HTMLAttr", "JS", "JSStr", "Srcset", "URL"}},
	"image":             {},
	"image/color":       {},
	"index/suffixarray": {},
	"io":                {},
	"io/fs":             {},
	"io/ioutil":         {only: []string{"Discard", "NopCloser", "ReadAll"}},
	"iter":              {},
	"maps":              {},
	"math":              {},
	"math/big":          {},
	"math/bits":         {},
	"math/cmplx":        {},
	// The functions of the packages themselves use a source that is seeded
	// anew each time the program starts.
	"math/rand":            {only: []string{"New", "NewSource", "NewZipf"}},
	"math/rand/v2":         {only: []string{"New", "NewPCG", "NewChaCha8", "NewZipf"}},
	"mime":                 {only: []string{"ErrInvalidMediaParameter", "FormatMediaType", "ParseMediaType", "BEncoding", "QEncoding"}},
	"mime/quotedprintable": {},
	"net": {only: []string{"CIDRMask", "IPv4", "IPv4Mask", "IPv4bcast", "IPv4allsys", "IPv4allrouter", "IPv4zero", "IPv6zero", "IPv6unspecified",
		"IPv6loopback", "IPv6interfacelocalallnodes", "IPv6linklocalallnodes", "IPv6linklocalallrouters",
		"JoinHostPort", "ParseCIDR", "ParseIP", "ParseMAC", "SplitHostPort"},
		types: []string{"AddrError", "HardwareAddr", "IP", "IPMask", "IPNet", "ParseError"}},
	"net/http":      {only: []string{"CanonicalHeaderKey", "DetectContentType", "ParseHTTPVersion", "StatusText"}, types: []string{"Header"}},
	"net/mail":      {},
	"net/netip":     {},
	"net/textproto": {only: []string{"CanonicalMIMEHeaderKey", "TrimBytes", "TrimString"}, types: []string{"MIMEHeader", "ProtocolError", "Error"}},
	"net/url":       {},
	// Args is a variable: a program of compare has no arguments, and one name.
	"os":            {only: []string{"Args", "ErrClosed", "ErrExist", "ErrInvalid", "ErrNotExist", "ErrPermission", "IsExist", "IsNotExist", "IsPathSeparator", "IsPermission"}, types: []string{}},
	"path":          {},
	"path/filepath": {not: []string{"Abs", "EvalSymlinks", "Glob", "Walk", "WalkDir"}},
	// Method and what else finds a method by its number or its name could call
	// one that nothing here sees, and what a function takes and gives names
	// types that nothing else does.
	"reflect": {not: []string{"NewAt", "Value.Method", "Value.MethodByName", "Value.Methods"}, notTypes: []string{"Method"},
		gives: []string{"Append", "AppendSlice", "Copy", "MakeFunc", "TypeAssert", "Value.Call", "Value.CallSlice", "Value.Interface", "Value.Send", "Value.Set",
			"Value.SetIterKey", "Value.SetIterValue", "Value.SetMapIndex", "Value.TrySend"}},
	"regexp":         {},
	"regexp/syntax":  {},
	"runtime":        {only: []string{"KeepAlive"}, types: []string{"TypeAssertionError", "PanicNilError"}},
	"slices":         {},
	"sort":           {},
	"strconv":        {},
	"strings":        {},
	"structs":        {},
	"sync":           {},
	"sync/atomic":    {},
	"text/tabwriter": {},
	// A program of compare has UTC for its own time zone, so that Local is
	// read from no file. What tells the time, or waits, is not here.
	"time": {only: []string{"Date", "FixedZone", "LoadLocationFromTZData", "Local", "Parse", "ParseDuration", "ParseInLocation", "UTC", "Unix", "UnixMicro", "UnixMilli"},
		types: []string{"Duration", "Location", "Month", "ParseError", "Time", "Weekday"}},
	"unicode":       {},
	"unicode/utf16": {},
	"unicode/utf8":  {},
	"unique":        {},
}

// asked are the methods that functions of the standard library may call of a
// value they are given in an interface, besides those of the interface itself.
var asked = []string{
	"AppendBinary", "AppendText", "As", "BlockSize", "Close", "Error", "Flush", "Format", "GoString", "Info", "Is", "IsZero", "Len", "Less",
	"Lock", "MarshalBinary", "MarshalJSON", "MarshalJSONTo", "MarshalText", "MarshalXML", "MarshalXMLAttr", "Mode", "Name", "Open", "Peek", "Pop", "Push",
	"Read", "ReadAt", "ReadByte", "ReadDir", "ReadFile", "ReadFrom", "ReadLink", "ReadRune", "Reset", "Scan", "Seek", "Size", "Stat", "String", "Sub", "Sum", "Swap",
	"Temporary", "Timeout", "Token", "Unlock", "UnmarshalBinary", "UnmarshalJSON", "UnmarshalJSONFrom", "UnmarshalText", "UnmarshalXML", "UnmarshalXMLAttr",
	"UnreadByte", "UnreadRune", "Unwrap", "Value", "Write", "WriteAt", "WriteByte", "WriteRune", "WriteString", "WriteTo",
	// Of a context.Context, and of the source of a rand.Rand.
	"Deadline", "Done", "Err", "AfterFunc", "Int63", "Uint64", "Seed", "Glob", "Lstat", "IsDir", "ModTime", "Sys", "Type",
}

// askedBy are those a package calls, where they are few, and asked otherwise.
func askedBy(path string) []string {
	if names := methodsUsedBy(path); names != nil && path != "fmt" {
		return names
	}
	switch path {
	case "cmp", "iter", "maps", "slices", "sync", "sync/atomic", "container/list", "container/ring", "unique", "strconv", "strings", "unicode/utf8":
		return []string{"Lock", "Unlock"}
	case "fmt":
		return []string{"Error", "Format", "GoString", "Read", "ReadRune", "Scan", "String", "Unwrap", "UnreadRune", "Write", "WriteString", "WriteByte", "WriteRune"}
	}
	return asked
}

// reflects are the methods of reflect.Type that lead to a method, or to a type
// that a function takes or gives, however they are called.
var reflects = []string{"Method", "MethodByName", "Methods", "In", "Ins", "Out", "Outs"}

// findsMethod reports whether fn, a method of an interface, is one of those: an
// interface of a module may have it as well as reflect.Type.
func findsMethod(fn *types.Func) bool {
	if !slices.Contains(reflects, fn.Name()) {
		return false
	}
	ofReflect := func(t types.Type) bool {
		found := false
		walkTypes(t, func(t types.Type) bool {
			n, ok := types.Unalias(t).(*types.Named)
			found = found || ok && pkgPath(n) == "reflect"
			return !found
		})
		return found
	}
	return ofReflect(fn.Signature().Results()) || ofReflect(fn.Signature().Params())
}

// containedFunc reports whether fn, a function of the standard library or a
// method of one of its types, stays in the memory of the program.
func containedFunc(fn *types.Func) bool {
	c := containedPackages[fn.Pkg().Path()]
	name, _ := stdName(fn)
	typ, _, isMethod := strings.Cut(name, ".")
	switch recv := fn.Signature().Recv(); {
	case recv == nil:
		return c.knows(name)
	case types.IsInterface(recv.Type()):
		// What it is called on was made by something that is known.
		return !findsMethod(fn)
	default:
		return isMethod && c.knowsType(typ) && !slices.Contains(c.not, name)
	}
}

// containedType reports whether a value of the type n of the standard library
// may be used: an interface says nothing of what is in it, which was made
// somewhere.
func containedType(n *types.Named) bool {
	return n.Obj().Pkg() == nil || types.IsInterface(n) || containedPackages[pkgPath(n)].knowsType(n.Obj().Name())
}
