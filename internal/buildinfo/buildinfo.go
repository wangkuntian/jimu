package buildinfo

// Version is injected by release builds via -ldflags -X jimu/internal/buildinfo.Version=...
var Version = "dev"
