; rlimit=50000000 -T:1860 -in
; square: ensures result >= n
(set-logic QF_BV)
(declare-const n (_ BitVec 64))
(define-fun result () (_ BitVec 64) (bvmul n n))
(assert (and (bvsgt n (_ bv18446744073709505275 64)) (bvslt n (_ bv46341 64))))
(assert (not (bvsmulo n n)))
(assert (not (bvsge result n)))
(check-sat)
(get-value (n))

(get-info :rlimit)
