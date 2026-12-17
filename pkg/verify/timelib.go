package verify

import (
	"fmt"
	"strings"
	"sync"
)

// The model of time works on integers, not bit vectors: the solver cannot
// take apart a division of 64-bit vectors, and the calendar is divisions.
// Go's own arithmetic on int64, uint64 and uint32 is kept as it is, with its
// wrapping written out as a remainder (t_u64, t_s64, t_u32), and Go's
// division of a negative number, which truncates, as t_quo and t_rem: what
// is here is the Go 1.27 time package's own code, written over integers,
// function for function (time.go, format_rfc3339.go, zoneinfo.go).
//
// A Time is GoTime: the seconds since January 1 of year 1, as an int64, the
// nanoseconds, from 0 to 999999999, and the location. A location is UTC (a
// Time whose location is UTC holds nil, as Go's does), a fixed zone of a name
// and an offset, made by FixedZone, Local, or nil (a *time.Location that was
// never set, which Date and In panic on). Local's offset at a time is not
// known: it is a function of the instant that the solver may choose
// (t_loff, t_lname, and t_ldate for Date's lookup), so what is proved of a
// time in Local holds wherever the program runs. No Time the model makes has
// a monotonic clock reading: only Now gives one, and Now is not read.

var (
	timeLibOnce sync.Once
	timeLibDefs []string
)

// timeLibrary is the model's functions, in the order they are defined.
func timeLibrary() []string {
	timeLibOnce.Do(func() { timeLibDefs = buildTimeLibrary() })
	return timeLibDefs
}

// timeDatatypes are the datatypes of the model.
var timeDatatypes = []string{
	"(declare-datatypes ((GoLoc 0)) (((loc_nil) (loc_utc) (loc_fixed (lf_name String) (lf_off Int)) (loc_local))))",
	"(declare-datatypes ((GoTime 0)) (((gotime (gt_sec Int) (gt_nsec Int) (gt_loc GoLoc)))))",
	// Two integers, for the functions of Go that give two.
	"(declare-datatypes ((TP 0)) (((tp (tp_a Int) (tp_b Int)))))",
}

// The constants of time.go.
const (
	tSecondsPerDay     = 86400
	tAbsoluteYears     = 292277022400
	tMarchThruDecember = 306
	tUnixToInternal    = (1969*365 + 1969/4 - 1969/100 + 1969/400) * tSecondsPerDay
	tInternalToUnix    = -tUnixToInternal
	// absoluteToInternal is -(absoluteYears*365.2425 + marchThruDecember)
	// days, in seconds.
	tAbsoluteToInternal = -(tAbsoluteYears*3652425/10000 + tMarchThruDecember) * tSecondsPerDay
	tInternalToAbsolute = -tAbsoluteToInternal
	tAbsoluteToUnix     = tAbsoluteToInternal + tInternalToUnix
	tUnixToAbsolute     = tUnixToInternal + tInternalToAbsolute
)

func buildTimeLibrary() []string {
	var defs []string
	def := func(format string, args ...any) { defs = append(defs, fmt.Sprintf(format, args...)) }
	const two64, two63, two32 = "18446744073709551616", "9223372036854775808", "4294967296"
	// Each wrap is written as the value itself where it is in range, which
	// it is but at the ends of an int64, so that the solver need not find a
	// quotient of 0 for each.
	def("(define-fun t_u64 ((x Int)) Int (ite (and (<= 0 x) (< x %s)) x (mod x %s)))", two64, two64)
	def("(define-fun t_u32 ((x Int)) Int (ite (and (<= 0 x) (< x %s)) x (mod x %s)))", two32, two32)
	def("(define-fun t_s64 ((x Int)) Int (ite (and (<= (- %s) x) (< x %s)) x (let ((u (mod x %s))) (ite (>= u %s) (- u %s) u))))", two63, two63, two64, two63, two64)
	// Go's / and % on integers, which truncate toward zero; b is positive,
	// as every divisor of the model is.
	// Truncation is floor, and one more where a negative a is not a
	// multiple of b: the solver reasons about div and mod of the same
	// operands far more readily than about a choice of sign.
	def("(define-fun t_quo ((a Int) (b Int)) Int (+ (div a b) (ite (and (< a 0) (distinct (mod a b) 0)) 1 0)))")
	def("(define-fun t_rem ((a Int) (b Int)) Int (- (mod a b) (ite (and (< a 0) (distinct (mod a b) 0)) b 0)))")

	// The instant and the location (time.go: unixSec, absSec, locabs).
	def("(define-fun t_unix ((t GoTime)) Int (t_s64 (+ (gt_sec t) %d)))", int64(tInternalToUnix))
	def("(declare-fun t_loff (Int) Int)")
	def("(declare-fun t_lname (Int) String)")
	def("(declare-fun t_ldate (Int) Int)")
	def(`(define-fun t_off ((t GoTime)) Int (let ((l (gt_loc t))) (ite ((_ is loc_fixed) l) (lf_off l) (ite ((_ is loc_local) l) (t_loff (t_unix t)) 0))))`)
	def(`(define-fun t_zname ((t GoTime)) String (let ((l (gt_loc t))) (ite ((_ is loc_fixed) l) (lf_name l) (ite ((_ is loc_local) l) (t_lname (t_unix t)) "UTC"))))`)
	// sec += offset and the conversion to absSeconds wrap as uint64 does.
	def("(define-fun t_abs ((t GoTime)) Int (t_u64 (+ (t_unix t) (t_off t) %d)))", int64(tUnixToAbsolute))
	def("(define-fun t_days ((abs Int)) Int (div abs %d))", tSecondsPerDay)

	// absDays.split: century, cyear and ayday, with Go's multiply and shift
	// for the divisions it saves (bits.Mul32).
	def("(define-fun t_d4 ((days Int)) Int (t_u64 (+ (* 4 days) 3)))")
	def("(define-fun t_cen ((days Int)) Int (div (t_d4 days) 146097))")
	def("(define-fun t_cd ((days Int)) Int (let ((x (mod (t_d4 days) 146097))) (+ (- x (mod x 4)) 3)))")
	def("(define-fun t_cyr ((days Int)) Int (div (* 2939745 (t_cd days)) %s))", two32)
	def("(define-fun t_ayd ((days Int)) Int (div (div (mod (* 2939745 (t_cd days)) %s) 2939745) 4))", two32)
	// absYday.split: the month counted from March, and the day of the month.
	def("(define-fun t_dd ((ayday Int)) Int (t_u32 (+ (* 2141 ayday) 197913)))")
	def("(define-fun t_amon ((ayday Int)) Int (div (t_dd ayday) 65536))")
	def("(define-fun t_mday ((ayday Int)) Int (+ 1 (div (mod (t_dd ayday) 65536) 2141)))")
	def("(define-fun t_jf ((ayday Int)) Int (ite (>= ayday %d) 1 0))", tMarchThruDecember)
	def("(define-fun t_year ((days Int)) Int (t_s64 (+ (* (t_cen days) 100) %d (t_cyr days) (t_jf (t_ayd days)))))", int64(-tAbsoluteYears))
	def("(define-fun t_month ((days Int)) Int (- (t_amon (t_ayd days)) (* 12 (t_jf (t_ayd days)))))")
	def("(define-fun t_day ((days Int)) Int (t_mday (t_ayd days)))")
	def("(define-fun t_leap ((days Int)) Int (let ((c (t_cen days)) (y (t_cyr days))) (ite (and (= (mod y 4) 0) (or (distinct y 0) (= (mod c 4) 0))) 1 0)))")
	// The 1-based day of the year: leap &^ janFeb is leap where janFeb is 0.
	def("(define-fun t_yday ((days Int)) Int (let ((a (t_ayd days))) (let ((jf (t_jf a))) (- (+ a 60 (ite (= jf 0) (t_leap days) 0)) (* 365 jf)))))")
	def("(define-fun t_wday ((days Int)) Int (mod (t_u64 (+ days 3)) 7))")
	def("(define-fun t_hour ((abs Int)) Int (div (mod abs %d) 3600))", tSecondsPerDay)
	def("(define-fun t_min ((abs Int)) Int (div (mod abs 3600) 60))")
	def("(define-fun t_sec ((abs Int)) Int (mod abs 60))")

	// dateToAbsDays: year is an int64, month a Month and day an int, any of
	// them out of range.
	def("(define-fun t_am0 ((month Int)) Int (t_u32 month))")
	def("(define-fun t_djf ((month Int)) Int (ite (< (t_am0 month) 3) 1 0))")
	def("(define-fun t_dam ((month Int)) Int (t_u32 (+ (t_am0 month) (* 12 (t_djf month)))))")
	def("(define-fun t_dy ((year Int) (month Int)) Int (t_u64 (+ (- year (t_djf month)) %d)))", int64(tAbsoluteYears))
	def("(define-fun t_dayd ((month Int)) Int (div (t_u32 (- (* 979 (t_dam month)) 2919)) 32))")
	def("(define-fun t_date2abs ((year Int) (month Int) (day Int)) Int (let ((y (t_dy year month))) " +
		"(t_u64 (+ (div (t_u64 (* 146097 (div y 100))) 4) (t_u32 (+ (div (* 1461 (mod y 100)) 4) (t_dayd month))) day -1))))")

	// norm(hi, lo, base): base is positive.
	def("(define-fun t_norm1 ((hi Int) (lo Int) (base Int)) TP (ite (< lo 0) " +
		"(let ((n (+ (div (- (- lo) 1) base) 1))) (tp (t_s64 (- hi n)) (t_s64 (+ lo (* n base))))) (tp hi lo)))")
	def("(define-fun t_norm2 ((p TP) (base Int)) TP (let ((hi (tp_a p)) (lo (tp_b p))) (ite (>= lo base) " +
		"(let ((n (div lo base))) (tp (t_s64 (+ hi n)) (t_s64 (- lo (* n base))))) p)))")
	def("(define-fun t_norm ((hi Int) (lo Int) (base Int)) TP (t_norm2 (t_norm1 hi lo base) base))")

	// Date(year, month, day, hour, min, sec, nsec, loc); loc is not nil.
	def("(define-fun t_zoff ((loc GoLoc) (unix Int)) Int (ite ((_ is loc_fixed) loc) (lf_off loc) (ite ((_ is loc_local) loc) (t_ldate unix) 0)))")
	def("(define-fun t_mk ((unix Int) (nsec Int) (loc GoLoc)) GoTime (gotime (t_s64 (+ unix %d)) nsec loc))", int64(tUnixToInternal))
	defs = append(defs, "(define-fun t_date ((year Int) (month Int) (day Int) (hour Int) (min Int) (sec Int) (nsec Int) (loc GoLoc)) GoTime "+
		"(let ((ym (t_norm year (t_s64 (- month 1)) 12))) "+
		"(let ((sn (t_norm sec nsec 1000000000))) "+
		"(let ((ms (t_norm min (tp_a sn) 60))) "+
		"(let ((hm (t_norm hour (tp_a ms) 60))) "+
		"(let ((dh (t_norm day (tp_a hm) 24))) "+
		fmt.Sprintf("(let ((unix (t_s64 (+ (* (t_date2abs (tp_a ym) (+ (tp_b ym) 1) (tp_a dh)) %d) (* (tp_b dh) 3600) (* (tp_b hm) 60) (tp_b ms) %d)))) ", tSecondsPerDay, int64(tAbsoluteToUnix))+
		"(t_mk (t_s64 (- unix (t_zoff loc unix))) (tp_b sn) loc))))))))")

	// Add: the nanoseconds carry into the seconds, which saturate. addSec
	// keeps s+d where it does not wrap, which is where (sum > s) == (d > 0),
	// and saturates where it does: above to 2^63-1, below to -(2^63-1).
	def("(define-fun t_addsec ((s Int) (d Int)) Int (let ((sum (+ s d))) (ite (> sum 9223372036854775807) 9223372036854775807 (ite (< sum (- 9223372036854775808)) (- 9223372036854775807) sum))))")
	def("(define-fun t_add ((t GoTime) (d Int)) GoTime (let ((dsec (t_quo d 1000000000)) (ns (+ (gt_nsec t) (t_rem d 1000000000)))) " +
		"(gotime (t_addsec (gt_sec t) (ite (>= ns 1000000000) (+ dsec 1) (ite (< ns 0) (- dsec 1) dsec))) " +
		"(ite (>= ns 1000000000) (- ns 1000000000) (ite (< ns 0) (+ ns 1000000000) ns)) (gt_loc t))))")
	def("(define-fun t_equal ((t GoTime) (u GoTime)) Bool (and (= (gt_sec t) (gt_sec u)) (= (gt_nsec t) (gt_nsec u))))")
	def("(define-fun t_before ((t GoTime) (u GoTime)) Bool (or (< (gt_sec t) (gt_sec u)) (and (= (gt_sec t) (gt_sec u)) (< (gt_nsec t) (gt_nsec u)))))")
	def("(define-fun t_cmp ((t GoTime) (u GoTime)) Int (ite (t_before t u) (- 1) (ite (t_before u t) 1 0)))")
	def("(define-fun t_sub ((t GoTime) (u GoTime)) Int (let ((d (t_s64 (+ (t_s64 (* (t_s64 (- (gt_sec t) (gt_sec u))) 1000000000)) (- (gt_nsec t) (gt_nsec u)))))) " +
		"(ite (t_equal (t_add u d) t) d (ite (t_before t u) (- 9223372036854775808) 9223372036854775807))))")
	// AddDate is Date(year+y, month+m, day+d, hour, min, sec, nsec, loc).
	// The clock and the nanoseconds are in range, so Date carries none of
	// them, and adds hour*3600 + min*60 + sec, which is abs mod 86400, to
	// the seconds of the day: written so, the solver need not take the
	// clock apart to put it back together.
	defs = append(defs, "(define-fun t_adddate ((t GoTime) (y Int) (m Int) (d Int)) GoTime (let ((abs (t_abs t)) (loc (gt_loc t))) (let ((days (t_days abs))) "+
		"(let ((ym (t_norm (t_s64 (+ (t_year days) y)) (t_s64 (- (t_s64 (+ (t_month days) m)) 1)) 12))) "+
		fmt.Sprintf("(let ((unix (t_s64 (+ (* (t_date2abs (tp_a ym) (+ (tp_b ym) 1) (t_s64 (+ (t_day days) d))) %d) (mod abs %d) %d)))) ", tSecondsPerDay, tSecondsPerDay, int64(tAbsoluteToUnix))+
		"(t_mk (t_s64 (- unix (t_zoff loc unix))) (gt_nsec t) loc))))))")

	// Unix(sec, nsec): Local.
	def("(define-fun t_ofunix ((sec Int) (nsec Int)) GoTime (ite (or (< nsec 0) (>= nsec 1000000000)) " +
		"(let ((n (t_quo nsec 1000000000))) (let ((s (t_s64 (+ sec n))) (ns (- nsec (* n 1000000000)))) " +
		"(ite (< ns 0) (t_mk (t_s64 (- s 1)) (+ ns 1000000000) loc_local) (t_mk s ns loc_local)))) " +
		"(t_mk sec nsec loc_local)))")
	def("(define-fun t_unixmilli ((t GoTime)) Int (t_s64 (+ (* (t_unix t) 1000) (div (gt_nsec t) 1000000))))")
	def("(define-fun t_unixmicro ((t GoTime)) Int (t_s64 (+ (* (t_unix t) 1000000) (div (gt_nsec t) 1000))))")
	def("(define-fun t_unixnano ((t GoTime)) Int (t_s64 (+ (* (t_unix t) 1000000000) (gt_nsec t))))")

	// div(t, d) of Truncate and Round, d > 0: the remainder of the time,
	// as a number of nanoseconds since year 1, by d.
	def("(define-fun t_divr ((t GoTime) (d Int)) Int (let ((neg (< (gt_sec t) 0))) " +
		"(let ((s0 (ite neg (t_s64 (- (gt_sec t))) (gt_sec t))) (n0 (ite neg (- (gt_nsec t)) (gt_nsec t)))) " +
		"(let ((sec (ite (< n0 0) (t_s64 (- s0 1)) s0)) (ns (ite (< n0 0) (+ n0 1000000000) n0))) " +
		"(let ((r (ite (and (< d 1000000000) (= (mod 1000000000 (* 2 d)) 0)) (mod ns d) " +
		"(ite (= (mod d 1000000000) 0) (t_s64 (+ (t_s64 (* (t_rem sec (div d 1000000000)) 1000000000)) ns)) " +
		"(mod (+ (* (t_u64 sec) 1000000000) ns) d))))) " +
		"(ite (and neg (distinct r 0)) (- d r) r))))))")
	def("(define-fun t_trunc ((t GoTime) (d Int)) GoTime (ite (<= d 0) t (t_add t (t_s64 (- (t_divr t d))))))")
	def("(define-fun t_round ((t GoTime) (d Int)) GoTime (ite (<= d 0) t (let ((r (t_divr t d))) (ite (< (* 2 r) d) (t_add t (t_s64 (- r))) (t_add t (t_s64 (- d r)))))))")

	// Duration's methods.
	def("(define-fun d_trunc ((d Int) (m Int)) Int (ite (<= m 0) d (t_s64 (- d (t_rem d m)))))")
	def("(define-fun d_round ((d Int) (m Int)) Int (ite (<= m 0) d (let ((r (t_rem d m))) (ite (< d 0) " +
		"(ite (< (* 2 (- r)) m) (t_s64 (+ d (- r))) (let ((d1 (t_s64 (+ (- d m) (- r))))) (ite (< d1 d) d1 (- 9223372036854775808)))) " +
		"(ite (< (* 2 r) m) (t_s64 (- d r)) (let ((d1 (t_s64 (- (+ d m) r)))) (ite (> d1 d) d1 9223372036854775807)))))))")
	def("(define-fun d_abs ((d Int)) Int (ite (>= d 0) d (ite (= d (- 9223372036854775808)) 9223372036854775807 (- d))))")

	// ISOWeek: the Thursday of the week, and its year and day of the year.
	def("(define-fun t_isothu ((days Int)) Int (t_u64 (+ days (- 4 (+ (t_wday (t_u64 (- days 1))) 1)))))")
	def("(define-fun t_isoyear ((days Int)) Int (t_year (t_isothu days)))")
	def("(define-fun t_isoweek ((days Int)) Int (+ (div (- (t_yday (t_isothu days)) 1) 7) 1))")

	// The RFC 3339 text of a time, as the bridge writes it: appendInt of the
	// year with a width of 4, and of the rest with 2.
	def(`(define-fun t_pad ((s String) (w Int)) String (ite (>= (str.len s) w) s (ite (= w 4) (str.++ (str.substr "000" 0 (- 4 (str.len s))) s) (str.++ "0" s))))`)
	def(`(define-fun t_itoa ((x Int) (w Int)) String (ite (< x 0) (str.++ "-" (t_pad (str.from_int (- x)) w)) (t_pad (str.from_int x) w)))`)
	def(`(define-fun t_rfc3339 ((t GoTime)) String (let ((abs (t_abs t)) (off (t_off t))) (let ((days (t_days abs))) ` +
		`(str.++ (t_itoa (t_year days) 4) "-" (t_itoa (t_month days) 2) "-" (t_itoa (t_day days) 2) "T" ` +
		`(t_itoa (t_hour abs) 2) ":" (t_itoa (t_min abs) 2) ":" (t_itoa (t_sec abs) 2) ` +
		`(ite (= off 0) "Z" (let ((z (t_quo off 60))) (str.++ (ite (< z 0) "-" "+") (t_itoa (t_quo (ite (< z 0) (- z) z) 60) 2) ":" (t_itoa (mod (ite (< z 0) (- z) z) 60) 2))))))))`)
	return defs
}

// timeScript is the datatypes and the library, for a script of its own.
func timeScript() string {
	return strings.Join(append(append([]string{}, timeDatatypes...), timeLibrary()...), "\n")
}
