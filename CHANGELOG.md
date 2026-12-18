# Changelog — open-crossing

## v0.1.0 — 2026-12-18

- Initial release of OpenCrossing (`crossing.openpak.org`, `openpak/prds#589`):
  - Syncs Custom Designs (`MO-`/`MA-`), Dream Islands (`DA-`), and Happy Home Network showcases (`RA-`) from `nx-baas` (`GET /internal/acbaa/catalog`) into PostgreSQL with advisory-locked schema migrations.
  - Server-rendered HTML UI (`/`, `/browse`, `/lookup`, `/item/{code}`, `/item/{code}/image`, `/creator/{pid}`, `/library`, `/admin/reports`, `/healthz`) using Relay CSS tokens and OpenPak SSO PKCE S256 (`client="opencrossing"`), with OpenVerse ACNH community links.
  - Public read-only JSON API (`/api/v1/items`, `/api/v1/items/{code}`, `/api/v1/items/{code}/image`, `/api/v1/counts`) for the OpenPak Community app.
  - Internal account erasure endpoint on `:9099` (`DELETE /internal/accounts/{account_id}/data`).
