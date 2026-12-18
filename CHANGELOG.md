# Changelog — open-crossing

## v0.1.1 — 2026-12-18

- Polish OpenCrossing UX/UI (`openpak/prds#589`):
  - Replace generic `relay.svg` hero with a bespoke ACNH-themed island/leaf illustration (`hero-island.svg`), add compact headers on secondary pages, and stop forcing uppercase on the lookup placeholder.
  - Widen the card grid (`17.5rem` min), keep category badges (`Custom Design`, `Dream Island`, `Happy Home`, `Official`) on a single line with distinct color tints, add full-bleed 16:9 media headers (including a twilight placeholder for Dream Islands and checkered preview backdrop for Custom Designs), and move the full monospace code into a non-wrapping card footer with a one-click `Copy` button.
  - Switch the item detail page and reports page to the two-column Relay `.item-layout` / `.card` styles and upgrade empty states to dashed cards.

## v0.1.0 — 2026-12-18

- Initial release of OpenCrossing (`crossing.openpak.org`, `openpak/prds#589`):
  - Syncs Custom Designs (`MO-`/`MA-`), Dream Islands (`DA-`), and Happy Home Network showcases (`RA-`) from `nx-baas` (`GET /internal/acbaa/catalog`) into PostgreSQL with advisory-locked schema migrations.
  - Server-rendered HTML UI (`/`, `/browse`, `/lookup`, `/item/{code}`, `/item/{code}/image`, `/creator/{pid}`, `/library`, `/admin/reports`, `/healthz`) using Relay CSS tokens and OpenPak SSO PKCE S256 (`client="opencrossing"`), with OpenVerse ACNH community links.
  - Public read-only JSON API (`/api/v1/items`, `/api/v1/items/{code}`, `/api/v1/items/{code}/image`, `/api/v1/counts`) for the OpenPak Community app.
  - Internal account erasure endpoint on `:9099` (`DELETE /internal/accounts/{account_id}/data`).
