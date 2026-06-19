# Local MVP Smoke Test

This procedure validates the local MVP without touching a real host disk.

## Prerequisites

- Linux host
- Go 1.24 or newer
- QEMU installed
- Root access for the agent socket and QEMU disk attachment

## Test Disk

Create a temporary loop-backed block device:

```bash
truncate -s 128M /tmp/open-vkvm-test-disk.raw
sudo losetup --find --show /tmp/open-vkvm-test-disk.raw
```

Save the printed loop device path, such as `/dev/loop7`, for the session command.

## Build

```bash
go test ./...
go build ./cmd/open-vkvm ./cmd/open-vkvm-agent
```

## Agent

```bash
sudo ./open-vkvm-agent --socket /run/open-vkvm/agent.sock --state-dir /run/open-vkvm/sessions
```

## Inventory

```bash
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock inventory
```

## Session

Use a known local rescue ISO path:

```bash
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock session create --rescue-image /path/to/rescue.iso --disk /dev/loop7 --ttl 300
```

Expected result:

- The CLI prints a session ID.
- The CLI prints a VNC endpoint and password.
- The CLI prints a browser console URL.
- The session metadata appears under `/run/open-vkvm/sessions`.
- The session log path in metadata points to a file under `/run/open-vkvm/logs`.

## Cleanup

```bash
SESSION_ID=sess-example
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock session stop "$SESSION_ID"
sudo losetup --detach /dev/loop7
rm -f /tmp/open-vkvm-test-disk.raw
```
