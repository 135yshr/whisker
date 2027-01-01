# Proving loops

Whisker has no loops of its own, but a contract may call Go that has them. `export lean` writes each loop of such a Go function as a definition of its own, `f.loop1`, `f.loop2` and so on, which calls itself (one whose body always returns does not). A contract about a function with a loop is proved by first proving something about each loop. This page is how, for a person writing a proof file and for an AI agent; `whisker prove` gives its AI the same advice.

A definition of the type `Whisker.Run a` may not end. The goal `Run.Ends x P` says that `x` ends, does not stop on a defect, and gives a value `P` holds of.

## Recipe

1. Give each loop a theorem of its own, ahead of the theorems that use it. In a proof file it goes with the lemmas. State it for **any** state of the loop, not only the first one, under an invariant: the range of each index, lengths below `2 ^ 63`, what a string or a byte still is. What it concludes must say what the caller needs. A theorem that reaches Go code with a loop or a `make` assumes `s.length < 2 ^ 47`, which gives the loop's `2 ^ 63` by `(by omega)`.
2. State `Run.Ends (f.loop1 s i) Q` for a `Run`, and `f.loop1 s i = .ok v`, or `∃ v, f.loop1 s i = .ok v ∧ Q v`, for a loop that is not one.
3. Prove it by a theorem that calls itself on the state of the recursive call, with `termination_by` a `Nat` that falls at each call (`s.length - i.toInt.toNat`, `str.length + pat.length`). Name the fact that it falls (`have falls : ... < ...`) ahead of the call, and where Lean still cannot show it, end with `decreasing_by exact falls`. For a loop with one state value, `Run.Ends.loop f I μ Q step x hx` does the same from an invariant `I` and a measure `μ`.
4. Unfold the loop once (`unfold f.loop1` or `rw [f.loop1]`) and follow the code: `split` at each `if` and `match`; `refine Run.Ends.check h ?_` at each `Run.check`, where `h` says the condition is false; `apply Run.Ends.bind` with the theorem of what is called, then `intro`; `exact Run.Ends.pure h` where it returns; `Run.Ends.mono` to weaken what a theorem gives.

Where `split` runs out of steps, as it can in a large definition, take the `if` apart yourself: `refine Run.Ends.ite (fun h => ?_) (fun h => ?_)` shows each branch under its side of the condition, and for a goal that is not a `Run.Ends`, `by_cases h : c` followed by `rw [if_pos h]` in one case and `rw [if_neg h]` in the other does the same.

## A proof file written by hand

`whisker prove -check` takes from a proof file only what stands between `-- whisker:` marker lines. The statements and definitions always come from the source, so a proof typed over a `sorry` with no markers around it is not read. The markers are:

| Before the part | What the part is | Where `export lean`'s file has it |
| --- | --- | --- |
| `-- whisker: lemmas` | helper theorems | ahead of the theorems |
| `-- whisker: termination <definition>` | its `termination_by` and `decreasing_by` | under the body of that definition |
| `-- whisker: proof <theorem>` | the tactics of that theorem | after its `:= by` |

A loop with a condition alone, such as `for n > 1 { ... }`, is written with no termination proof: give one in a `termination` part. One that holds a loop, or is inside one, is written as a `Run` instead and takes none: state `Run.Ends` of it, as above.

The lemmas section holds theorems only: a `def` among them, as any other declaration, is refused.

Each part ends with `-- whisker: end`. `prove -o` also writes `sha256:` and a hash of the statement after the theorem's name, so that `-check` can name a theorem whose statement has changed since; you may leave it out, and Lean still checks the proof against the statement of today.

For this program,

```whisker
fn double(n Int) Int
  requires n >= 0 && n < 100
  ensures result >= n
{
  n * 2
}
```

take the output of `whisker export lean double.wsk -o double.lean` and put the markers in, in place of the `sorry`:

```lean
theorem double_ensures_1 (n : Int) (n_range : -2 ^ 63 ≤ n ∧ n < 2 ^ 63) (h1 : n >= 0 && n < 100) : match double n with | .ok result => (result >= n) | .error _ => False := by
  -- whisker: proof double_ensures_1
  whisker [double]
  -- whisker: end
```

Then `whisker prove -check double.lean double.wsk`. It notes that the file is not as `prove -o` would write it, since there is no hash, and says `proved by`.

## Loops that call each other

A `mutual` block is refused in a proof. Where the caller only calls the loop and returns, first prove that the caller ends if the loop does:

```lean
theorem matches_of_loop (str pat : Bytes) (h : Run.Ends (glob.loop str pat) (fun _ => True)) :
    Run.Ends (glob.matches str pat) (fun _ => True) := by
  unfold glob.matches
  apply Run.Ends.bind h
  intro v _
  split <;> exact Run.Ends.pure trivial
```

The loop's theorem then uses it on its own recursive call: `matches_of_loop _ _ (loop_ends smaller ...)`. Where the caller does more, state both at once, as a conjunction over every state whose measure is `n`, and prove it by induction on `n` (`induction n using Nat.strongRecOn`). The whole matcher is in [`lean/WhiskerTest/Match.lean`](https://github.com/135yshr/whisker/blob/main/lean/WhiskerTest/Match.lean).

## Lemmas

Whisker's Lean library has these, in the namespace `Whisker`.

| For | Lemmas |
| --- | --- |
| runs | `Run.Ends.pure`, `bind`, `check`, `mono`, `ite`, `lift`, `loop` |
| checks of a slice bound or an index | `slice_ok`, `index_ok` |
| Go's `int` | `i64_len`, `i64_ofNat`, `i64_add`, `i64_sub`, `i64_succ` (one past an index) |
| a `len` compared with a number | `i64_len_eq` |
| `take`, `drop` and indexing | `getElem!_take_of_lt`, `getElem!_drop'`, `getElem!_zero_cons`, `eq_cons_getElem!` |
| the width of a rune | `utf8.decode_width`, `utf8.DecodeRuneInString_width`, `utf8.DecodeLastRuneInString_width` |
| ASCII | `utf8.decode_ascii`, `utf8.decode_lt_0x80_iff`, `utf8.byte_eq_of_decode`, `utf8.decodeLast_ascii_first`, `utf8.first_rune` |
| trimming runes off the end | `utf8.Trimmed` (`refl`, `step`, `first`, `length_le`), `utf8.decode_add_decodeLast_le`, `utf8.decode_take` |
| runes | `utf8.runes_nil`, `runes_cons`, `runes_ascii`, `runes_encode_append`, `runes_encodeRunes`, `decode_encode` |
| the rune at an index | `utf8.runes_drop`, `utf8.DecodeRuneInString_drop_ascii`, `utf8.DecodeRuneInString_drop_encodeRunes` |
| valid strings and encodings | `utf8.valid_encodeRunes`, `utf8.DecodeRuneInString_encodeRunes`, `utf8.DecodeLastRuneInString_encodeRunes`, `utf8.decodeLast_encode` |
| how many parts or bytes | `strings.Split_length`, `strings.SplitN_length`, `strings.SplitN_length_le`, `strings.TrimSpace_length` |
| joining parts back | `strings.Join_Split`, `strings.Join_SplitN` |
| parsing a number | `strconv.Atoi_ok`, `strconv.ParseInt_ok` |

The `utf8`, `strings` and `strconv` lemmas are in `Whisker.Std`, and the `Run` lemmas in `Whisker.Run`; a file that calls what they are about imports them.

## Traps

- `let (a, b) := e` in a definition is a `match` in the goal: name the whole expression (`generalize e = p`, after taking from it the facts you need), then `obtain ⟨a, b⟩ := p` and `simp only [] at *`.
- `simp` writes `n.toInt.toNat` as `n.toNatClampNeg`, which `omega` cannot read: say `have : n.toNatClampNeg = n.toInt.toNat := rfl`. For `(l.drop k).length`, use `rw [List.length_drop]; omega`.
- `omega` knows nothing of `Int64`: go to `.toInt` first and give it the range.
- Do not `decide` anything over `2 ^ 63`.
- A loop that does not end on some input, or stops there, cannot be proved: the contract or the code is wrong on that input.
