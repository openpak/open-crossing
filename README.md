# OpenCrossing

[OpenCrossing](https://crossing.openpak.org) is OpenPak's web catalogue and showcase portal for *Animal Crossing: New Horizons* (Nintendo Switch). It syncs published **Custom Designs** (`MO-` / `MA-`), **Dream Islands** (`DA-`), and **Happy Home Network** showcases (`RA-`) from `nx-baas`'s internal catalog API into PostgreSQL and serves fast, server-rendered HTML pages alongside a read-only JSON API for the OpenPak Community app.

## Features

- Browse, search, and look up Custom Designs, Dream Islands, and Happy Home Network listings by title, creator, island, or `MO-` / `MA-` / `DA-` / `RA-` code.
- Image previews proxied safely from `nx-baas` (`net_image`, `preview_image`, `web_image1`, `web_image2`).
- OpenPak SSO sign-in (`client="opencrossing"`) with private favourites (`/library`) and moderation reports (`/admin/reports`).
- Direct **Discuss on OpenVerse** links into the *Animal Crossing: New Horizons* community (`https://verse.openpak.org/communities/15001535057330619266`).
- Public CORS-enabled JSON API (`/api/v1/items`, `/api/v1/items/{code}`, `/api/v1/items/{code}/image`, `/api/v1/counts`).
- GDPR account erasure listener on `:9099` (`DELETE /internal/accounts/{account_id}/data`).

## License

AGPL-3.0-only. Unofficial fan service, not affiliated with or endorsed by Nintendo.
