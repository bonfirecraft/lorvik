# 0002: Shared database behind the Lorvik server

Status: amended 2026-12-10 to support server-side SQLite

## Context

The owner runs agents on several machines at once. A per-repo file store cannot coordinate claims between them, and a hosted SaaS is the planned destination.

## Decision

All clients use the `lorvikd` HTTP API. The server stores state in a local SQLite file by default. Operators can select PostgreSQL through `LORVIK_DATABASE_URL`.

## Consequences

A single local server can coordinate multiple clients without a separate database service. A deployment with multiple server hosts can share PostgreSQL. Both storage engines must implement the same server contracts for claims, leases, visibility, events and optimistic versioning.
