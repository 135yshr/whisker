// Command meowconv rewrites a Meow program as Whisker: meowconv x.nyan > x.wsk.
package main

import (
	"fmt"
	"os"

	"github.com/135yshr/whisker/internal/meowconv"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: meowconv file.nyan")
		os.Exit(2)
	}
	src, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	out, err := meowconv.Convert(string(src), os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(out)
}
