package lower

// #s8gy89r U2 applies #00rd54t only to a complete, pure helper body. Eight
// simultaneously active helpers are allowed; depth exhaustion or a back edge
// invalidates the whole outer predicate, never a partially collected set.
const kindHelperMaxDepth = 8
