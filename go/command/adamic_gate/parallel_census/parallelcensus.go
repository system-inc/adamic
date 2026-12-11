// Package parallel_census holds go/command/adamic_gate's checks that read every _test.go in the repository: every test
// runs in parallel or says why, every test has one descriptive name, and every duplicated product declaration agrees.
// They live in a package of their own so that what they read keys only this package's tests. Run from
// go/command/adamic_gate, their reads line named every _test.go, and that line moved the keys of
// go/command/adamic_gate's product tests on any test edit anywhere: one comment in
// go/tests/helpers/gate_sample/sample_test.go rebuilt them (#se8mh14). go/command/adamic/tree_walk is the same shape
// for go/command/adamic's walk of every Go file (#hbq28nr).
package parallel_census
