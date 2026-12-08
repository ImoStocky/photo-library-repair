# Chapter 18: Apply / materialize (S8)

**Read when:** changing materialization, `--move`, rename ordering, or
result reports.

**Names:** **materialize** is the product verb (plan → files in
`--target`, on demand). **apply** is the CLI command and Go package for
that same step. The former doc name *amalgamate* was renamed to
*materialize* (2026-11-04); the CLI command name is not renamed. Sources
and the SQLite library are not consumed.

**Status:** Partial — copy + `--move` + EXIF write + `report.json`; no
rename-vacate. Old-draft rename/commit actions are optional later.

## Responsibility

Materialize the plan: copy (or move) pixel files into the target
directory, write chosen metadata onto the copies, emit report. I/O.

## Spec summary

- Copy pixel source → `RESULT/stored_name`, then write capture/GPS/camera
  (and fill-in tags).
- `--move` relocates pixel source only.
- **new** refuses overwrite; **updated** overwrites; **renamed** moves
  existing library file (vacate / park-and-swap for cycles).
- Conflict never blocks materialize: conflict groups are copied
  best-effort (no merged EXIF winner set), the reason lands in the report.

## Target package

`internal/apply` — `Apply(ctx, store, resultDir, move, dryRun)`,
`placeInOrder` for rename vacates.

## Current package

`internal/apply.Apply(store, Options)`:

- Options: target dir, dry-run, no-exif, move, EXIF engine.
- Copies planned pixel images; unique-name helper on collision.
- Writes EXIF via the full-data engine (built-in writer as fallback).
- `Move` deletes the source file once its copy is fully in place. Duplicates
  inside a group and skipped conflict groups stay; a failed removal is
  reported (both files remain); a true dest == src is never followed by a
  deletion (same-file guard).
- Conflict groups are never dropped: they materialize as a plain copy,
  and `report.json` records why the plan is only best effort.
- Writes `report.json` into the target after a non-dry-run: run summary
  (files, counts, errors) plus every group's plan.
- No rename-vacate graph.

## Pseudocode (target)

```go
func Apply(ctx context.Context, s *Store, resultDir string, move, dryRun bool) error {
    plan := s.committedPlan()
    prefixAgainstExistingFiles(plan, resultDir)
    for _, p := range placeInOrder(plan, resultDir) {
        switch p.Action {
        case "untouched": continue
        case "new":       /* refuse if exists; transfer */
        case "renamed":   /* renameWithVacate */
        case "updated":   /* transfer if pixels changed */
        }
        writeChosenMeta(dest, p)
    }
    writeReport(resultDir, plan)
}
```

## CLI

```text
plr apply --target DIR [--dry-run] [--no-exif] [--move] [--db PATH]
          [--filter-rules PATH] [--offset-rules PATH] [--denied-dir PATH]
```

`--offset-rules` overlays effective capture EXIF for apply-time filter
matching only; plan capture written onto copies comes from `groups` (run
`plr plan --offset-rules` so those rows hold the corrected times). Raw
`images.exif_*` are never mutated. See [chapter 01](chapter-01-goals-and-status.md#capture-time-offset-non-persistent).

Product verb: **materialize** (the CLI stays `plr apply`; *amalgamate*
was the old doc name, renamed 2026-11-04). `plr build` runs
scan → group → plan → apply.
