// Package app is the pure core of nvsql: state, events, effects and the
// function that ties them together.
package app

// State is everything needed to draw the app.
type State struct {
	Version string
	Usage   string
	Width   int
	Height  int
}
