---
title: A loop over a Go map gives a different order each run, so sort it before the result reaches anyone
status: current
updated: 2026-12-15
applies_to:
  - internal/config/config.go
  - internal/check/rules.go
symptoms:
  - the same andon.yaml gives a different error on a second run
  - andon check lists the same problems in a different order each time
  - a test that checks the first error passes sometimes
verified_by: 'config_test.go TestEachMissingSettingIsNamedSoThePersonCanFixIt'
---

# Sort a map's keys before its order reaches a message

**The lesson.** Go randomises map iteration order on purpose. Before a loop
over a map decides which error to report first, or the order of a list
someone reads, range over `slices.Sorted(maps.Keys(m))` instead of `m`.
Only a loop that fills another map, or sums, may use the map's own order.

**Why it bites.** It looks fine with one entry, which is what most tests
use. `Validate` named a different bad role from run to run, and `andon check`
listed unknown spec citations in a new order each time. Neither showed up
until a test put several entries in the map and ran the check repeatedly.
