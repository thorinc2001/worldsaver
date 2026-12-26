//go:build windows

package edge

import (
	"fmt"
	"log"
)

// OnFatal (added for World Saver) is called instead of exiting when WebView2 fails to start.
var OnFatal func(msg string)

func fatal(v ...interface{}) {
	if OnFatal != nil {
		OnFatal(fmt.Sprint(v...))
	}
	log.Fatal(v...)
}

func fatalf(f string, v ...interface{}) { fatal(fmt.Sprintf(f, v...)) }
