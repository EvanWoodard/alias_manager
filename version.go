package main

import "runtime/debug"

// version is filled in when a release is built.
var version string

func currentVersion() string {
	if version != "" {
		return version
	}
	// "go install" records the version it fetched.
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(built from source)"
}
