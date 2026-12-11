- **JavaScript-changing timing facade (#bbssdcy, family 121, Adamic's Nov 22 ruling and Nov 23 answer):** 99-seats-build22-121-timing-facade reads `performance.timeOrigin` once into a local for the guard and timing store, and stores a receiver-preserving `now` closure. `witnesses.cjs` checks clock delegation and receiver, the event and timing slots, fallback cases, and one origin read on a polyfill. The adapted-tree byte guard pins the facade's body.

Records this page linked were removed from the tree on Dec 9 and are kept in git history before that date.
