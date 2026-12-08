# Chapter 01: Goals & current status

Read this first when picking up the project.

The **product heading** is the simpler Go tool from the OpenCode
“Library fix tool in go” brief — not the archived client/server draft.
[Chapters 02–06](chapter-02-semantics.md) retain the draft's semantics and
decisions — chapter 02 is the authoritative rule spec and the S-chapters
track each package. The draft's *architecture* (client/server, commit
model) is not the current target.

## Goals (current heading)

1. **Ingest metadata** — walk directories into a SQLite library (`scan`).
   Already-scanned dirs are skipped unless `--force`.
2. **Crunch** — exact `sha256` + perceptual-hash Hamming groups (`group`).
3. **Resolve collisions** — best pixels + earliest capture / GPS; hard
   conflicts left for later human/model review (`plan`).
4. **Materialize on demand** — copy planned images into a target dir and
   write merged EXIF onto the copies. Sources and the DB stay put.
5. **Grow the library incrementally** — scan more dirs into the same DB,
   re-group / re-plan, materialize again (`increment`).

One-shot: `build` = scan → group → plan → materialize.
Incremental: `increment` = the same pipeline into an existing library.

## Naming: `apply` and `materialize`

| Term | Meaning |
| --- | --- |
| **materialize** | Product verb: write the plan as files into `--target` |
| **apply** | CLI command / Go package name for the same step |

**The CLI stays `plr apply`.** Code and flags are `plr apply` /
`internal/apply`; the product verb was renamed from *amalgamate* to
*materialize* (2026-11-04).

`build` = full pipeline. It is not a synonym of materialize.

## Non-goals (for now)

- No client/server / gRPC / commit-log store (old draft).
- No image editing as the core path (optional Kronk upscale later).
- No multi-user ACL / face / scene ML in the core pipeline.

## What exists today (MVP)

```text
plr scan | group | plan | apply | offset | filter | build | increment | report | selftest
```

(`apply` ≡ materialize; see above.)

SQLite `plr.db`: `sources` / `images` / `groups`. Local CLI only.

| Step | Owner | Status |
| --- | --- | --- |
| Ingest | `internal/ingest` | Done — skip scanned dirs unless `--force` |
| Hash | `internal/phash`, `fingerprint` | Done — 16-byte DCT phash (czkawka-style) |
| Capture offset | `internal/offset` | Done — non-persistent YAML rules (`action: offset` + `by`, `action: timezone` + `zone`); `--offset-rules` on group/plan/apply/build; `plr offset` previews only; raw `images.exif_*` never mutated |
| Group | `internal/group.Aggregate` | Done — sha256 + Hamming CC |
| Plan / conflicts | `internal/group.ResolveGroup` | Done — rules per phase-5 brief; `Resolver` stub for Kronk |
| Metadata engine | `internal/exif` | Done — embedded ExifTool 13.59 (WebAssembly, pure Go): reads every available tag, writes merged facts, preserves all other tags; built-in minimal reader/writer as fallback |
| Materialize / apply | `internal/apply` | Done — copy + merged EXIF via the engine (all other tags preserved); `--move` deletes the source after a successful copy; writes `report.json`; apply-time `--filter-rules` evaluates library DB facts (not amalgamated outputs) |
| Filter location / timestamp runs | `internal/filter` | Done — rules may set `from` + `recursive`; `action: move` + `group_by_timestamp` clusters capture-time runs (default gap `7d`) into `subfolder_name` folders (conventional `YYYY-MM-DD`); undo with `plr filter --flatten` or re-`apply` to a fresh target |
| One-shot | `plr build` | Done |
| Incremental growth | `plr increment` | Done — scan + group + plan + apply into the existing DB; S6 partition (present/joined/new) + ambiguity → `ambiguous_merge` plan conflict; `--strict` optional pre-apply gate |
| Kronk conflict resolve | `internal/kronk` | Done — opt-in `plr plan --ai` (Kronk decision model); rules remain the default |

## Capture-time offset (non-persistent)

Camera clock / timezone repair for a batch. Rules live in YAML and are
reapplied each run — **`images.exif_*` stay as scanned**.

```text
plr group|plan|apply|build|increment --offset-rules PATH
plr offset --rules PATH [--explain]   # preview only; never writes the DB
```

| Action | Parameter | Effect on the effective view |
| --- | --- | --- |
| `offset` | `by: -2h` | Shift capture instant; wall clock moves; zone unchanged |
| `timezone` | `zone: "+09:00"` | Set zone only; wall unchanged (UTC instant reinterprets) |

First-match-wins. Empty capture is skipped (no invented times). Same rules
twice on the same raw row → same effective times (idempotent). Re-plan
without `--offset-rules` restores raw-derived `groups.capture_*`.

Example: [`offset-rules/example-camera-clock.yaml`](../offset-rules/example-camera-clock.yaml).
Package: `internal/offset`.

## Related

- Command materialize details: [chapter 18](chapter-18-apply.md)
- MVP bypasses: [`docs/mvp-gaps.md`](../docs/mvp-gaps.md)
- Old heavy design (archive): [`_archive/go-design-draft.md`](_archive/go-design-draft.md)
