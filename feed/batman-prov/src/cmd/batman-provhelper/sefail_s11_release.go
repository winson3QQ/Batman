//go:build prov_se && !prov_test

package main

// seFailS11: no test seam outside white-box builds; a file left at the seam's path is not looked at.
var seFailS11 func() bool

// armSEFail does nothing outside prov_test builds.
func armSEFail() {}
