# Deploy

Container image: `ghcr.io/openpak/open-crossing` (multi-arch `linux/amd64`, `linux/arm64` built by `.github/workflows/release.yml` on `main` pushes and `v*.*.*` tags).

## Prerequisites

1. PostgreSQL role `open_crossing` owning database `open_crossing` (`open-crossing` creates and migrates its own schema on start under an advisory lock).
2. `nx-baas` running `v0.64.0+` exposing `GET /internal/acbaa/catalog` and `GET /internal/acbaa/blobs/{design|resort}/{id}/{part}` on `:20070` with `NX_INTERNAL_KEY`.
3. `openpak-website` SSO client `opencrossing` enabled via `SSO_CLIENT_OPENCROSSING_SECRET`.
4. `openpak-hostnet-bridge` entry mapping `127.0.0.1:20163` -> `openpak-open-crossing:20163`, plus Cloudflare Zero Trust Public Hostname `crossing.openpak.org` -> `http://127.0.0.1:20163`.

## Production unit

Runs as rootless Podman quadlet `openpak-open-crossing.container` on `openpak.network` (`IP=10.89.2.228`, `Annotation=run.oci.keyring=false`), reaching `openpak-nx-baas:20070` and `openpak-website:20010` directly on `openpak.network`. Internal account erasure listens on `:9099` (`ACCOUNT_ERASE_KEY`) on `openpak.network` only.
