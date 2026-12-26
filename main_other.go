//go:build !windows

package main

// Development build: serves the same app in a browser so it can be tried without Windows.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"worldsaver/engine"
)

type dev struct{ home string }

func (d dev) Paths() engine.Paths {
	return engine.Paths{Home: d.home, AppData: filepath.Join(d.home, "AppData/Roaming"), Local: filepath.Join(d.home, "AppData/Local"), Documents: filepath.Join(d.home, "Documents")}
}
func (d dev) DataDir() string                        { return filepath.Join(d.Paths().AppData, "World Saver") }
func (d dev) PickFolder(_, _ string) (string, error) { return os.Getenv("WS_PICK"), nil }
func (d dev) OpenFolder(string) error                { return nil }
func (d dev) Installed() bool                        { return false }
func (d dev) Install() error                         { return nil }
func (d dev) CopyExe(string) error                   { return errors.New("only on Windows") }
func (d dev) ApplySchedule(engine.Schedule) error    { return nil }
func (d dev) ScheduleActive() bool                   { return true }
func (d dev) GameApps() []GameApp {
	return []GameApp{{"Minecraft for Windows", "bedrock", "1.26.4001.0"}}
}

func main() {
	a := newApp(dev{os.Args[1]})
	if len(os.Args) > 2 && os.Args[2] == "--scheduled-backup" {
		fmt.Printf("%+v\n", a.runScheduled(200*time.Millisecond, 2*time.Second))
		return
	}
	u, err := a.serve("127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	fmt.Println(u)
	select {}
}
