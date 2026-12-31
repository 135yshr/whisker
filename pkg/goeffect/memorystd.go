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
	// those of not; and the methods ("Type.Method") that do of a type that
	// is not of types.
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
// and stay in the memory of the program: no file, network, process or standard
// input is reached by what they list, whatever it is given, but through a method
// or a function it is given. What of it reads the clock or a random number is in
// varying, and what writes to a standard stream in printing. What reads the
// environment reads what compare gives the program.
// What is not listed is refused. It differs from stdPackages in what it allows:
// what changes memory, keeps something for later or depends on what ran before.
//
// A function that gives a value of a type its package does not list here behind
// an interface is not to be listed: the type is what tells that a value is safe
// to call. No more is a type of which one method is not known, since it may be
// called through an interface, unless every such call is refused (see barred).
//
// Each package of the standard library was gone over, and those with nothing
// listed are not here: those that are for what they reach outside (net/smtp,
// os/user, plugin, …), flag, which may end the program, and expvar, crypto/hpke
// and testing/quick.
var containedPackages = map[string]*contained{
	// FileInfoHeader looks up the names of users.
	"archive/tar":    {not: []string{"FileInfoHeader"}},
	"archive/zip":    {not: []string{"OpenReader"}, notTypes: []string{"ReadCloser"}},
	"bufio":          {},
	"bytes":          {},
	"cmp":            {},
	"compress/bzip2": {},
	"compress/flate": {},
	"compress/gzip":  {},
	"compress/lzw":   {},
	"compress/zlib":  {},
	"container/heap": {},
	"container/list": {},
	"container/ring": {},
	"context":        {only: []string{"AfterFunc", "Background", "TODO", "WithCancel", "WithCancelCause", "WithValue", "WithoutCancel", "Cause", "Canceled", "DeadlineExceeded"}},
	"crypto":         {only: []string{"RegisterHash"}, types: []string{"Hash"}},
	"crypto/aes":     {},
	"crypto/cipher":  {not: []string{"NewGCMWithRandomNonce"}},
	"crypto/des":     {},
	"crypto/dsa":     {only: []string{"Verify", "ErrInvalidPublicKey"}},
	"crypto/ecdsa":   {only: []string{"ParseRawPrivateKey", "ParseUncompressedPublicKey", "Verify", "VerifyASN1", "PrivateKey.Bytes", "PrivateKey.ECDH", "PrivateKey.Equal", "PrivateKey.Public"}, types: []string{"PublicKey"}},
	// What GenerateKey of a Curve gives is refused (see barred).
	"crypto/ecdh":     {},
	"crypto/ed25519":  {only: []string{"NewKeyFromSeed", "Sign", "Verify", "VerifyWithOptions"}},
	"crypto/elliptic": {not: []string{"GenerateKey"}},
	"crypto/fips140":  {},
	"crypto/hkdf":     {},
	"crypto/hmac":     {},
	"crypto/md5":      {},
	"crypto/mldsa":    {only: []string{"MLDSA44", "MLDSA65", "MLDSA87", "NewPrivateKey", "NewPublicKey", "Verify", "PrivateKey.Bytes", "PrivateKey.Equal", "PrivateKey.Public", "PrivateKey.PublicKey", "PrivateKey.SignDeterministic"}, types: []string{"Options", "Parameters", "PublicKey"}},
	"crypto/mlkem": {only: []string{"NewDecapsulationKey1024", "NewDecapsulationKey768", "NewEncapsulationKey1024", "NewEncapsulationKey768",
		"DecapsulationKey1024.Bytes", "DecapsulationKey1024.Decapsulate", "DecapsulationKey1024.EncapsulationKey", "DecapsulationKey768.Bytes", "DecapsulationKey768.Decapsulate", "DecapsulationKey768.EncapsulationKey",
		"EncapsulationKey1024.Bytes", "EncapsulationKey768.Bytes"}, types: []string{}},
	"crypto/pbkdf2": {},
	"crypto/rand":   {only: []string{"Int", "Prime", "Read", "Reader", "Text"}},
	"crypto/rc4":    {},
	// Those of its functions that are listed and take a source of random numbers
	// leave it.
	"crypto/rsa": {only: []string{"DecryptOAEP", "DecryptPKCS1v15", "ErrDecryption", "ErrMessageTooLong", "ErrVerification", "SignPKCS1v15", "VerifyPKCS1v15", "VerifyPSS",
		"PrivateKey.Equal", "PrivateKey.Precompute", "PrivateKey.Public", "PrivateKey.Validate"}, types: []string{"OAEPOptions", "PKCS1v15DecryptOptions", "PSSOptions", "PublicKey"}},
	"crypto/sha1":   {},
	"crypto/sha256": {},
	"crypto/sha3":   {},
	"crypto/sha512": {},
	"crypto/subtle": {},
	// Certificate.Verify reads the certificates of the machine, and the clock.
	"crypto/x509": {only: []string{"DecryptPEMBlock", "IsEncryptedPEMBlock", "MarshalECPrivateKey", "MarshalPKCS1PrivateKey", "MarshalPKCS1PublicKey", "MarshalPKCS8PrivateKey", "MarshalPKIXPublicKey",
		"NewCertPool", "OIDFromASN1OID", "OIDFromInts", "ParseCRL", "ParseCertificate", "ParseCertificateRequest", "ParseCertificates", "ParseDERCRL", "ParseECPrivateKey", "ParseOID", "ParsePKCS1PrivateKey",
		"ParsePKCS1PublicKey", "ParsePKIXPublicKey", "ParseRevocationList", "ErrUnsupportedAlgorithm", "IncorrectPasswordError",
		"Certificate.CheckCRLSignature", "Certificate.CheckSignature", "Certificate.CheckSignatureFrom", "Certificate.Equal", "Certificate.VerifyHostname"},
		types: []string{"CertPool", "CertificateInvalidError", "CertificateRequest", "ConstraintViolationError", "ExtKeyUsage", "HostnameError", "InsecureAlgorithmError", "InvalidReason", "KeyUsage", "OID", "PEMCipher",
			"PolicyMapping", "PublicKeyAlgorithm", "RevocationList", "RevocationListEntry", "SignatureAlgorithm", "SystemRootsError", "UnhandledCriticalExtension", "UnknownAuthorityError", "VerifyOptions"}},
	"crypto/x509/pkix":       {},
	"debug/buildinfo":        {only: []string{"Read"}},
	"debug/dwarf":            {},
	"debug/elf":              {not: []string{"Open"}},
	"debug/gosym":            {},
	"debug/macho":            {not: []string{"Open", "OpenFat"}},
	"debug/pe":               {not: []string{"Open"}},
	"debug/plan9obj":         {not: []string{"Open"}},
	"embed":                  {},
	"encoding":               {},
	"encoding/ascii85":       {},
	"encoding/asn1":          {},
	"encoding/base32":        {},
	"encoding/base64":        {},
	"encoding/binary":        {},
	"encoding/csv":           {},
	"encoding/gob":           {},
	"encoding/hex":           {},
	"encoding/json":          {},
	"encoding/json/jsontext": {},
	"encoding/json/v2":       {},
	"encoding/pem":           {},
	"encoding/xml":           {},
	"errors":                 {},
	// The others read standard input.
	"fmt": {not: []string{"Scan", "Scanf", "Scanln"}},
	"database/sql": {only: []string{"ConvertAssign", "ErrNoRows", "ErrTxDone", "ErrConnDone", "Named"}, types: []string{"IsolationLevel", "TxOptions", "NullBool", "NullByte", "NullFloat64",
		"NullInt16", "NullInt32", "NullInt64", "NullString", "NullTime", "Null", "RawBytes", "NamedArg", "Out"}},
	"database/sql/driver": {},
	"go/ast":              {},
	"go/build/constraint": {},
	"go/constant":         {},
	"go/doc":              {},
	"go/doc/comment":      {},
	"go/format":           {},
	// The others read the file named when they are given no source.
	"go/parser":    {only: []string{"ParseExpr"}},
	"go/printer":   {},
	"go/scanner":   {},
	"go/token":     {},
	"go/types":     {},
	"go/version":   {},
	"hash":         {},
	"hash/adler32": {},
	"hash/crc32":   {},
	"hash/crc64":   {},
	"hash/fnv":     {},
	// Its seeds are chosen as the order of a map is: what depends on one is told
	// by a call that gives something else in another program.
	"hash/maphash":        {},
	"html":                {},
	"html/template":       {not: []string{"ParseFiles", "ParseGlob", "Template.ParseFiles", "Template.ParseGlob"}, gives: []string{"Template.Execute", "Template.ExecuteTemplate"}},
	"image":               {},
	"image/color":         {},
	"image/color/palette": {},
	"image/draw":          {},
	"image/gif":           {},
	"image/jpeg":          {},
	"image/png":           {},
	"index/suffixarray":   {},
	"io":                  {},
	"io/fs":               {},
	"io/ioutil":           {only: []string{"Discard", "NopCloser", "ReadAll"}},
	"iter":                {},
	// The others end the program.
	"log": {only: []string{"Default", "Flags", "New", "Output", "Panic", "Panicf", "Panicln", "Prefix", "Print", "Printf", "Println", "SetFlags", "SetOutput", "SetPrefix", "Writer",
		"Logger.Flags", "Logger.Output", "Logger.Panic", "Logger.Panicf", "Logger.Panicln", "Logger.Prefix", "Logger.Print", "Logger.Printf", "Logger.Println",
		"Logger.SetFlags", "Logger.SetOutput", "Logger.SetPrefix", "Logger.Writer"}, types: []string{}},
	"log/slog":             {},
	"maps":                 {},
	"math":                 {},
	"math/big":             {},
	"math/bits":            {},
	"math/cmplx":           {},
	"math/rand":            {},
	"math/rand/v2":         {},
	"mime":                 {only: []string{"ErrInvalidMediaParameter", "FormatMediaType", "ParseMediaType", "BEncoding", "QEncoding"}},
	"mime/multipart":       {only: []string{"ErrMessageTooLarge", "FileContentDisposition", "NewReader", "Reader.NextPart", "Reader.NextRawPart"}, types: []string{"Part"}},
	"mime/quotedprintable": {},
	"net": {only: []string{"ErrClosed", "ErrWriteToConnected", "TCPAddrFromAddrPort", "UDPAddrFromAddrPort", "CIDRMask", "IPv4", "IPv4Mask", "IPv4bcast", "IPv4allsys", "IPv4allrouter", "IPv4zero", "IPv6zero", "IPv6unspecified",
		"IPv6loopback", "IPv6interfacelocalallnodes", "IPv6linklocalallnodes", "IPv6linklocalallrouters",
		"JoinHostPort", "ParseCIDR", "ParseIP", "ParseMAC", "SplitHostPort"},
		types: []string{"AddrError", "Buffers", "DNSConfigError", "DNSError", "Flags", "HardwareAddr", "IP", "IPAddr", "IPMask", "IPNet", "InvalidAddrError", "MX", "NS", "OpError",
			"ParseError", "SRV", "TCPAddr", "UDPAddr", "UnixAddr", "UnknownNetworkError"}},
	"net/http": {only: []string{"CanonicalHeaderKey", "DetectContentType", "Error", "ParseCookie", "ParseHTTPVersion", "ParseSetCookie", "ParseTime", "SetCookie", "StatusText",
		"MaxBytesHandler", "MaxBytesReader", "NewRequest", "NewRequestWithContext", "NewServeMux", "NoBody", "NotFound", "NotFoundHandler", "ReadRequest", "ReadResponse", "Redirect", "RedirectHandler", "StripPrefix",
		// The others may keep the parts of a form in files.
		"Request.AddCookie", "Request.BasicAuth", "Request.Clone", "Request.Context", "Request.Cookie", "Request.Cookies", "Request.CookiesNamed", "Request.MultipartReader", "Request.ParseForm", "Request.PathValue",
		"Request.ProtoAtLeast", "Request.Referer", "Request.SetBasicAuth", "Request.SetPathValue", "Request.UserAgent", "Request.WithContext", "Request.Write", "Request.WriteProxy",
		"ErrAbortHandler", "ErrBodyNotAllowed", "ErrBodyReadAfterClose", "ErrContentLength", "ErrHandlerTimeout", "ErrHeaderTooLong", "ErrHijacked", "ErrLineTooLong",
		"ErrMissingBoundary", "ErrMissingContentLength", "ErrMissingFile", "ErrNoCookie", "ErrNoLocation", "ErrNotMultipart", "ErrNotSupported", "ErrSchemeMismatch",
		"ErrServerClosed", "ErrShortBody", "ErrSkipAltProtocol", "ErrUnexpectedTrailer", "ErrUseLastResponse", "ErrWriteAfterFlush", "LocalAddrContextKey", "ServerContextKey"},
		types: []string{"ConnState", "Cookie", "HandlerFunc", "Header", "MaxBytesError", "ProtocolError", "Response", "SameSite", "ServeMux"}},
	"net/http/httptest": {only: []string{"NewRecorder", "NewRequest", "NewRequestWithContext"}, types: []string{"ResponseRecorder"}},
	"net/http/httputil": {only: []string{"DumpRequest", "DumpResponse", "ErrLineTooLong", "NewChunkedReader", "NewChunkedWriter"}, types: []string{}},
	"net/mail":          {},
	"net/netip":         {},
	"net/textproto":     {not: []string{"Dial"}},
	"net/url":           {},
	// Args is a variable: a program of compare has no arguments, and one name.
	// The directories are what variables of the environment name. Of a File, see
	// isFile.
	"os": {only: []string{"Clearenv", "Environ", "ExpandEnv", "Getenv", "LookupEnv", "Setenv", "Unsetenv", "TempDir", "UserCacheDir", "UserConfigDir", "UserHomeDir",
		"Stderr", "Stdout", "File.Close", "File.Fd", "File.Name", "File.ReadFrom", "File.Seek", "File.Stat", "File.Sync", "File.Write", "File.WriteAt", "File.WriteString",
		"Args", "ErrClosed", "ErrDeadlineExceeded", "ErrExist", "ErrInvalid", "ErrNoDeadline", "ErrNoHandle", "ErrNotExist", "ErrPermission", "ErrProcessDone",
		"Expand", "Getpagesize", "IsExist", "IsNotExist", "IsPathSeparator", "IsPermission", "IsTimeout", "NewSyscallError"}, types: []string{"LinkError", "SyscallError"}},
	"os/exec":       {only: []string{"ErrDot", "ErrNotFound", "ErrWaitDelay"}, types: []string{"Error"}},
	"path":          {},
	"path/filepath": {not: []string{"Abs", "EvalSymlinks", "Glob", "Walk", "WalkDir"}},
	// Method and what else finds a method by its number or its name could call
	// one that nothing here sees, and what a function takes and gives names
	// types that nothing else does.
	"reflect": {not: []string{"Value.Method", "Value.MethodByName", "Value.Methods"}, notTypes: []string{"Method"},
		gives: []string{"Append", "AppendSlice", "Copy", "MakeFunc", "NewAt", "TypeAssert", "Value.Call", "Value.CallSlice", "Value.Interface", "Value.Send", "Value.Set",
			"Value.SetIterKey", "Value.SetIterValue", "Value.SetMapIndex", "Value.TrySend"}},
	"regexp":        {},
	"regexp/syntax": {},
	// What runs, and how it is laid out, is in the memory of the program. A
	// finalizer and a cleanup run at a time that nothing tells.
	"runtime": {only: []string{"Caller", "Callers", "CallersFrames", "FuncForPC", "GC", "GOMAXPROCS", "Gosched", "KeepAlive", "LockOSThread", "NumCPU", "NumCgoCall", "NumGoroutine",
		"ReadMemStats", "Stack", "UnlockOSThread", "Version"},
		types: []string{"BlockProfileRecord", "Frame", "Frames", "Func", "MemProfileRecord", "MemStats", "PanicNilError", "Pinner", "StackRecord", "TypeAssertionError"}},
	// SetMaxStack and SetMaxThreads would undo the limits compare sets.
	"runtime/debug": {only: []string{"FreeOSMemory", "ParseBuildInfo", "ReadBuildInfo", "ReadGCStats", "SetGCPercent", "SetMemoryLimit", "SetPanicOnFault", "Stack"},
		types: []string{"BuildInfo", "BuildSetting", "GCStats", "Module"}},
	"runtime/metrics":     {},
	"runtime/trace":       {only: []string{"IsEnabled", "Log", "Logf", "NewTask", "StartRegion", "WithRegion"}, types: []string{"Region", "Task"}},
	"slices":              {},
	"sort":                {},
	"strconv":             {},
	"strings":             {},
	"structs":             {},
	"sync":                {},
	"sync/atomic":         {},
	"syscall":             {only: []string{"Clearenv", "Environ", "Getenv", "Setenv", "Unsetenv"}, types: []string{"Errno", "Signal"}},
	"testing":             {only: []string{"Testing"}, types: []string{}},
	"testing/fstest":      {},
	"testing/iotest":      {not: []string{"NewReadLogger", "NewWriteLogger"}},
	"text/scanner":        {},
	"text/tabwriter":      {},
	"text/template":       {not: []string{"ParseFiles", "ParseGlob", "Template.ParseFiles", "Template.ParseGlob"}, gives: []string{"Template.Execute", "Template.ExecuteTemplate"}},
	"text/template/parse": {},
	// A program of compare has UTC for its own time zone, so that Local is
	// read from no file. LoadLocation reads the time zones of the machine, which
	// are those of both programs. What waits is not here.
	"time": {only: []string{"Date", "FixedZone", "LoadLocation", "LoadLocationFromTZData", "Local", "Now", "Since", "Until", "Parse", "ParseDuration", "ParseInLocation", "UTC", "Unix", "UnixMicro", "UnixMilli"},
		types: []string{"Duration", "Location", "Month", "ParseError", "Time", "Weekday"}},
	"unicode":       {},
	"unicode/utf16": {},
	"unicode/utf8":  {},
	"unique":        {},
	"uuid":          {only: []string{"Max", "MustParse", "Nil", "Parse"}},
	// Whether what one points at is still there is told by a call that gives
	// something else in another program, as the order of a map is.
	"weak": {},
}

// varying are, of what containedPackages lists, the names of what reads the clock
// or a random number, or makes what will, all but steady where nil. What only
// depends on how a program runs, as the order of a map does, is not here.
var varying = map[string][]string{
	"crypto/rand":  nil,
	"hash/maphash": {"MakeSeed", "Hash.Seed", "Hash.Sum", "Hash.Sum64"},
	// A Logger tells the time before what it is given.
	"log": {"Default", "New", "Output", "Panic", "Panicf", "Panicln", "Print", "Printf", "Println",
		"Logger.Output", "Logger.Panic", "Logger.Panicf", "Logger.Panicln", "Logger.Print", "Logger.Printf", "Logger.Println"},
	"log/slog": {"Debug", "DebugContext", "Default", "Error", "ErrorContext", "Info", "InfoContext", "Log", "LogAttrs", "New", "NewLogLogger", "Warn", "WarnContext", "With",
		"Logger.Debug", "Logger.DebugContext", "Logger.Error", "Logger.ErrorContext", "Logger.Info", "Logger.InfoContext", "Logger.Log", "Logger.LogAttrs", "Logger.Warn", "Logger.WarnContext"},
	"math/rand":    nil,
	"math/rand/v2": nil,
	"os":           {"File.Stat"},
	"time":         {"Now", "Since", "Until"},
}

// steady are the names of the packages varying lists whole that give the same for
// the same seed.
var steady = []string{"New", "NewChaCha8", "NewPCG", "NewSource", "NewZipf"}

// printing are those of what writes to standard output or standard error.
var printing = map[string][]string{
	"fmt":      {"Print", "Printf", "Println"},
	"go/ast":   {"Print"},
	"log":      {"Default", "Output", "Panic", "Panicf", "Panicln", "Print", "Printf", "Println", "Writer"},
	"log/slog": {"Debug", "DebugContext", "Default", "Error", "ErrorContext", "Info", "InfoContext", "Log", "LogAttrs", "Warn", "WarnContext", "With"},
	"os":       {"Stderr", "Stdout"},
}

// barred reports whether fn, a method called through an interface, may be one that
// is not known of a type that is listed whole: of a template, one that reads
// files, and of a curve, the one that makes a key of random numbers.
func barred(fn *types.Func) bool {
	switch fn.Name() {
	case "ParseFiles", "ParseGlob":
		return true
	case "GenerateKey":
		found := false
		walkTypes(fn.Signature().Results(), func(t types.Type) bool {
			n, ok := types.Unalias(t).(*types.Named)
			found = found || ok && pkgPath(n) == "crypto/ecdh"
			return !found
		})
		return found
	}
	return false
}

// executes reports whether fn is a method that runs a template, which may call
// any method of what it is given, and of what that gives.
func executes(fn *types.Func) bool {
	if fn.Name() != "Execute" && fn.Name() != "ExecuteTemplate" || fn.Signature().Recv() == nil {
		return false
	}
	path := fn.Pkg().Path()
	return path == "text/template" || path == "html/template" || types.IsInterface(fn.Signature().Recv().Type())
}

// hiddenVars are variables of the standard library whose type is an interface,
// and the type of what is in them, or "" for one that has the methods of the
// interface alone.
var hiddenVars = map[string]string{"net/http.DefaultTransport": "Transport"}

// asked are the methods that functions of the standard library may call of a
// value they are given in an interface, besides those of the interface itself.
var asked = []string{
	"AppendBinary", "AppendText", "As", "BlockSize", "Close", "Error", "Flush", "Format", "GoString", "Info", "Is", "IsZero", "Len", "Less",
	"Lock", "MarshalBinary", "MarshalJSON", "MarshalJSONTo", "MarshalText", "MarshalXML", "MarshalXMLAttr", "Mode", "Name", "Open", "Peek", "Pop", "Push",
	"Read", "ReadAt", "ReadByte", "ReadDir", "ReadFile", "ReadFrom", "ReadLink", "ReadRune", "Reset", "Scan", "Seek", "Size", "Stat", "String", "Sub", "Sum", "Swap",
	"Temporary", "Timeout", "Token", "Unlock", "UnmarshalBinary", "UnmarshalJSON", "UnmarshalJSONFrom", "UnmarshalText", "UnmarshalXML", "UnmarshalXMLAttr",
	"UnreadByte", "UnreadRune", "Unwrap", "Value", "Write", "WriteAt", "WriteByte", "WriteRune", "WriteString", "WriteTo",
	// Of what a package asks for alone: tar, cipher, macho, gob, flag, go/types, image, slog.
	"Gname", "Uname", "NewCBCDecrypter", "NewCBCEncrypter", "NewCTR", "NewGCM", "Raw", "GobDecode", "GobEncode",
	"IsBoolFlag", "Set", "Import", "ImportFrom", "At", "Bounds", "ColorIndexAt", "ColorModel", "Opaque", "RGBA64At", "SetRGBA64", "LogValue",
	// Of what database/sql/driver converts, and what net/http writes to.
	"Compose", "Decompose", "FlushError", "RuntimeError",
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
		return isMethod && (c.knowsType(typ) && !slices.Contains(c.not, name) || c != nil && slices.Contains(c.only, name))
	}
}

// containedType reports whether a value of the type n of the standard library
// may be used: an interface says nothing of what is in it, which was made
// somewhere.
func containedType(n *types.Named) bool {
	return n.Obj().Pkg() == nil || types.IsInterface(n) || containedPackages[pkgPath(n)].knowsType(n.Obj().Name())
}
