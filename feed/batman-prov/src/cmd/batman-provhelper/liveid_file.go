//go:build !prov_se

package main

// liveID of a file image: R's own node_id (fileNodeID).
func liveID(root string) func() (string, error) { return fileNodeID(root) }

// chipBuildWithoutBackend is false in a file build (see liveid_se.go).
const chipBuildWithoutBackend = false
