# Android / Andronix ARM64 artifact

This workflow cross-compiles the existing LAN peer validation example for Linux ARM64.
The build runs on GitHub Actions; no Go compiler or dependency build is required on the
Android/Andronix device.

## Artifact

The workflow publishes:

- `per-lan-peer-validation-linux-arm64`: static Linux ARM64 executable
- `SHA256SUMS`: SHA-256 checksum

The artifact is attached to the workflow run and retained for 30 days. It is not
committed to the Git repository.

## Download on the device

Download and extract the artifact from the successful GitHub Actions run, then:

```sh
chmod +x per-lan-peer-validation-linux-arm64
sha256sum -c SHA256SUMS
./per-lan-peer-validation-linux-arm64
```

The executable targets **Linux ARM64**, as used by the Andronix Ubuntu userspace.
It is not an Android APK and is not built with `GOOS=android`.

## Important scope and security limits

This is an experimental **LAN validation CLI**, built from
`examples/lan-peer-validation`. It is not a production PER node daemon and does
not include the web administration console.

The example's `ownerAuthenticator` accepts the literal actor name `owner`; it
is demonstration authentication, not secure remote owner authentication. Do not
expose this example as a public service or use it to protect valuable/private
entities. Its `serve` and `sync` modes are for controlled interoperability
experiments only.

A successful cross-build proves the artifact's target architecture and static ELF
linkage. It does not prove runtime compatibility with every Android kernel/PRoot
configuration, nor does it prove physical-device or Internet connectivity. Those
require execution and network tests on the actual devices.

## Reproducibility

The workflow uses the repository's Go 1.26.x toolchain, sets
`CGO_ENABLED=0`, `GOOS=linux`, and `GOARCH=arm64`, checks the ELF machine
type and rejects a dynamic ELF interpreter before publishing the artifact.
