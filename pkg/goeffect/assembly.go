package goeffect

import (
	"fmt"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Assembly is written by libraries to compute faster, and what of it leaves the
// memory of the program is a few instructions: a call of the system, a read of
// the clock or of a random number, and a call or a jump to other code. So what
// Reach asks of the assembly of a package is that it has none of those: every
// file of it is gone over word by word, the macros it defines included, and all
// is refused for one that is found, or for what is not plainly read: no macro is
// expanded, so a name of one of these, of a register or of an instruction of
// numbers has to stand where the assembler takes it as it is written. It is read
// for amd64, 386 and arm64, and refused for any other. What an instruction
// computes is not looked at.

// assembly is what the assembly of a package does.
type assembly struct {
	effect *Effect
	// texts are the functions it holds.
	texts map[string]bool
	// funcs and vars are those of the package's Go that it names.
	funcs []*types.Func
	vars  []*types.Var
}

// leaving are the instructions of each architecture that reach outside the
// memory, or end the program.
var leaving = map[string][]string{
	"amd64": {
		"SYSCALL", "SYSENTER", "SYSEXIT", "SYSRET", "INT", "INTO", "IRETW", "IRETL", "IRETQ", "HLT", "SWAPGS", "MONITOR", "MWAIT",
		"INB", "INW", "INL", "INSB", "INSW", "INSL", "OUTB", "OUTW", "OUTL", "OUTSB", "OUTSW", "OUTSL",
		"RDTSC", "RDTSCP", "RDPMC", "RDMSR", "WRMSR", "RDRANDW", "RDRANDL", "RDRANDQ", "RDSEEDW", "RDSEEDL", "RDSEEDQ",
		"WRFSBASEL", "WRFSBASEQ", "WRGSBASEL", "WRGSBASEQ", "TLS",
	},
	"arm64": {"SVC", "HVC", "SMC", "HLT", "BRK", "DCPS1", "DCPS2", "DCPS3", "ERET", "DRPS", "MSR", "SYS", "SYSL", "WFE", "WFI"},
}

var (
	asmWord = regexp.MustCompile(`[A-Za-z_]\w*`)
	// asmSymbol is a name of the program's, with what is before the (SB).
	asmSymbol = regexp.MustCompile(`([\pL\pN_·∕.%/"~]*)(<[^>]*>)?([+-][^()\s,]*)?\(SB\)`)
	asmLabel  = regexp.MustCompile(`(?:^|;)\s*([A-Za-z_]\w*):`)
	asmRaw    = regexp.MustCompile(`(?:^|[:\s)])(BYTE|WORD|LONG|QUAD|DWORD)\b\s*(.*)$`)
	// asmHash is what the preprocessor is told.
	asmHash = regexp.MustCompile(`^#\s*(\w*)(.*)$`)
	// asmMacro is a macro that is defined, with its parameters.
	asmMacro  = regexp.MustCompile(`^#\s*define\s+([\pL\pN_·∕]+)(?:\(([^)]*)\))?`)
	asmQuoted = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'`)
	asmJump   = map[string]*regexp.Regexp{
		"amd64": regexp.MustCompile(`(?:^|[;:\s])(?:CALL|JMP)\s+([^\s;\\]+)`),
		"arm64": regexp.MustCompile(`(?:^|[;:\s])(?:CALL|JMP|BL|BLR|BR|B)\s+([^\s;\\]+)`),
	}
	asmB          = regexp.MustCompile(`(\.?)\bB\b`)
	asmLabelAlone = regexp.MustCompile(`^(?:[A-Za-z_]\w*\s*:\s*)+$`)
	asmNear       = regexp.MustCompile(`^-?\d+\(PC\)$`)
	asmMRS        = regexp.MustCompile(`\bMRS\s+(\S+)`)
)

// asmHeaders are the headers of the toolchain.
var asmHeaders = []string{"textflag.h", "funcdata.h", "go_asm.h"}

// asmKnown reports whether assembly may name name, of another package: what copies,
// clears or compares memory, and what says what the processor has.
func asmKnown(name string) bool {
	switch name {
	case "runtime.memmove", "runtime.memclrNoHeapPointers", "runtime.memequal", "internal/cpu.X86", "internal/cpu.ARM64":
		return true
	}
	return strings.HasPrefix(name, "runtime.x86Has") || strings.HasPrefix(name, "runtime.arm64Has")
}

// assembly reads the assembly of p, once.
func (a *Analyzer) assembly(p *pkg) *assembly {
	if p.asm != nil {
		return p.asm
	}
	p.asm = &assembly{texts: map[string]bool{}}
	info := a.listed[p.path]
	if len(info.Assembly) == 0 {
		return p.asm
	}
	arch := a.cfg.GOARCH
	if arch == "386" {
		arch = "amd64"
	}
	r := &asmReader{assembly: p.asm, p: p, arch: arch, wide: a.cfg.GOARCH == "amd64", labels: map[string]bool{}, defined: map[string]bool{}, macros: map[string]bool{}}
	if leaving[arch] == nil {
		r.refuse(info.Assembly[0], 1, "is assembly of %s, which is not read", a.cfg.GOARCH)
		return p.asm
	}
	texts := map[string][]string{}
	names := slices.Concat(info.Assembly, info.Headers)
	for _, name := range names {
		text, err := os.ReadFile(filepath.Join(info.Dir, name))
		if err != nil {
			r.refuse(name, 1, "is not read: %v", err)
			return p.asm
		}
		lines, at := asmLines(string(text))
		if at > 0 {
			r.refuse(name, at, "has a text that is not plainly read, %s", unknownReach)
			return p.asm
		}
		texts[name] = lines
		r.declares(lines)
	}
	for _, name := range names {
		r.read(name, texts[name], info.Headers)
	}
	return p.asm
}

// asmLines are the lines of text without its comments, and the line of a text in
// quotes that holds what could be taken for the start of one, or for its own
// end, and 0 where there is none.
func asmLines(text string) (lines []string, unclear int) {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		switch rest := text[i:]; {
		case strings.HasPrefix(rest, "//"):
			end := strings.IndexByte(rest, '\n')
			if end < 0 {
				end = len(rest)
			}
			i += end - 1
		case strings.HasPrefix(rest, "/*"):
			end := strings.Index(rest[2:], "*/")
			if end < 0 {
				end = len(rest) - 4
			}
			b.WriteByte(' ')
			b.WriteString(strings.Repeat("\n", strings.Count(rest[:end+4], "\n")))
			i += end + 3
		case text[i] == '"' || text[i] == '\'' || text[i] == '`':
			quoted := asmQuoted.FindString(rest)
			if !strings.HasPrefix(rest, quoted) || quoted == "" || strings.Contains(quoted, "\n") ||
				strings.ContainsAny(quoted[1:len(quoted)-1], "\"'`") || strings.Contains(quoted, "//") || strings.Contains(quoted, "/*") {
				return nil, strings.Count(text[:i], "\n") + 1
			}
			b.WriteString(quoted)
			i += len(quoted) - 1
		default:
			b.WriteByte(text[i])
		}
	}
	return strings.Split(b.String(), "\n"), 0
}

// asmReader goes over the files of the assembly of p.
type asmReader struct {
	*assembly
	p    *pkg
	arch string
	// labels are the places in the files a jump may name, and defined the
	// symbols that are written there.
	labels, defined map[string]bool
	// macros are the names the preprocessor puts something else for.
	macros map[string]bool
	// wide says that it is code of 64 bits, where that is not told by arch.
	wide bool
	// raw are the bytes of an instruction that is written as numbers.
	raw []byte
}

func (r *asmReader) refuse(file string, line int, format string, args ...any) {
	if r.effect == nil {
		at := file
		if r.p.shown != "" && r.p.shown != "." {
			at = r.p.shown + "/" + file
		}
		r.effect = &Effect{At: fmt.Sprintf("%s:%d", at, line), What: "the assembly " + fmt.Sprintf(format, args...)}
	}
}

// asmName is name, of a symbol, as Go writes it, and whether it is of p.
func (r *asmReader) asmName(name string) (string, bool) {
	name = strings.TrimPrefix(name, `""`)
	name = strings.NewReplacer("∕", "/", "·", ".").Replace(name)
	if own, ok := strings.CutPrefix(name, r.p.path+"."); ok {
		return own, true
	}
	if own, ok := strings.CutPrefix(name, "."); ok {
		return own, true
	}
	return name, false
}

// declares notes what lines define.
func (r *asmReader) declares(lines []string) {
	for _, line := range lines {
		if m := asmMacro.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			r.macros[m[1]] = true
			for _, param := range strings.Split(m[2], ",") {
				r.macros[strings.TrimSpace(param)] = true
			}
		}
		for _, m := range asmLabel.FindAllStringSubmatch(line, -1) {
			r.labels[m[1]] = true
		}
		for _, word := range []string{"TEXT", "GLOBL", "DATA"} {
			rest, ok := strings.CutPrefix(strings.TrimSpace(line), word)
			if !ok || rest == "" || rest[0] != ' ' && rest[0] != '\t' {
				continue
			}
			m := asmSymbol.FindStringSubmatch(rest)
			if m == nil {
				continue
			}
			name, own := r.asmName(m[1])
			if !own && strings.Contains(name, ".") {
				continue // of another package, which is refused where it is read
			}
			r.defined[name] = true
			if word == "TEXT" && own {
				r.texts[name] = true
			}
		}
	}
}

func (r *asmReader) read(file string, lines, headers []string) {
	for i, line := range lines {
		at := i + 1
		if m := asmHash.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			switch m[1] {
			case "include":
				name := strings.Trim(strings.TrimSpace(m[2]), `"<>`)
				if !slices.Contains(asmHeaders, name) && !slices.Contains(headers, name) {
					r.refuse(file, at, "includes %s, which is not read", name)
				}
				continue
			case "define", "undef", "ifdef", "ifndef", "else", "endif":
			default:
				r.refuse(file, at, "has the directive #%s, which is not known", m[1])
			}
		}
		for _, word := range asmWord.FindAllString(line, -1) {
			if slices.Contains(leaving[r.arch], word) {
				r.refuse(file, at, "has the instruction %s, %s", word, unknownReach)
			}
		}
		if r.arch == "arm64" {
			for _, m := range asmMRS.FindAllStringSubmatch(line, -1) {
				// The other registers of the system tell the time, or a random number.
				if !strings.HasPrefix(m[1], "ID_") {
					r.refuse(file, at, "reads the register %s, %s", m[1], unknownReach)
				}
			}
		}
		for _, m := range asmJump[r.arch].FindAllStringSubmatch(line, -1) {
			to := m[1]
			if asmWord.FindString(m[0]) == "B" && r.macros["B"] {
				continue // it stands for something else, as a register
			}
			if !strings.HasSuffix(to, "(SB)") && !asmNear.MatchString(to) && !r.labels[to] {
				r.refuse(file, at, "goes to %s, and where that is is not told", to)
			}
		}
		for _, m := range asmSymbol.FindAllStringSubmatch(line, -1) {
			r.symbol(file, at, m[1], m[2] != "")
		}
		r.plain(file, at, line)
		for _, one := range strings.Split(line, ";") {
			r.number(file, at, strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(one), "\\")))
		}
	}
	r.flush(file, len(lines))
}

// plain refuses a line where a name that read looks for stands where it does not
// see what the name is used with: as what a macro stands for, or is given.
func (r *asmReader) plain(file string, at int, line string) {
	line = asmQuoted.ReplaceAllString(line, `""`)
	count := func(names ...string) (n int) {
		for _, word := range asmWord.FindAllString(line, -1) {
			if slices.Contains(names, word) {
				n++
			}
		}
		return n
	}
	jumps := []string{"CALL", "JMP"}
	if r.arch == "arm64" {
		jumps = append(jumps, "BL", "BLR", "BR")
	}
	seen := 0
	for _, m := range asmJump[r.arch].FindAllString(line, -1) {
		if word := asmWord.FindString(m); slices.Contains(jumps, word) {
			seen++
		}
	}
	unclear := func(what string) {
		r.refuse(file, at, "has %s where what it is used with is not told, %s", what, unknownReach)
	}
	if count(jumps...) != seen {
		unclear("a call or a jump")
	}
	if r.arch == "arm64" {
		if count("MRS") != len(asmMRS.FindAllString(line, -1)) {
			unclear("a read of a register of the system")
		}
		// B is a name of its own too, of a size after a dot and of what a macro
		// defines.
		if !r.macros["B"] {
			alone := 0
			for _, m := range asmB.FindAllStringSubmatch(line, -1) {
				if m[1] == "" {
					alone++
				}
			}
			for _, m := range asmJump[r.arch].FindAllString(line, -1) {
				if asmWord.FindString(m) == "B" {
					alone--
				}
			}
			if alone > 0 {
				unclear("a jump")
			}
		}
	}
	if count("SB") != len(asmSymbol.FindAllString(line, -1)) {
		unclear("a name of the program")
	}
	raw := 0
	for _, one := range strings.Split(line, ";") {
		if asmRaw.MatchString(one) {
			raw++
		}
	}
	if count("BYTE", "WORD", "LONG", "QUAD", "DWORD") != raw {
		unclear("an instruction written as numbers")
	}
}

// symbol looks at a name that the assembly uses.
func (r *asmReader) symbol(file string, at int, written string, static bool) {
	if static && !strings.Contains(written, "·") {
		return // of this file
	}
	name, own := r.asmName(written)
	switch {
	case own:
		switch obj := r.p.types.Scope().Lookup(name).(type) {
		case *types.Func:
			if !slices.Contains(r.funcs, obj) && !r.texts[name] {
				r.funcs = append(r.funcs, obj)
			}
			return
		case *types.Var:
			if !slices.Contains(r.vars, obj) {
				r.vars = append(r.vars, obj)
			}
			return
		}
		if !r.defined[name] {
			r.refuse(file, at, "names %s, which is not found", name)
		}
	case !r.defined[name] && !asmKnown(name):
		r.refuse(file, at, "names %s, %s", name, unknownReach)
	}
}

// number looks at an instruction that is written as numbers, over one or more
// lines, for want of a name in the assembler.
func (r *asmReader) number(file string, at int, line string) {
	m := asmRaw.FindStringSubmatch(line)
	if m == nil {
		// A label comes between two bytes of one instruction and is none.
		if line != "" && !asmLabelAlone.MatchString(line) {
			r.flush(file, at)
		}
		return
	}
	if strings.HasPrefix(line, "#") {
		r.flush(file, at)
	}
	size := map[string]int{"BYTE": 1, "WORD": 2, "LONG": 4, "QUAD": 8, "DWORD": 8}[m[1]]
	if r.arch == "arm64" && m[1] == "WORD" {
		size = 4
	}
	n, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(m[2]), "$"), 0, 64)
	if err != nil {
		r.refuse(file, at, "has an instruction written as numbers that are worked out, %s", unknownReach)
		return
	}
	for range size {
		r.raw = append(r.raw, byte(n))
		n >>= 8
	}
}

// flush looks at the bytes gathered.
func (r *asmReader) flush(file string, at int) {
	raw := r.raw
	r.raw = nil
	if len(raw) > 0 && (r.arch == "arm64" && armLeaves(raw) || r.arch == "amd64" && x86Leaves(raw, r.wide)) {
		r.refuse(file, at, "has an instruction written as numbers that may be a call, or one of the system, %s", unknownReach)
	}
}

// armLeaves reports whether raw has an instruction of the class of branches,
// exceptions and the system.
func armLeaves(raw []byte) bool {
	for i := 0; i+4 <= len(raw); i += 4 {
		if raw[i+3]>>2&7 == 5 {
			return true
		}
	}
	return len(raw)%4 != 0
}

// x86Leaves reports whether raw may hold, at any place, an instruction that
// calls, or that leaving names, or the start of one that what follows ends.
// wide says that it is code of 64 bits.
func x86Leaves(raw []byte, wide bool) bool {
	whole := x86Whole(raw) || wide && vexWhole(raw)
	if last := raw[len(raw)-1]; !whole && (last == 0x0F || last == 0xFF || len(raw) > 1 && last == 0xC7 && raw[len(raw)-2] == 0x0F) {
		return true
	}
	for i, b := range raw {
		next := byte(0)
		if i+1 < len(raw) {
			next = raw[i+1]
		}
		switch b {
		case 0x0F:
			switch next {
			case 0x01, 0x05, 0x07, 0x30, 0x31, 0x32, 0x33, 0x34, 0x35:
				return true
			case 0xC7:
				if i+2 < len(raw) && raw[i+2]>>3&7 >= 6 {
					return true
				}
			}
		case 0xCD, 0xE8, 0xE9:
			return true
		case 0xFF:
			if reg := next >> 3 & 7; reg >= 2 && reg <= 5 {
				return true
			}
		}
	}
	return false
}

// x86Whole reports whether raw is one instruction on two registers of the SSE
// extensions, with nothing to follow it.
func x86Whole(raw []byte) bool {
	if len(raw) == 4 && (raw[0] == 0xF2 || raw[0] == 0xF3 || raw[0] == 0x66) {
		raw = raw[1:]
	}
	if len(raw) != 3 || raw[0] != 0x0F || raw[2] < 0xC0 {
		return false
	}
	op := raw[1]
	return op >= 0x10 && op <= 0x17 || op >= 0x28 && op <= 0x2F || op >= 0x50 && op <= 0x6F || op >= 0xD0 && op <= 0xFE
}

// vexWhole reports whether raw is one or more instructions of the AVX extensions
// with nothing to follow the last, in code of 64 bits: in other code what one
// starts with is an instruction of its own.
func vexWhole(raw []byte) bool {
	for len(raw) > 0 {
		table := byte(1)
		switch {
		case len(raw) > 2 && raw[0] == 0xC5:
			raw = raw[2:]
		case len(raw) > 3 && raw[0] == 0xC4:
			table, raw = raw[1]&31, raw[3:]
		default:
			return false
		}
		op := raw[0]
		if table < 1 || table > 3 || len(raw) < 2 {
			return false
		}
		form := raw[1]
		size, mod, rm := 2, form>>6, form&7
		if mod != 3 && rm == 4 {
			if len(raw) < 3 {
				return false
			}
			size, rm = 3, raw[2]&7
		}
		switch {
		case mod == 1:
			size++
		case mod == 2, mod == 0 && rm == 5:
			size += 4
		}
		if table == 3 || table == 1 && (op >= 0x70 && op <= 0x73 || op == 0xC2 || op >= 0xC4 && op <= 0xC6) {
			size++ // a number at its end
		}
		if table == 1 && op == 0x77 || size > len(raw) {
			return false
		}
		raw = raw[size:]
	}
	return true
}
