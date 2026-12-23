package formatter

import (
	"testing"
)

func TestFormatGenericsWhisker(t *testing.T) {
	t.Parallel()
	in := `type Pair[A, B] struct { first A, second B }

type Pred[T] = fn(T) Bool

fn id[T](x T) T { x }

fn mapOption[A, B](o Option[A], f fn(A) B) List[Option[B]] { [] }

fn maxOf[T ordered](a T, b T) Dict[Int] { {} }
`
	messy := `type Pair[A,B] struct { first A, second B }

type Pred[T]=fn(T) Bool

fn  id[T](x T)T { x }

fn mapOption[A,B](o Option[A],f fn(A)B) List[Option[B]] { [] }

fn maxOf[T  ordered](a T,b T) Dict[Int] { {} }
`
	if got := plain(messy, "t.wsk"); got != in {
		t.Errorf("got:\n%s\nwant:\n%s", got, in)
	}
	if again := plain(in, "t.wsk"); again != in {
		t.Errorf("not stable:\n%s", again)
	}
}
