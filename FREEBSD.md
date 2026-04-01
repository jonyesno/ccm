# FreeBSD Support

Tracking document for the FreeBSD provider implementation.

## Decisions

### D1 — Downgrade not supported by `pkg`

**Question**: `pkg` has no native downgrade mechanism. Should we error cleanly or pass the version string and let `pkg` fail naturally?

**Decision**: Error cleanly in the `Downgrade()` method with an explicit message that downgrades are not supported by the `pkg` provider. Users should use `ensure: present` and manage version via repo configuration if needed.

---

### D2 — Unset `sysrc` variable treated as disabled

**Question**: When a service has never been explicitly enabled in `/etc/rc.conf`, `sysrc -n <name>_enable` exits non-zero with an error. Should unset be treated as disabled or should we inspect the rc script's built-in default?

**Decision**: Treat unset (non-zero exit from `sysrc`) as disabled. This is the conservative, safe interpretation and matches what most tooling does.

---

### D3 — Non-zero `service status` exit code means not running

**Question**: `service status` exit codes vary slightly between rc scripts. Should we only treat exit 0 as running and everything else as stopped?

**Decision**: Yes — exit 0 means running, any non-zero exit code means not running. This is the universal convention for FreeBSD rc scripts.

---

### D4 — Trust local `pkg` repo cache for latest-version queries

**Question**: `pkg rquery` queries the local repo catalog cache. Should we run `pkg update` first (slow, network) or trust the cache?

**Decision**: Trust local cache. Do not run `pkg update` automatically — this matches how the `apt` provider trusts `apt-cache` without running `apt-get update`. Emit a `Debug`-level log note when querying latest so operators are aware the result reflects the local cache state.

---

### D5 — Poll after `service start` and `service restart`

**Question**: FreeBSD rc scripts return as soon as the process is spawned, before the daemon is guaranteed to be listening. An immediate `service status` check after `start` can return not-running, causing CCM to report failure even when the service comes up fine.

**Decision**: After a successful `service start` or `service restart`, the FreeBSD provider polls `service status` every 500ms for up to 10 seconds, returning as soon as running is confirmed. If the timeout is reached without the service coming up, a clear error is returned. Observed with apache24, which takes ~1 second to be running after start returns.

## Implementation Notes

### Binary deployment

The `ccm` binary is dynamically linked against FreeBSD base system libraries only (`libc.so.7`, `libthr.so.3`, `libsys.so.7`). It can be copied to any FreeBSD machine and run without installing Go or any additional packages. Runtime dependencies (`pkg`, `service`, `sysrc`) are all FreeBSD base system components.

### Build

```sh
go build -o ccm ./cmd
```

### Service name normalisation

The FreeBSD service provider converts service names to rc.conf variable names by replacing hyphens with underscores and appending `_enable`. For example `php-fpm` becomes `php_fpm_enable`. This is handled by the unexported `rcVarName()` helper in `freebsd.go`.

### Config directory

On FreeBSD, `model.NewFactsConfig()` defaults `SystemConfigDirectory` to `/usr/local/etc/choria/ccm` rather than `/etc/choria/ccm`, following FreeBSD conventions for third-party software.

## Files

| File | Notes |
|------|-------|
| `resources/package/pkg/pkg.go` | `pkg` provider: install, upgrade, uninstall, status, version compare; downgrade errors cleanly (D1) |
| `resources/package/pkg/factory.go` | Detects via `pkg` in PATH |
| `resources/package/pkg/pkg_test.go` | Ginkgo tests with mock runner |
| `resources/package/pkg/testdata/` | CLI output fixtures |
| `resources/service/freebsd/freebsd.go` | rc.d provider via `service(8)` and `sysrc(8)`; polls after start/restart (D5) |
| `resources/service/freebsd/factory.go` | Detects via `service` and `sysrc` in PATH |
| `resources/service/freebsd/freebsd_test.go` | Ginkgo tests including timeout/retry behaviour |
| `resources/service/freebsd/testdata/` | CLI output fixtures |
| `resources/package/package.go` | Added `pkg.Register()` to `init()` |
| `resources/service/service.go` | Added `freebsd.Register()` to `init()` |
| `model/facts.go` | `SystemConfigDirectory` defaults to `/usr/local/etc/choria/ccm` on FreeBSD |
| `examples/apache24-freebsd.yaml` | Example manifest: install and start apache24 |
