//go:build test463

package ckeys

// Trace: docs/design/463-trace.md §8 X5. Design: docs/design/463-address-plan-design-v3.md §1 (permanent limit: the
// claim, the re-pick and the derivation never probe — no ping, no ARP, no broadcast — before deciding; adding a probe
// would add the missing element of patent US 8116336's claims).
// A guard: it passes on main 970a2e91 (ckeys has no network code at all). Negative control (mutation): add a
// net.Dial / net.ListenPacket / a raw socket call to any non-test file of ckeys -> this test FAILS.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddressCodeNeverProbes(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no source files found (%v): a guard that checks nothing must not pass", err)
	}
	banned := map[string]bool{"Dial": true, "DialTimeout": true, "DialUDP": true, "DialIP": true, "Listen": true,
		"ListenPacket": true, "ListenUDP": true, "ListenIP": true, "ListenMulticastUDP": true, "Socket": true}
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		fs := token.NewFileSet()
		af, err := parser.ParseFile(fs, f, src, parser.ImportsOnly|parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range af.Imports {
			p := strings.Trim(im.Path.Value, `"`)
			// os/exec (RealUCI runs the uci binary) and syscall (file modes in files.go) are used for local work; the
			// network is reached only through the calls checked below or golang.org/x/net
			if strings.HasPrefix(p, "golang.org/x/net/") {
				t.Errorf("%s imports %s: the address code must not reach the network", f, p)
			}
		}
		full, err := parser.ParseFile(fs, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(full, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && (id.Name == "net" || id.Name == "syscall") && banned[sel.Sel.Name] {
					t.Errorf("%s: %s.%s — the address code must never probe the network", fs.Position(sel.Pos()), id.Name, sel.Sel.Name)
				}
			}
			return true
		})
		checked++
	}
	if checked == 0 {
		t.Fatal("no non-test file checked")
	}
}
