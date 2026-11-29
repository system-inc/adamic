# Follow-up under the amended ruling

Main bb92848e32a796a5cc8c7f0a915d12512fef7bee.
Head c5299a8d3d73a6a95abd90004d0d64be2b8c4db8 is one commit on main, pushed to
typescript/filter-narrowing-copy-3. The previous archive records the existing
JSON conversion unit reaching its next predicate prerequisite. The amended
ruling sets the acceptance bar at zero newly stopping units in both complete
census passes.

Both whole applies completed. The factory full-mode pair found zero newly
stopping, zero cleared, and one moved unit. The first stop in
getImportedHelpers moved from filter overload 5 to the predicate target
UnscopedEmitHelper in filterNarrowedOptional. The factory comparison lists
the exact positions and diagnostics.

The initial head directory run was terminated after the four concurrent
census processes reached the workspace memory limit. Its stream lacks a
completion record and is excluded from the comparison. The retry waits for
the entry verdict before starting.

The baseline directory run was also interrupted after sustained memory reclaim
at the 16 GiB cgroup limit. Both directory retries wait for entry to finish
and pass. Neither interrupted stream supplies a census verdict.

The kernel killed the head entry run at the 16 GiB cgroup limit after about
115 minutes elapsed. The exit was 137. The archived stream contains the
checker-clean entry header and lacks a completion record. No entry comparison
can be graded from it. The baseline entry continued by itself.

The baseline entry run completed with all 82 checker-reached source files.
The candidate retry runs by itself with GOMAXPROCS=3, GOMEMLIMIT=12GiB, and
per-unit timings. Directory sides are also queued serially and depend on a
passing entry pair.
