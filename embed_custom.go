//go:build custom

package main

import _ "embed"

// Build with `-tags custom` to bake ./mouse.png into the exe.
//
//go:embed mouse.png
var embeddedMouse []byte
