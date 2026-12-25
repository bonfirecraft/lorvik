# Changelog

Every release has one section here, titled `## [X.Y.Z] - YYYY-MM-DD`. The release workflow publishes that section as the release notes and refuses a release without it (docs/requirements/release.md, section 2.5).

## [Unreleased]

- Local servers default to a SQLite file. Set `LORVIK_DATABASE_URL` to a PostgreSQL connection string to use PostgreSQL.
- First public release: the `lorvikd` server with its embedded dashboard, the `lorvik` CLI, and the agent skill.

## [0.1.0-rc.2] - 2026-12-20

- Updated Go module path, container image (`ghcr.io/bonfirecraft/lorvikd`), and repository references to `bonfirecraft`.
- Pinned shared GitHub Actions workflows to `bonfirecraft/.github@v2.0.0`.

## [0.1.0-rc.1] - 2026-12-06

- Trial prerelease of the first release: the `lorvikd` server with its embedded dashboard, the `lorvik` CLI, and the agent skill.
- Not for production: the database schema may still change before 0.1.0, and an upgrade may then need a fresh database.
