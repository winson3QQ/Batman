// fixapp is the Go program in the #108 SBOM fixture: one main module, one
// required module (replaced by ./fixdep) and the standard library, so the
// generator's Go program, Go module and Go stdlib components each have an entry.
package main

import (
	"fmt"

	"example.com/fixdep"
)

func main() { fmt.Println(fixdep.Name()) }
