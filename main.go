// toolBox is a plugin platform whose built-in chatBox plugin aggregates web
// chats in one window: each chat is a page of the
// system's web view in the dock at the left, which switches between them,
// and each one takes its own CSS and JS.
package main

import (
	"io"
	"log"
	"os"

	"github.com/egoist/mygo"
)

// version is the app's version, shown by mygo build.
const version = "0.2.0"

func main() {
	// CHATBOX_DEBUG_LOG=<path> keeps the app's log in a file of its own,
	// which a check can read while the app runs, as a GUI app's run is
	// otherwise buffered by whatever pipes it.
	// The app and its plugins log into an in-app ring the log button shows; a
	// CHATBOX_DEBUG_LOG path additionally tees the same lines to a file.
	installLogSink()
	if path := envVar("DEBUG_LOG"); path != "" {
		if f, err := os.Create(path); err == nil {
			log.SetOutput(io.MultiWriter(f, appLogs))
		}
	}
	mygo.App.SetName("toolBox")
	mygo.App.SetVersion(version)

	a, err := newApp()
	if err != nil {
		log.Fatalf("toolBox: %v", err)
	}
	mygo.App.WhenReady(a.start)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
