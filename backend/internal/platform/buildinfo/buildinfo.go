// Package buildinfo holds the release version, set at build time with
// -ldflags "-X github.com/sourcei/ringi/backend/internal/platform/buildinfo.Version=v1.2.3".
package buildinfo

// Version is the release tag, or "dev" for local builds.
var Version = "dev"
