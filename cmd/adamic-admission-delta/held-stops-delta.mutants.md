# The delta's held stops: mutants

The delta passes a newly accepted program as a held stop by the agreement mode's own function, heldStopList.holds in held_stop_list.go, with bothStop in held.go: both backends exit 70 with the held-stop row's exact stderr, print the start of what Node printed, and Node runs to the end (#ga8cxre, Adamic's ruling). Each mutant is one edit to one of those files, a patch here, red at its one subtest of TestDeltaFailsARunNoHeldStopHolds, which runs the whole command over a program head newly accepts.

| Mutant | Edit | Patch | Red | Run |
|---|---|---|---|---|
| stderr-match-dropped | The stderr match dropped: a both-stop at a listed path is held whatever the backends' stderr, so a row one byte off its stop passes it. | `cmd/adamic-admission-delta/mutants/held-stops/stderr-match-dropped.patch` | `TestDeltaFailsARunNoHeldStopHolds/stderr_one_byte_off` | `source cloud/sandboxed-job.sh && go test -count=1 -run '^TestDeltaFailsARunNoHeldStopHolds$/^stderr_one_byte_off$' ./cmd/adamic-admission-delta/` |
| prefix-dropped | The prefix check dropped: backends that print a line Node never printed before they stop are held. | `cmd/adamic-admission-delta/mutants/held-stops/prefix-dropped.patch` | `TestDeltaFailsARunNoHeldStopHolds/stdout_not_a_prefix` | `source cloud/sandboxed-job.sh && go test -count=1 -run '^TestDeltaFailsARunNoHeldStopHolds$/^stdout_not_a_prefix$' ./cmd/adamic-admission-delta/` |
