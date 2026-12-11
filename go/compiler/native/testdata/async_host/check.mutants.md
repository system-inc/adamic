# check.py's queue-lock shapes

| Mutant | Change undone | Test that goes red | Evidence |
|---|---|---|---|
| QL3 | the `host_publish` shape dropped from `QUEUE_LOCK` | `TestAsyncHostPromisesThread` (go/compiler/native), when the queue-lock mutant is caught as a heap-use-after-free in host_publish | J-xcpfvzc at adamic fb0cd2a6 (Emit's, Nov 30): that report, refused by check.py:134 |
| QL3c | the same, under `check_caught` | `TestAsyncHostPromisesThread`, at check_caught's first assertion, before any mutant runs | the fixed host_publish report in check_caught |
