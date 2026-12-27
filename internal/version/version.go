// Package version says which romance this is.
package version

// Version is set by the Makefile when it builds a release, such as "0.1.0".
var Version = "dev"

// UserAgent is how romance introduces itself to the sources it asks.
func UserAgent() string { return "romance/" + Version }
