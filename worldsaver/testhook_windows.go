//go:build wstest

package main

import "os"

// Only in test builds: tells the test driver where the app is listening.
func init() { onURL = func(u string) { os.WriteFile(os.Getenv("WS_URLFILE"), []byte(u), 0o600) } }
