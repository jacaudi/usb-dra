# CDI device node ownership from opaque config: implementation plan

**Spec:** [issue #34](https://github.com/jacaudi/usb-dra/issues/34) (problem, root cause, proposal,
behaviour and acceptance list; the approved design).

**Goal:** a claim or class can set `uid`, `gid` and `fileMode` on every device node the driver
injects, so a non-root pod can open its device. No config keeps today's spec byte for byte.

**Architecture:** the parameters type and its strict decoder live in `internal/usb` beside
`DriverName`, so the chart tests decode what the chart renders with the driver's own decoder. The
kubelet plugin picks the configs for each allocation result with
`resourceclaim.ConfigForResult` (request filtering, subrequests included), keeps this driver's
opaque entries, applies `FromClass` then `FromClaim` in list order field by field, and stores the
result on `preparedDevice`; `containerEdits` copies it onto every `DeviceNode`. The checkpoint
format does not change: the kubelet passes the claim, config included, on every Prepare.

**Tech stack:** Go 1.26, `k8s.io/api/resource/v1` and `k8s.io/dynamic-resource-allocation`
v0.34.13, CDI `specs-go` v1.1.1, `sigs.k8s.io/json` (strict decode), Helm chart with JSON schema.

## Global constraints

- TDD: every behaviour lands with a failing test first.
- No config: `TestWriteClaimSpecWithTTYs` and every other existing test pass unchanged.
- Invalid config fails Prepare with an error naming the request, the source and the field; no CDI
  spec and no checkpoint entry are written.
- `task ci` passes (tools absent from the host are reported, not installed).

## Task 1: Parameters type and strict decoder (`internal/usb/deviceconfig.go`)

- `DecodeDeviceNodeConfig(raw []byte) (DeviceNodeConfig, error)`: apiVersion
  `usb.jacaudi.dev/v1alpha1` and kind `DeviceNodeConfig` only; unknown and duplicate fields rejected
  (case-sensitive); `uid`/`gid` in 0..4294967294 (4294967295 is chown's no-change value); `fileMode` in 0..0777, so setuid, setgid and
  sticky are rejected.
- `DeviceNodeConfig.Overlay(other)`: fields `other` sets replace this one's.
- Tests: `TestDecodeDeviceNodeConfig` (table: valid, partial, each rejection), `TestDeviceNodeConfigOverlay`.

## Task 2: Select and merge configs per device (`cmd/usb-dra-kubeletplugin/config.go`)

- `nodeConfigFor(driverName, configs, request) (usb.DeviceNodeConfig, error)`.
- Tests: `TestNodeConfigFor*` for request filtering (plain, subrequest, other request, empty
  requests), other drivers ignored, class then claim, list order within a source, error context.

## Task 3: CDI output and Prepare wiring (`cdi.go`, `driver.go`)

- `preparedDevice.Node`, copied onto the USB node, each tty and each alias.
- Tests: `TestWriteClaimSpecWithDeviceNodeConfig`, `TestPrepareAppliesDeviceNodeConfig`,
  `TestPrepareRejectsInvalidDeviceNodeConfig`, `TestPreparedSpecUnchangedAfterRestart`.

## Task 4: Chart

- `deviceClasses.<key>.config` (`uid`, `gid`, `fileMode`; schema-validated) rendered as one opaque
  `DeviceClass.spec.config` entry.
- Tests: `TestChartDeviceClassConfig` (decoded with `DecodeDeviceNodeConfig`), schema rejections.

## Task 5: Docs and examples

- README section, `docs/ttys-and-aliases.md`, `docs/configuration.md`, `CLAUDE.md` invariant 4,
  `examples/nonroot-tty.yaml` (claim with uid 1000, gid 1000, fileMode 0660 and a `runAsUser: 1000`
  pod), guarded by a test that decodes its parameters.

## Review focus

- YAML `0660` is octal only in YAML 1.1 (Kubernetes and Helm parse it as 432); JSON needs 432
  (Task 1, Task 4 tests use both forms).
- A subrequest result `lora/primary` must match a config for `lora` (Task 2).
- An unset field in a later config must not clear an earlier one (Task 1 overlay test).
