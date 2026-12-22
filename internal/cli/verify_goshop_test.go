package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shopGo is the logic of a shop: the total of an order, with a discount
// over a threshold, and the first shelf that holds enough stock.
const shopGo = `package shop

// Total is the sum of the prices, less the discount once it is 10000 or more.
func Total(prices []int, discount int) int {
	total := 0
	for _, p := range prices {
		total += p
	}
	if total >= 10000 {
		total -= discount
	}
	return total
}

// Allocate is the first shelf that holds want or more, or -1.
func Allocate(stock []int, want int) int {
	for i, s := range stock {
		if s >= want {
			return i
		}
	}
	return -1
}
`

// shopApp states what the shop's Go does, of an order of two lines and of
// stock on shelves.
const shopApp = "import go \"example.com/app/shop\"\n\n" +
	"fn total(a Int, b Int, off Int) Int\n  requires a >= 0 && a < 100000 && b >= 0 && b < 100000 && off >= 0 && off <= 1000\n" +
	"  ensures result == (if a + b >= 10000 { a + b - off } else { a + b })\n  ensures result >= 0\n{\n  shop.total([a, b], off)\n}\n\n" +
	"fn allocate(stock List[Int], want Int) Int\n  requires len(stock) > 1 && stock[1] >= want\n  ensures result >= 0 && result <= 1\n{\n  shop.allocate(stock, want)\n}\n\n" +
	"print(total(6000, 5000, 500))\nprint(allocate([1, 5], 3))\n"

// check proves what the shop's Go does, the Go as it is (#118).
func TestCheckProvesTheShopsGo(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, shopApp)
	writeGuardFile(t, filepath.Dir(path), "shop/shop.go", shopGo)
	out, errs, code := checkIn(t, path)
	for _, want := range []string{
		"proved: total\n  reads Go: shop.Total (shop/shop.go:4)\n",
		"proved: allocate\n  reads Go: shop.Allocate (shop/shop.go:16)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if got, err := os.ReadFile(filepath.Join(filepath.Dir(path), "shop", "shop.go")); err != nil || string(got) != shopGo {
		t.Errorf("the Go changed: %v", err)
	}
	if code != 0 || t.Failed() {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A bug planted in the shop's Go, a shelf that holds just enough skipped, is
// a counterexample, and a run of the Go confirms it (#118).
func TestAPlantedBugInTheShopIsACounterexampleGoConfirms(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, shopApp)
	writeGuardFile(t, filepath.Dir(path), "shop/shop.go", strings.Replace(shopGo, "s >= want", "s > want", 1))
	out, errs, code := verifyIn(t, path)
	for _, want := range []string{
		"proved: total\n",
		"counterexample: allocate (stock = [",
		"  breaks: ensures result >= 0 && result <= 1\n",
		"confirmed by a run",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 || strings.Contains(out, "proved: allocate") || t.Failed() {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}
