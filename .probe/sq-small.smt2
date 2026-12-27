; rlimit=50000000 -T:1860 -in
; square: n * n does not overflow
(set-logic QF_BV)
(declare-const n (_ BitVec 64))
(define-fun result () (_ BitVec 64) (bvmul n n))
(assert (and (bvsgt n (_ bv18446744073709505275 64)) (bvslt n (_ bv46341 64))))
(assert (bvsmulo n n))
(check-sat)
(get-value (n))

(get-info :rlimit)
