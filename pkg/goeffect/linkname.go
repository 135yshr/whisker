package goeffect

import (
	"fmt"
	"go/ast"
	"go/types"
	"strings"
)

// A //go:linkname makes a function or a variable of a package one of another,
// most often one of the runtime that it does not export. Func refuses the whole
// package for one, as Import does each that imports it. Reach asks what is
// tied: a function that is known to stay in memory may be called, and anything
// else is refused where it is used.

// knownLinks are the functions of the standard library that may be tied, true
// for one that gives something else each time (see varying). They find, copy,
// compare or make memory, and call no other code but the runtime's own.
var knownLinks = map[string]bool{
	"reflect.mapiterinit": false, "reflect.mapiternext": false, "reflect.mapiterkey": false, "reflect.mapiterelem": false,
	"reflect.maplen": false, "reflect.typedmemmove": false, "reflect.typedslicecopy": false, "reflect.unsafe_New": false, "reflect.unsafe_NewArray": false,
	"runtime.mapiterinit": false, "runtime.mapiternext": false,
	"runtime.getAuxv": false, "runtime.mallocgc": false, "runtime.growslice": false, "runtime.newobject": false, "runtime.newarray": false,
	"runtime.memmove": false, "runtime.memclrNoHeapPointers": false, "runtime.memequal": false, "runtime.typedmemmove": false,
	"runtime.noescape": false, "runtime.procPin": false, "runtime.procUnpin": false, "sync.runtime_procPin": false, "sync.runtime_procUnpin": false,
	// Their seed is chosen as the program starts.
	"runtime.memhash": true, "runtime.memhash32": true, "runtime.memhash64": true, "runtime.strhash": true,
	"runtime.rand": true, "runtime.fastrand": true, "runtime.fastrand64": true, "runtime.fastrandn": true, "runtime.cheaprand": true, "runtime.cheaprandn": true,
	"runtime.nanotime": true, "runtime.walltime": true, "time.now": true,
}

// ties reads the //go:linkname directives of p.
func (p *pkg) ties() error {
	for _, f := range p.files {
		for _, g := range f.Comments {
			for _, c := range g.List {
				rest, ok := strings.CutPrefix(c.Text, "//go:linkname ")
				if !ok {
					continue
				}
				at := &Effect{At: p.at(c.Pos()), What: "a //go:linkname ties it to code that is not read"}
				if p.tied == nil {
					p.tied = at
				}
				words := strings.Fields(rest)
				if len(words) == 0 || len(words) > 2 {
					return at
				}
				obj := p.types.Scope().Lookup(words[0])
				if obj == nil {
					return at
				}
				if len(words) == 1 {
					continue // lets another tie it
				}
				if fn, ok := obj.(*types.Func); ok && (p.decls[fn] == nil || p.decls[fn].Body != nil) {
					// It is the code of another package's function.
					return at
				}
				if p.links == nil {
					p.links = map[types.Object]string{}
				}
				p.links[obj] = words[1]
			}
		}
	}
	return nil
}

// wide is the Analyzer Reach asks of root: a, or, where a package is tied to
// another by a linkname, one that reads those too. Func does not, and with a
// package that is not read, none that imports it is.
func (a *Analyzer) wide(root string) *Analyzer {
	if a.tying {
		return a
	}
	if a.loose == nil {
		a.load(root)
		if !a.tied {
			return a
		}
		a.loose = New(a.cfg)
		a.loose.tying = true
	}
	return a.loose
}

// tie is the first //go:linkname of the packages, or nil.
func (in *within) tie() *Effect {
	for _, p := range in.types.reachedPackages() {
		if p.tied != nil {
			return p.tied
		}
	}
	return nil
}

// noBody are the facts of fn, whose declaration d has no body.
func (in *within) noBody(p *pkg, fn *types.Func, d *ast.FuncDecl) *facts {
	at := p.at(d.Pos())
	if target, ok := p.links[fn]; ok {
		varies, known := knownLinks[target]
		if !known {
			return &facts{effect: &Effect{At: at, What: fmt.Sprintf("%s is tied by go:linkname to %s, %s", fn.Name(), target, unknownReach)}}
		}
		out := &facts{unsafe: &Effect{At: at, What: fmt.Sprintf("%s is tied by go:linkname to %s", fn.Name(), target)}, stds: in.keeps()}
		if varies {
			out.varies = &Effect{At: at, What: fmt.Sprintf("%s is %s", fn.Name(), target)}
		}
		return out
	}
	asm := in.a.assembly(p)
	if asm.effect != nil {
		return &facts{effect: asm.effect}
	}
	if fn.Signature().Recv() != nil || !asm.texts[fn.Name()] {
		return &facts{effect: &Effect{At: at, What: fn.Name() + " is not written in Go"}}
	}
	out := &facts{funcs: asm.funcs, vars: asm.vars, stds: in.keeps(),
		unsafe: &Effect{At: at, What: fn.Name() + " is written in assembly"}}
	if len(asm.vars) > 0 {
		out.keeps = &Effect{At: at, What: fmt.Sprintf("%s is written in assembly, which names the package variable %s", fn.Name(), asm.vars[0].Name())}
	}
	return out
}
