# Verification watch

The [Verification watch](../.github/workflows/verification-watch.yml) workflow
runs every day and can be started by hand (Actions, Verification watch, Run
workflow). When a scheduled or manual run fails, it opens the issue
"Verification watch failed", or comments on the one that is open.

## What it compares

| Job | Compares | Fails when |
|---|---|---|
| `answers` | What `verify` and `prove -check` answer on `examples/`, `testdata/whisker/` and `testdata/verifywatch/`, three times on an idle runner and twice on a busy one, with z3 4.13.3 and 4.13.4, against `testdata/verifywatch/results.txt` | An answer differs from the file, or from another run |
| `speed` | The time of each of those with this `whisker` and with the one built from the commit in `testdata/verifywatch/reference`, in turn on one runner, the least of five runs | A case takes 1.5 times as long and 0.7s more, or all of them 1.2 times as long and 2s more |
| `tests` | All the tests, with z3 and Lean, then the time of each of those in `testdata/verifywatch/tests.txt`, run alone | A test fails or no longer runs, or one takes twice as long as in the file and 30s more |

The speed job times both whiskers on the same machine, so a slower runner does
not look like a slower `whisker`. A case the two answer differently is not
timed. The tests are timed against an earlier run on another runner, so their
limit is wide.

An answer is the exit status and the lines that say a verdict, or what a proof
left out or rests on. A new file fails the watch until `results.txt` has it,
unless there is nothing to prove of it. The input of a
counterexample is left out.

## When a change is right

Run these from the root of the repository, with z3 4.13 and Lean on the PATH
and `./whisker` built from the change (`make build`), and put the changed file in the same pull request as the change. A pull request
that touches `testdata/verifywatch/` runs the watch.

- **An answer changed:** `go run ./scripts/verifywatch verdicts -update`. It
  writes nothing while a case answers differently from one run to the next, or
  ends without an answer (`undecided`).
  Without Lean, `-prove=false` keeps the answers of `prove` as they are.
- **`whisker` became slower for a good reason:** put a newer commit of `main` in
  `testdata/verifywatch/reference`.
- **A slow test became slower for a good reason:** take the `took` lines of the
  `tests` job's log into `testdata/verifywatch/tests.txt`, without the word
  `took`.
- **A new slow test:** the log does not name it. Download the `go-test-report`
  artifact and run
  `go run ./scripts/verifywatch tests -update -report report.json`, which times
  the slow ones on your machine. Times of another machine than a GitHub runner
  move the limits. An update never drops a test: take the line of one that was
  removed out by hand.

## What it does not see

- A test is timed only when `tests.txt` names it. A new slow test, or one that
  has grown slow, is not noticed until it is added.
- `prove` is watched with committed proofs only. No AI is asked.
- A change in speed smaller than the limits, and one in a case that takes a few
  milliseconds, is not seen.
- GitHub turns a schedule off in a repository that has had no commit for 60
  days.

## macOS and Windows

The [macOS and Windows](../.github/workflows/os.yml) workflow asks the same
questions on those systems and holds them to the same `results.txt`, on each
pull request and every day. A pull request runs `go test -short` there; the
daily run, all the tests, and opens the issue "macOS and Windows run failed"
when it fails. An answer that differs there and not on Linux is a fault of
`whisker` on that system: do not record it.

A test that needs a shell script to stand in for z3 or Lean skips on Windows.
