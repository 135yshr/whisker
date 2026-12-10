package formatter

import (
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

func TestFormatGenericsWhisker(t *testing.T) {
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
	if got := plainIn(dialect.Whisker, messy, "t.wsk"); got != in {
		t.Errorf("got:\n%s\nwant:\n%s", got, in)
	}
	if again := plainIn(dialect.Whisker, in, "t.wsk"); again != in {
		t.Errorf("not stable:\n%s", again)
	}
}
