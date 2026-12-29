package ui

import "flat9.dev/nvsql/internal/app"

// loaderPictures follow each other, and the last one leads to the first.
var loaderPictures = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// loader returns the picture for something that is loading. While there is none
// it returns what belongs in its place.
func loader(state app.State, load app.Load, otherwise string) string {
	picture, visible := app.Loader(state, load)
	if !visible {
		return otherwise
	}
	return loaderPictures[picture%len(loaderPictures)]
}
