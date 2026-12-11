/*
 * Written by go/compiler/load/projects (go run ./go/compiler/load/projects) from Load's
 * corrections to @types/node, in go/compiler/load/host_axioms.json, and held to them by TestTheRootProjectsAreLoadsOwn:
 * change a correction there and run the generator, never edit this.
 *
 * Load's checker reads the corrected declarations in place of the published ones. Each correction that widens what a
 * program may pass is declared here as an overload of the global function it corrects, under the file and line it
 * corrects, so tsc in the Node project accepts what Load's checker accepts. A correction that makes a member optional
 * isn't declared: TypeScript requires every declaration of a member to agree on whether it's optional, and the
 * published member, always present, accepts what the optional one does but for a delete of it or a test of a
 * method's presence that never calls it (TS2790, TS2774), which expected_diagnostics.json would list.
 */

// web-globals/timers.d.ts:41
declare function clearTimeout(timeout: unknown): void;
