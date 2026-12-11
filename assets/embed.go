package assets

import "embed"

// Files holds the artwork, served verbatim. vivenotes-logo.png is the app's own icon, scaled down
// from vivenotes.net's viveNotes.png to the largest size the admin panel draws it at (2x of 64px).

//go:embed *.svg *.png
var Files embed.FS
