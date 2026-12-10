// The measurement worker is supplied by the census overlay.
package main

func main() {
	// Invariant: this file only lets the package build; every census build of the worker lays the latent census
	// overlay's main over it (make_overlay.py), so a worker that runs is never this one.
	panic("build with the latent census overlay")
}
