// Package typescript_go holds the public C binary interface of the external checker library.
package typescript_go

import _ "embed"

//go:embed tsgo.h
var Header []byte
