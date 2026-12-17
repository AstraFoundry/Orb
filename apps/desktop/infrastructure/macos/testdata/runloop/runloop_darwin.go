// Package runloop keeps NSWorkspace activation notifications flowing in
// integration tests, as the native MyGo event loop does in the app.
package runloop

/*
#cgo LDFLAGS: -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
static void pump(void) {
    CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.01, true);
}
*/
import "C"

import (
	"os"
	"runtime"
)

func init() {
	if os.Getenv("ORB_IT") == "1" && (os.Getenv("ORB_FOCUS_IT") == "1" || os.Getenv("ORB_DISPLAY_IT") == "1") {
		runtime.LockOSThread()
	}
}

func Run(run func() int) int {
	if os.Getenv("ORB_DISPLAY_IT") == "1" {
		startApp()
	}
	done := make(chan int, 1)
	go func() { done <- run() }()
	for {
		select {
		case code := <-done:
			return code
		default:
			C.pump()
		}
	}
}
