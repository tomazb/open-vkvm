# open-vKVM Design

Date: 2026-06-19

## Purpose

open-vKVM is an open-source, local-first virtual KVM and rescue system for
bare-metal servers. The first release targets a single host where the operator
has root access. It creates a temporary QEMU/KVM rescue VM, boots a rescue ISO,
passes selected host disks into the VM read-only by default, and exposes both
native VNC and browser console access.

The project is not intended to clone Hetzner vKVM one-for-one. It should keep
the useful operational model of temporary remote rescue access while improving
safety and fidelity through explicit disk passthrough, clear write guards, and a
future path to policy-controlled NIC passthrough.

The architecture is local-first but provider-ready. A later control plane can
coordinate many host agents, issue short-lived customer sessions, and proxy
console access over a management network without rewriting the local agent.

## Goals

- Provide a local CLI and privileged host agent for temporary rescue sessions.
- Boot a rescue ISO in QEMU/KVM and attach selected host disks read-only by
  default.
- Require explicit opt-in for writable disk passthrough and reject unsafe write
  requests from an active host OS.
- Expose native VNC and browser console access with short-lived credentials.
- Use direct QEMU process management first behind an internal VM runner
  interface.
- Design a basic multi-host control plane for staged provider use.
- Design optional NIC passthrough as an advanced, policy-gated capability.

## Non-Goals

- Billing, quota plans, tenant self-service product UI, or customer lifecycle
  management.
- Full fleet scheduling or image distribution at provider scale.
- Writable repair of a live mounted root/system disk from the active host OS.
- Mandatory NIC passthrough in the first release.
- A libvirt dependency in the first implementation.

## Chosen Approach

The chosen design is a local agent with an optional control plane.

The local agent is the foundation. It owns host inventory, safety validation,
session state, QEMU lifecycle, console token generation, and cleanup. The CLI
uses the same agent API that a future provider control plane will use, so local
mode remains useful on its own while the project can grow into multi-host
operation.

Direct QEMU is the first VM runner backend. This keeps disk passthrough, VNC,
serial logs, and future VFIO/NIC passthrough behavior explicit. The runner is
still isolated behind an interface so a libvirt backend can be added later.

## Technology Baseline

The initial implementation uses Go.

Expected binaries:

- `open-vkvm`: CLI entrypoint.
- `open-vkvm-agent`: privileged host agent, which may also be exposed as a
  subcommand during early development.
- `open-vkvm-control-plane`: optional provider-mode service after the local MVP.

The target host platform is Linux with QEMU/KVM. The first implementation uses
direct QEMU process management and Linux host inventory sources. Cross-platform
support is out of scope.

## Components

### CLI

`open-vkvm` is the local operator entrypoint.

Responsibilities:

- Query host inventory from the agent.
- Create, inspect, and stop sessions.
- Select rescue images, disks, write mode, console mode, network mode, and TTL.
- Print native VNC connection details and browser console URLs.
- Surface validation failures with clear remediation guidance.

### Host Agent

The host agent is a privileged daemon running on each managed bare-metal host.

Responsibilities:

- Maintain live host inventory for disks, mounts, holders, NICs, KVM support,
  IOMMU support, and running sessions.
- Validate every session request against current host state and local policy.
- Generate session IDs, console credentials, browser tokens, and metadata.
- Create per-session state directories, logs, sockets, and QEMU configuration.
- Start, monitor, stop, and clean up QEMU processes.
- Enforce session TTLs and clean up stale resources after restarts.
- Emit structured audit logs.

In local mode, the CLI talks to the agent over a Unix socket with root/admin
access. Early development may support an embedded-agent execution path, but the
daemon boundary is the intended operational model.

### VM Runner

The VM runner converts a validated session spec into a running VM.

The first backend is direct QEMU. It supports:

- KVM acceleration when available.
- Rescue ISO boot.
- Native VNC listener with generated credentials.
- Serial console and QEMU logs.
- Read-only and policy-approved writable disk passthrough.
- Management-safe networking through user-mode NAT, tap, bridge, or macvtap
  depending on host configuration.

The runner interface must keep lifecycle operations small and explicit:
validate backend support, start session, stop session, inspect session, and
collect logs.

### Browser Console Proxy

The browser console is a token-aware web proxy around the native console
endpoint, using a noVNC-compatible flow or equivalent WebSocket bridge.

Responsibilities:

- Accept short-lived browser console tokens.
- Bind locally or to a management interface by default.
- Proxy to the session VNC endpoint.
- Deny expired or unknown tokens.
- Emit audit events for token creation and use.

### Optional Control Plane

The control plane is staged after the local MVP. It does not launch QEMU or make
final hardware decisions directly.

Responsibilities:

- Track host-agent registration, heartbeat, and coarse inventory.
- Accept provider/operator API requests for session leases.
- Select a target host or validate an explicitly requested host.
- Issue short-lived leases and console access routes.
- Proxy browser/VNC console traffic over a management network.
- Collect session and audit events from host agents.

The host agent remains the final authority before launch because it can inspect
fresh local hardware and mount state.

## Session Model

A session request describes operator intent:

- Rescue image path or image ID.
- Disk selection.
- Disk write mode: read-only by default, writable only when explicit.
- Console mode: native VNC, browser console, or both.
- Network mode: management-safe default, with optional advanced modes.
- TTL.
- Optional requested capabilities such as overlay disks or NIC passthrough.

The host agent expands the request into a validated session spec:

- Concrete block device paths and access mode.
- Resolved rescue image path and checksum metadata.
- Generated session ID and credentials.
- Console bind addresses and ports or sockets.
- QEMU runner configuration.
- Cleanup and expiry metadata.

## Local Session Lifecycle

1. The CLI asks the agent for current inventory.
2. The operator selects rescue image, disks, write mode, console mode, network
   mode, and TTL.
3. The agent validates KVM availability, rescue image readability, disk
   existence, mount state, holder relationships, write policy, console bind
   policy, and network policy.
4. The agent creates session state under runtime storage, including generated
   credentials, metadata, QEMU configuration, and log paths.
5. The VM runner starts QEMU.
6. The CLI prints native VNC details and browser console URL.
7. The agent monitors QEMU and session expiry.
8. The operator stops the session or the TTL expires.
9. The agent terminates QEMU, invalidates tokens, removes sockets, and records
   audit events.

Recommended local paths:

- Runtime state: `/run/open-vkvm/sessions/<session-id>/`
- Persistent agent state: `/var/lib/open-vkvm/`
- Logs: system journal plus optional files under `/var/log/open-vkvm/`

## Provider Session Lifecycle

Provider mode follows the same local lifecycle after a lease is created.

1. The control plane receives an operator or customer support request.
2. The control plane selects a host and creates a short-lived session lease.
3. The host agent receives the lease and validates it against live host state.
4. The host agent starts the session locally.
5. Console traffic flows through a management network proxy using short-lived
   credentials.
6. The host agent emits lifecycle and audit events back to the control plane.

The control plane must not trust stale inventory for safety decisions. A lease
can fail if the host agent observes a changed disk, mount, NIC, or policy state.

## Disk Passthrough and Write Safety

Disk passthrough is a first-class feature.

The agent inventories block devices with structured host data sources:

- `lsblk --json`
- `/sys/block`
- udev properties
- mount table data
- LVM, MD RAID, dm-crypt, and device-mapper holder relationships

The inventory model identifies:

- Whole disks and partitions.
- Root/system disks.
- Mounted filesystems.
- Swap devices.
- Removable devices.
- Device holders and slaves.
- Filesystem UUIDs and labels.

Default behavior is read-only passthrough. Writable passthrough requires an
explicit request and must pass safety policy.

In active-host mode, writable passthrough is allowed only when all of these are
true:

- The target device is not mounted.
- The target device is not the active root/system disk.
- The target device is not active swap.
- The target device is not claimed by LVM, MD RAID, dm-crypt, or another holder
  in a way that creates corruption risk.
- Local policy allows writable passthrough for that device class.

If the operator requests writable access to a live root/system disk, the agent
rejects the request and points to rescue takeover mode.

### Rescue Takeover

Rescue takeover is staged after the local MVP. It is the intended path for real
repair workflows that require writable access to the installed OS disk.

In rescue takeover, the host boots or transitions into a minimal controller
environment where the production OS is quiesced. The agent can then start a
rescue VM with writable disk passthrough because the installed OS is no longer
actively using the disk.

### Overlay Mode

Overlay mode is optional after MVP. In this mode, the agent attaches a temporary
overlay above a passed-through disk so writes are isolated. The operator can
discard the overlay or explicitly request a commit workflow. Commit behavior
must be conservative and treated as a separate safety-sensitive feature.

## Networking and NIC Passthrough

Default networking is management-safe. The rescue VM can use user-mode NAT,
tap/bridge, or macvtap depending on host configuration. The default must not
remove the production NIC from the host.

NIC passthrough is an explicit advanced capability. It is not required for the
first release.

NIC passthrough may be allowed only when all of these are true:

- IOMMU is enabled and usable.
- The NIC has a viable IOMMU group that does not include unsafe peer devices.
- The host has a separate management path that will remain reachable.
- Local or provider policy allows passthrough for the NIC, host, or pool.
- The operator explicitly requested passthrough.

The agent must reject NIC passthrough when it would remove the only reachable
management interface, violate IOMMU isolation, or conflict with provider network
policy.

In provider mode, console and control access use the management network by
default. Production NIC passthrough is opt-in per host or pool and must be
auditable because it can affect routing, abuse handling, MAC/IP expectations,
and customer isolation.

## Security and Access

The host agent is privileged. The security boundary is that callers submit
intent, while the agent validates hardware state and policy before doing
anything dangerous.

Local mode:

- Agent API is exposed over a Unix socket.
- Root/admin access is required by default.
- Native VNC binds to localhost or a configured management interface.
- Browser console tokens are short-lived.
- Sessions have enforced TTLs.

Provider mode:

- Host agents and the control plane use mutually authenticated communication.
- Session leases are short-lived.
- Console credentials are per-session and expire.
- Browser console proxy validates tokens before connecting to VNC.
- Long-lived unauthenticated VNC listeners are not allowed.

Secrets must not be written to world-readable files or logs. Session credentials
are generated per session and invalidated on stop, expiry, and cleanup.

## Audit Events

The agent emits structured audit events for:

- Inventory reads.
- Session create, start, stop, expiry, and failure.
- Disk write-mode decisions.
- Rejected safety checks.
- Console token creation and use.
- Control-plane lease decisions.
- NIC passthrough policy approvals and denials.
- Agent restart cleanup.

In local mode these events can be structured logs. In provider mode they are
also sent to the control plane.

## Error Handling

Validation errors must fail before QEMU starts whenever possible. Error messages
should include the failed check, the affected device or resource, and the safe
next action.

Runtime errors are handled by the agent:

- If QEMU exits early, mark the session failed and retain logs.
- If console proxy startup fails, stop QEMU unless native VNC was explicitly
  requested as sufficient.
- If cleanup partially fails, retry and mark remaining resources in session
  state.
- If the agent restarts, reconcile runtime state with running QEMU processes,
  expire stale tokens, and either reattach to known sessions or terminate
  orphaned sessions according to policy.
- If provider lease validation fails at the host, report the exact local
  validation reason to the control plane audit stream.

## Testing Strategy

Testing focuses on the host-safety boundary.

Unit tests cover:

- Disk inventory parsing.
- Mount and holder detection.
- Write-policy decisions.
- Session spec validation.
- QEMU argument generation.
- Token expiry.
- Lifecycle state transitions.

Integration tests use loopback disks, temporary files, and fake inventory
fixtures to verify disk selection without touching real devices. QEMU launch
tests can run without KVM acceleration when CI lacks `/dev/kvm`.

Hardware-dependent tests are opt-in and clearly marked:

- Real KVM acceleration.
- IOMMU detection.
- VFIO binding.
- NIC passthrough.
- Rescue takeover boot flow.

End-to-end local tests create a short-lived rescue session with a test image or
minimal boot artifact, attach a test disk read-only, expose VNC locally, stop
the session, and verify cleanup.

Provider-mode tests start with fake host agents and later add a real-agent test
environment.

## First Release Acceptance Criteria

The first release is accepted when it can:

- Create and stop a local rescue session from the CLI.
- Boot a rescue ISO under QEMU/KVM when KVM is available.
- Attach selected disks read-only by default.
- Reject unsafe writable disk requests from active-host mode.
- Expose native VNC and browser console access with generated credentials.
- Enforce TTL cleanup.
- Persist enough session metadata and logs for debugging.
- Emit structured audit events.

## Staged Roadmap

Stage 1: local MVP.

- CLI and host agent over Unix socket.
- Direct QEMU runner.
- Rescue ISO boot.
- Read-only disk passthrough by default.
- Explicit writable mode with active-host safety checks.
- Native VNC and browser console.
- TTL cleanup and structured logs.

Stage 2: local hardening.

- Better inventory coverage for LVM, MD RAID, dm-crypt, and unusual block
  topologies.
- Optional overlay mode.
- Agent restart reconciliation.
- Packaging and systemd unit.
- Expanded E2E tests.

Stage 3: provider foundation.

- Control-plane API.
- Host-agent registration and heartbeat.
- Session leases.
- Management-network console proxy.
- Control-plane audit collection.

Stage 4: advanced passthrough and takeover.

- Rescue takeover environment.
- IOMMU/VFIO inventory.
- Policy-gated NIC passthrough.
- Optional libvirt runner backend.
