# Changelog

All notable changes to `tusk-framework/tusk-engine` are documented in this file.

## [0.3.5] - 2026-12-07

### Security & Fixed
- **Release Catalog (`#53`)**: updated the archived PHP 8.3.35 Windows artifact URL in `release/toolchain-catalog.payload.json` to `downloads.php.net` and moved `.superpowers/sdd` reports under `docs/superpowers/sdd`.
- **Cross-Platform & Container Hardening (`#52`)**: improved cross-platform runtime support, downloader redirect handling, command quoting, and `Dockerfile` hardening (`#49`, `#50`).
- **P0 Security Hardening (`#51`)**: hardened installers, script execution, bootstrap validation, and the local control server (`#46`, `#47`, `#48`).

## [0.3.4]

### Fixed
- Published Docker tags from detached release commits (`#45`) and automated signed toolchain catalog releases (`#43`, `#44`).
