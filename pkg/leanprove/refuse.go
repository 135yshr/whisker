package leanprove

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Lean runs code while it reads a file: a proof can ask it to evaluate a term
// (decide +native), to read a file (include_str), or to run a command. A proof
// also shares its file with the statements it proves: a comment or a string it
// leaves open takes in the text after it, a statement included. So nothing a
// proof says is handed to Lean until the rules here take it. They hold for an
// AI's answer and for a proof file alike (see Proofs.Check and Proofs.Sound).
// They read the text as Lean does (see tokenize), and refuse what they do not
// know. Lean must also parse the file whole before it checks it (see
// readable), since it reads commands in odd places after an error, and every
// command it reads there is compared with the export's (see parse.lean): a
// definition that a proof changed past the rules is found. That the statements
// are still the export's is checked by Lean as well (see stated).
//
// testdata/keywords.txt lists every word Lean gives a meaning of its own, each
// taken or refused, and a test compares it with what the Lean on the PATH
// has: a keyword that is new in a Lean is sorted before it can be used.

// forbidden are the words no proof may use, wherever they stand, a comment and
// a string included. Some leave a proof unfinished or take something on trust
// (sorry, axiom); some have Lean run or read what they are given while it
// checks the proof (native_decide, include_str, by_elab); the rest could
// change what a statement of the file means, or what Lean checks, without
// touching the statement's text: a new notation or instance, an option that
// turns the kernel's check off, a command run while the file is read.
var forbidden = wordSet(`
	sorry admit axiom axioms

	native_decide bv_decide bv_decide? bv_decide_push bv_check epr
	include_str by_elab run_tac run_cmd run_elab run_meta idbg dbg_trace println debug_assert
	throwNamedError throwNamedErrorAt logNamedError logNamedErrorAt logNamedWarning logNamedWarningAt
	initialize builtin_initialize init_quot elabToSyntax

	notation macro macro_rules syntax elab elab_rules declare_syntax_cat binder_predicate
	infix infixl infixr prefix postfix unif_hint leading_parser trailing_parser
	declare_simp_like_tactic register_tactic_tag tactic_extension docs_to_verso

	instance attribute set_option set_config open export import
	namespace with_weak_namespace section end variable universe mutual
	def abbrev structure inductive coinductive class opaque unsafe partial
	implemented_by extern local scoped deriving debug example

	simproc simproc_decl simproc_pattern dsimproc dsimproc_decl
	cbv_simproc cbv_simproc_decl cbv_simproc_pattern
	builtin_simproc builtin_simproc_decl builtin_simproc_pattern builtin_dsimproc builtin_dsimproc_decl
	builtin_cbv_simproc builtin_cbv_simproc_decl builtin_cbv_simproc_pattern
	register_sym_simp register_sym_dsimp register_try?_tactic set_library_suggestions
	grind_pattern grind_propagator builtin_grind_propagator grind_annotated init_grind_norm reset_grind_attrs
	norm_cast_add_elim gen_injective_theorems unlock_limits
	declare_int_theorems declare_uint_theorems declare_bitwise_int_theorems declare_bitwise_uint_theorems
	declare_decidable_int_quantifiers declare_decidable_uint_quantifiers
	add_decl_doc assert_not_exists assert_not_imported deprecated_module deprecated_syntax
	recommended_spelling register_error_explanation
`)

// forbiddenCode are words of plain English that Lean gives a meaning too: they
// are refused outside comments and strings alone. where and rec, of let rec,
// declare definitions, which a proof may not: one can take the place of a
// name a statement uses, or be handed to Lean to run. stop and impossible close
// a goal with a sorry. partial_fixpoint takes a recursion that need not end,
// which whisker alone writes, for the definitions of a Run.
var forbiddenCode = wordSet(`where rec include omit recall recall? seal unseal public meta stop mstop impossible partial_fixpoint`)

// plainItem is an option set to a value written out.
const plainItem = `[A-Za-z][A-Za-z0-9.]*\s*:=\s*(?:true|false|\(true\)|\(false\)|[0-9][0-9_]*|\.[A-Za-z]+)\s*`

// modifiers are the words that may stand ahead of a theorem. One with no
// theorem after it would be of the next declaration of the file, a definition
// of the program's: protected changes what its name means in a statement.
var modifiers = wordSet(`private protected noncomputable nonrec`)

func wordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(words) {
		set[w] = true
	}
	return set
}

var (
	word    = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_'!?.]*`)
	hashCmd = regexp.MustCompile(`#[A-Za-z]`)
	// quoted is a name in «»: an identifier whatever its letters spell, so
	// «axiom», the name of a function called axiom, is no axiom command.
	// Only letters, digits, _ and ' may stand between the marks, and # with
	// the number after it that ends a name of the export's, «switch#1»: a #
	// command starts with a letter.
	quoted = regexp.MustCompile(`«[\p{L}\p{N}_']+(?:#\d+)?»`)
	// simpAttribute is the one attribute a proof may give.
	simpAttribute = regexp.MustCompile(`^@\[\s*simp\s*\]`)

	// nativeOption is the option native of a tactic, given in any way:
	// +native, (native := true).
	nativeOption = regexp.MustCompile(`\+native\b|[({,.]\s*native\s*:=`)
	// configOption is a whole configuration given to a tactic, and
	// plainConfig one that only sets options to values written out: any
	// other may turn native on without the word.
	configOption = regexp.MustCompile(`\(\s*config\s*:=`)
	plainConfig  = regexp.MustCompile(`^\s*\{\s*(?:` + plainItem + `(?:,\s*` + plainItem + `)*,?)?\s*\}\s*\)`)
)

// refuse answers why the text of a proof cannot be taken, or nil. theorems
// says that theorems may be declared in it.
func refuse(text string, theorems bool) error {
	// A line of the markers would end the part, or start another, when the
	// proof file is read again.
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), markPrefix) {
			return fmt.Errorf("has a line that starts with %s, as the markers of a proof file do", markPrefix)
		}
	}
	// The words are looked for in the text as it is, comments and strings
	// included, whatever tokenize makes of it. The spaces keep the words on
	// each side of a name in «» apart, as Lean reads them.
	words := quoted.ReplaceAllString(text, " name ")
	if hashCmd.MatchString(words) {
		return errors.New("runs a # command")
	}
	for part := range parts(words) {
		if forbidden[part] {
			return fmt.Errorf("uses %q, which a proof here may not use", part)
		}
	}
	tokens, err := tokenize(text)
	if err != nil {
		return err
	}
	var code strings.Builder // the text with no comments, strings or «»
	for i, t := range tokens {
		switch t.kind {
		case nameToken:
			// h.1.rec is the field rec of a value.
			field := i > 0 && tokens[i-1].text == "."
			if err := refuseName(t.text, theorems); err != nil && (!field || t.text != "rec") {
				return err
			}
			if modifiers[t.text] && (!theorems || !startsTheorem(tokens[i:])) {
				return fmt.Errorf("has %s with no theorem of its own after it", t.text)
			}
			code.WriteString(unquote(t.text))
		case symbolToken:
			if t.text == "@" && i+1 < len(tokens) && tokens[i+1].text == "[" {
				attribute, _, _ := strings.Cut(text[t.at:], "\n")
				if !simpAttribute.MatchString(text[t.at:]) {
					return fmt.Errorf("gives the attribute %s; only @[simp] may be given", attribute)
				}
				if !theorems || !startsTheorem(tokens[i:]) {
					return fmt.Errorf("gives the attribute %s to no theorem of its own", attribute)
				}
			}
			code.WriteString(t.text)
		case numberToken:
			code.WriteString(t.text)
		default:
			code.WriteString(" ")
		}
	}
	s := code.String()
	if nativeOption.MatchString(s) {
		return errors.New(`uses the option "native", which a proof here may not use: Lean would run the proof's own code`)
	}
	for _, at := range configOption.FindAllStringIndex(s, -1) {
		if !plainConfig.MatchString(s[at[1]:]) {
			return errors.New("gives a tactic a config that is not options set to values, as in (config := { decide := true }); write +decide or (maxSteps := 1000)")
		}
	}
	return nil
}

// startsTheorem says whether tokens, which start with a modifier or @[simp],
// go on to the word theorem with others of them alone.
func startsTheorem(tokens []token) bool {
	for i := 0; i < len(tokens); i++ {
		switch t := tokens[i]; {
		case t.text == "theorem" || t.text == "lemma":
			return true
		case t.text == "@":
			// refuse has seen, or will see, that it is @[simp].
			for i < len(tokens) && tokens[i].text != "]" {
				i++
			}
		case t.kind != spaceToken && !modifiers[t.text]:
			return false
		}
	}
	return false
}

// refuseName answers why the name or word at a token of a proof cannot be
// taken, or nil.
func refuseName(name string, theorems bool) error {
	bare := strings.ReplaceAll(unquote(name), " ", "")
	switch name {
	case "where", "rec":
		return fmt.Errorf("declares a definition with %s; only theorems may be declared, in the lemmas section", name)
	case "s!", "f!", "m!", "Macro.trace":
		// What follows is read by rules of its own, code in { } among it.
		return fmt.Errorf(`uses %s, a string with code in it; write a string as "..." only`, name)
	case "theorem", "lemma":
		if !theorems {
			return errors.New("declares a theorem; theorems of your own go in the lemmas section")
		}
	}
	if forbiddenCode[name] {
		return fmt.Errorf("uses %q, which a proof here may not use; a variable or a hypothesis of that name is written «%[1]s»", name)
	}
	// Names that take something on trust, or reach Lean itself or the world
	// outside. They mean the same in «».
	ps := strings.Split(bare, ".")
	for len(ps) > 1 && ps[0] == "_root_" {
		ps = ps[1:]
	}
	for i, p := range ps {
		switch {
		case p == "sorryAx" || p == "autoParam" || p == "unsafeIO" || p == "unsafeBaseIO" || p == "unsafeEIO",
			i == 0 && p == "Lean" && len(ps) > 1,
			i < len(ps)-1 && (p == "IO" || p == "EIO" || p == "BaseIO"):
			return fmt.Errorf("uses the name %s, which a proof here may not use", bare)
		}
	}
	return nil
}

// parts are the words of s, a dotted name a part at a time. A word with a mark
// after it that is no part of it, as the ! of println!, is itself too.
func parts(s string) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for _, w := range word.FindAllString(s, -1) {
			for part := range strings.SplitSeq(w, ".") {
				if !yield(part) {
					return
				}
				if bare := strings.TrimRight(part, "!?"); bare != part && !yield(bare) {
					return
				}
			}
		}
	}
}
