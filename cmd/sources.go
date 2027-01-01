package cmd

import "embed"

//go:embed kogen-build/*.go
var Sources embed.FS
