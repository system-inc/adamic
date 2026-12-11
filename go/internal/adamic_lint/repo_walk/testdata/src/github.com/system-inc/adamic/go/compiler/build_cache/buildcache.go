// A stand-in for go/compiler/build_cache: a product directory lives in the build cache, outside every package.
package build_cache

func Product(name string) string { return "/var/cache/adamic/" + name }
