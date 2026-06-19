# open-vKVM

open-vKVM is a local-first virtual KVM and rescue tool for bare-metal Linux hosts.

The Stage 1 local MVP runs a privileged host agent, starts temporary QEMU/KVM rescue sessions, attaches selected disks read-only by default, and prints native VNC plus browser console access details.

## Safety Defaults

- Disk passthrough is read-only unless writable mode is explicitly requested.
- `--disk` attaches disks read-only.
- `--writable-disk` is the explicit opt-in for writable disk passthrough.
- Writable mode is rejected for mounted disks, active swap, active root/system disks, and devices with unsafe holder relationships.
- Root disk repair from an active host OS is not supported by the local MVP.
- NIC passthrough is not part of the local MVP.

## Build

```bash
go test ./...
go build ./cmd/open-vkvm ./cmd/open-vkvm-agent
```

## Local Use

Start the agent:

```bash
sudo ./open-vkvm-agent --socket /run/open-vkvm/agent.sock --state-dir /run/open-vkvm/sessions
```

List inventory:

```bash
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock inventory
```

Create a read-only rescue session:

```bash
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock session create --rescue-image /path/to/rescue.iso --disk /dev/sdb --ttl 3600
```

Create a writable rescue session only when you explicitly want writable passthrough:

```bash
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock session create --rescue-image /path/to/rescue.iso --writable-disk /dev/sdb --ttl 3600
```

Stop a session:

```bash
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock session stop sess-example
```
