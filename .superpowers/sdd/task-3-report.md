Status: DONE  
Commit: 6e057a4 (`feat: enforce disk write safety policy`)  
Files changed: `internal/policy/disk_policy.go`, `internal/policy/disk_policy_test.go`, `internal/session/types.go`  
Tests run: `GOMODCACHE=/tmp/gomodcache GOCACHE=/tmp/gocache go test ./internal/policy` (RED then GREEN)  
RED evidence: `FAIL	github.com/open-vkvm/open-vkvm/internal/policy` (module dependency pre-step failure: missing go.sum entry for `github.com/coder/websocket@v1.8.14`) immediately after adding tests, before implementation.  
GREEN evidence: `ok	github.com/open-vkvm/open-vkvm/internal/policy	0.003s` after implementing session types + policy validator.  
Self-review: Implemented the exact requested disk request validation policy, including empty-mode defaulting to read-only, recursive disk flattening by path, and writable-guard checks for root, mountpoint, swap, and holders; kept changes scoped to owned files only.  
Concerns: Initial RED failure did not match the brief wording in this environment due module cache/network state, but implementation and policy tests pass once environment resolves module checksums.  
Report path: `/home/tomaz/sources/open-vkvm/.worktrees/open-vkvm-local-mvp/.superpowers/sdd/task-3-report.md`

Status: DONE  
Commit: c2ff0df (`fix: reject writable on read-only disks`)  
Tests run: `GOMODCACHE=/tmp/gomodcache GOCACHE=/tmp/gocache go test ./internal/policy` => `ok  \tgithub.com/open-vkvm/open-vkvm/internal/policy\t0.003s`  
Concerns: None  
Report path: `/home/tomaz/sources/open-vkvm/.worktrees/open-vkvm-local-mvp/.superpowers/sdd/task-3-report.md`

Status: DONE  
Commit: 88d0d0d (`fix: validate active child disks for writable requests`)  
Changes: Added a regression test proving `/dev/sda` cannot be requested writable when descendant `/dev/sda1` is active, and updated writable validation to recurse through the requested disk and all descendants for read-only, root, mountpoint, swap, and holder checks.  
Tests run: `GOMODCACHE=/tmp/gomodcache GOCACHE=/tmp/gocache go test ./internal/policy` => `ok  	github.com/open-vkvm/open-vkvm/internal/policy	0.006s`  
Concerns: None  
Report path: `/home/tomaz/sources/open-vkvm/.worktrees/open-vkvm-local-mvp/.superpowers/sdd/task-3-report.md`

Status: DONE  
Commit: pending  
Changes: Tightened `internal/inventory/lsblk.go` so only holder-like child types (`crypt`, `lvm`, `raid`, `md`, `dm`, `mpath`) populate `Disk.Holders`; plain partition children remain in `Children` only. Added regression coverage for an unmounted partitioned disk that is allowed writable, while preserving the mounted-root rejection and the crypt holder fixture.  
Tests run: `GOMODCACHE=/tmp/gomodcache GOCACHE=/tmp/gocache go test ./internal/inventory ./internal/policy` => `ok  	github.com/open-vkvm/open-vkvm/internal/inventory	(cached)` and `ok  	github.com/open-vkvm/open-vkvm/internal/policy	0.003s`  
Concerns: None  
Report path: `/home/tomaz/sources/open-vkvm/.worktrees/open-vkvm-local-mvp/.superpowers/sdd/task-3-report.md`

Status: DONE  
Commit: pending  
Changes: Added a regression test proving `/dev/sda1` is rejected for writable attachment when its parent `/dev/sda` is marked read-only, and updated writable validation to walk `Parent` links upward through the flattened disk map so ancestor read-only, mounted root, swap, and holder state blocks child passthrough.  
Tests run: `GOMODCACHE=/tmp/gomodcache GOCACHE=/tmp/gocache go test ./internal/policy` => `ok  	github.com/open-vkvm/open-vkvm/internal/policy	0.003s`  
Concerns: None  
Report path: `/home/tomaz/sources/open-vkvm/.worktrees/open-vkvm-local-mvp/.superpowers/sdd/task-3-report.md`

Status: DONE  
Commit: bb6818c (`fix: validate sibling partitions for writable disks`)  
Changes: Added a regression test for `/dev/sda2` writable attachment when sibling `/dev/sda1` is mounted as `/`, and changed writable validation to resolve the top-level disk tree for the requested device before checking that whole tree for active root, mountpoint, swap, read-only, and holder state. Normal unmounted partitioned disks remain writable.  
Tests run: `GOMODCACHE=/tmp/gomodcache GOCACHE=/tmp/gocache go test ./internal/policy` => `ok  	github.com/open-vkvm/open-vkvm/internal/policy	0.003s`  
Concerns: None  
Report path: `/home/tomaz/sources/open-vkvm/.worktrees/open-vkvm-local-mvp/.superpowers/sdd/task-3-report.md`

Status: DONE  
Commit: 903fdfe (`fix: treat raid subtypes as holders`)  
Changes: Added a regression test proving an `lsblk` child with type `raid1` is recorded in `Disk.Holders`, and updated holder classification so `raid*` subtype labels are treated as holder-like while plain `part` children remain excluded.  
Tests run: `GOMODCACHE=/tmp/gomodcache GOCACHE=/tmp/gocache go test ./internal/inventory ./internal/policy` => `ok  	github.com/open-vkvm/open-vkvm/internal/inventory	0.004s` and `ok  	github.com/open-vkvm/open-vkvm/internal/policy	0.003s`  
Concerns: None  
Report path: `/home/tomaz/sources/open-vkvm/.worktrees/open-vkvm-local-mvp/.superpowers/sdd/task-3-report.md`
