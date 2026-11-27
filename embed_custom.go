//go:build custom

package main

import "embed"

// Build with `-tags custom` to bake ./builtin/{mice,pads}/*.png into the exe.
//
//go:embed builtin
var builtinFS embed.FS
