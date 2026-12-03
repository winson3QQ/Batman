package main

import (
	"fmt"
	"io"
)

// versionAnswer: #255 SL-7 — batman-slot's comparisons. Exactly two arguments; the answer is the rc (0 ge, 1 lt,
// 2 undecided) and the same as one word on stdout, so a caller can tell an answer from an older helper that does not
// know the flag (it also exits non-zero).
func versionAnswer(out io.Writer, args []string, cmp func(a, b string) int) int {
	if len(args) != 2 {
		fmt.Fprintln(out, "undecided: two arguments expected")
		return 2
	}
	switch cmp(args[0], args[1]) {
	case 0:
		fmt.Fprintln(out, "ge")
		return 0
	case 1:
		fmt.Fprintln(out, "lt")
		return 1
	}
	fmt.Fprintln(out, "undecided: not comparable")
	return 2
}
