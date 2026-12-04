//go:build !prov_se

package main

// liveID of a file image: R's own node_id (fileNodeID).
func liveID(root string) func() (string, error) { return fileNodeID(root) }
