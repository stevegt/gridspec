# Autonomous order-fulfillment exports

Each receipt directory retains a generated autonomous node and the exact
target-language role or service implementation it invokes. These files are
append-only and must not be removed or replaced without repository-owner
approval. Executable bytes remain content-addressed by the build record but
are not checked into Git. The nested Go module boundary keeps these mixed-
language archival directories out of the repository's ordinary `go test ./...`
package walk.
