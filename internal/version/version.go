package version

// Version is the gateway version string. Release builds override it with -ldflags.
var Version = "dev"

// Commit is the git commit the binary was built from. Release builds override it.
var Commit = "unknown"
