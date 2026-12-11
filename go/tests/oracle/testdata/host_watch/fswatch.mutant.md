Mutant evidence for the fs.watch fixtures and the harness files they touch (#j71fn59).

Each fixture does its file system work before the loop runs, so Node and both backends read the
same inotify queue, and each uses one watcher, since Node doesn't define the order across watchers
in one turn. library_node_watch_test.go holds each to Node on native under ASan and UBSan with an
explicit environment, and on the JavaScript backend. The same fixtures run in the ordinary native,
JavaScript, gob and counted families. recursive.a, view_other_event.a and view_after_close.a aren't
among them: Node goes on in each, watching recursively or keeping the listener, and
TestFileSystemWatchRecursiveStopsByName, TestFsWatchViewOtherEventStopsByName and
TestFileSystemWatchViewAfterCloseStopsByName hold native, sanitized and in release, and the JavaScript backend
to one named stop instead. The two views are tsc's FsWatchWorkerWatcher, the road on takes at
sys.ts:1270, where lowering's literal "error" can't look. two_events.a, whose async listener held each
listener's microtask between two events in one read, is refused now (an async listener in a void slot,
#8j8ecw0), so the per-event drain's mutant moves to the fs.watch C harness's drain mode, where
TestFsWatchDrainsJobsPerEvent holds it and TestFileSystemWatchMutantDrainDropped plants it
(go/compiler/native/testdata/fswatch/harness.mutant.md, #cbj1hpd).

| Mutation in node_fs_watch_impl.h | Fixture | Named pin | Caught by |
| --- | --- | --- | --- |
| 'change' and 'rename' swapped | create.a | TestFsWatchCreateMatchesNode | stdout against Node |
| A self event's basename dropped | write.a | TestFsWatchWriteMatchesNode | stdout against Node |
| close leaves the source registered | self_close.a | TestFsWatchSelfCloseExitsMatchesNode | its own 5 s deadline |
| on's run-time event name check dropped | view_other_event.a | TestFsWatchViewOtherEventStopsByName | the run doesn't stop by name |

The pending close (#7s8hgd5, Runtime's ruling on #j71fn59) is loop state, so its mutants edit
the loop's own files rather than node_fs_watch_impl.h. close_pending.a is Workers' program in
Adamic's form: its directory goes with fs.rmSync before the loop rather than in
process.on('exit'), which doesn't lower, and the output is Node's either way, since the file's
watch hears nothing of its directory. unwatch_file_pending.a pins watchFile's site, the poller's
retirement in node_watch_file_impl.h, since that poller lives on the timer provider. The no-hang
pin is close_twice.a, a lone persistent watcher closed with nothing else armed. One turn only is
the readiness source's pin, TestSourcePendingCloseKeepsOneTurn
(go/compiler/native/testdata/sources/readiness.mutant.md): a listener's own write is read in the
same dispatch, as libuv reads until `EAGAIN`, so no program here keeps a file changing across
that turn deterministically.

| Mutation | Fixture | Named pin | Caught by |
| --- | --- | --- | --- |
| sources_impl.h: adamic_source_pending_close counts the logical watcher close as done at once | close_pending.a | TestFsWatchClosePendingMatchesNode | stdout against Node: the three event lines vanish |
| async_host_impl.h: the pending close's wait takes the default timeout | close_twice.a | TestFsWatchCloseTwiceMatchesNode | its own 5 s deadline |
| node_watch_file_impl.h: the poller's retirement pends no close | unwatch_file_pending.a | TestFsWatchUnwatchFilePendingMatchesNode | stdout against Node: the three event lines vanish |

Real run for the retargeted `close-done-at-once` mutation, Linux and Node v24.19.0:
`TestFileSystemWatchMutantCloseDoneAtOnce` passed and printed this catch line:

```text
TestFsWatchClosePendingMatchesNode goes red with close-done-at-once
```

The mutation removes `source_pending_closes++` from
`sources_impl.h:adamic_source_pending_close`. On base `723be26b`, the mutation matches the
helper's tail and leaves its custom-host-loop-hook abort intact. The fs.watch
source refuses custom hooks at registration and freezes them, so this logical
watcher close can only run under the default wait. `close_pending.a` closes its persistent
watcher beside an unreferenced sibling, so the shared descriptor survives and this
logical watcher close is the only work keeping the loop alive. In that real run,
Node's stdout was `"unref exits\nchange file\nrename file\nrename file\n"`;
the mutant's was `"unref exits\n"`. Both exited 0 with empty stderr, including
ASan/UBSan on the mutant. All three event lines disappeared. This also passed in a
Go overlay run of the retargeted harness; the complete suite reruns it after push.

TestFSWatchMutant* build each against a private copy of the runtime and require the catch named.
The shared source carries a descriptor-generation identity, never a watcher record, so the
close-keeps-source mutant times out without accessing a freed watcher. A sibling's logical
FSWatcher close pends through adamic_source_pending_close while the shared descriptor survives;
the last watcher instead pends through the real source close. The readiness-source harness
separately pins adamic_source_close's own pending increment.

The WASI table (wasi_refusals_test.go) records each fixture's first refused host entry exactly,
fs.watch's own or an earlier fs.mkdtempSync. The fs adapter probes in wasi_host_adaptation_test.go
now expand node_fs_watch_impl.h beside node_watch_file_impl.h before their symbol renaming, since
the include defines public fs entry points too; no comparator changes. reflect_get's
stop_host_watcher.a is the FSWatcher host shape's pin in host_shapes_test.go's table: its close
reads as Node's prototype method, so a run-time key read stops on both backends where Node prints
function.
