package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const title = "World Saver"

var onURL func(string) // set by test builds only

func main() {
	pf := newWin()
	switch {
	case slices.Contains(os.Args, "--scheduled-backup"):
		newApp(pf).runScheduled(time.Minute, 3*time.Hour)
		return
	case slices.Contains(os.Args, "--install"):
		if err := pf.Install(); err != nil {
			message(err.Error(), windows.MB_ICONERROR)
			os.Exit(1)
		}
		return
	case slices.Contains(os.Args, "--uninstall"):
		pf.uninstall(slices.Contains(os.Args, "--quiet"))
		return
	}

	// One window at a time: a second start brings the first one to the front.
	name, _ := windows.UTF16PtrFromString(`Local\WorldSaverWindow`)
	if _, err := windows.CreateMutex(nil, false, name); err == windows.ERROR_ALREADY_EXISTS {
		if h := findWindow(title); h != 0 {
			showWindow(h)
			return
		}
	}

	runtime.LockOSThread()
	setDPIAware()
	a := newApp(pf)
	url, err := a.serve("127.0.0.1:0")
	if err != nil {
		message("World Saver couldn't start: "+err.Error(), windows.MB_ICONERROR)
		os.Exit(1)
	}
	if onURL != nil {
		onURL(url)
		a.waitForBrowser()
		return
	}
	inBrowser := func(string) {
		if h := findWindow(title); h != 0 {
			user32.NewProc("ShowWindow").Call(h, 0)
		}
		openInBrowser(url)
		a.waitForBrowser()
		os.Exit(0)
	}
	if !hasWebView2() || slices.Contains(os.Args, "--browser") {
		inBrowser("")
	}
	edge.OnFatal = inBrowser
	scale := dpiScale()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:      filepath.Join(pf.DataDir(), "WebView"),
		AutoFocus:     true,
		WindowOptions: webview2.WindowOptions{Title: title, Width: uint(1120 * scale), Height: uint(780 * scale), IconId: 1, Center: true},
	})
	if w == nil {
		inBrowser("")
	}
	pf.hwnd = uintptr(w.Window())
	w.SetSize(int(760*scale), int(560*scale), webview2.HintMin)
	w.Navigate(url)
	w.Run()
	// Closing the window during a backup or restore lets that job finish first.
	for a.busy() {
		time.Sleep(200 * time.Millisecond)
	}
}

// hasWebView2 looks for the Edge component that shows the window. Windows 11 always has it.
func hasWebView2() bool {
	const id = `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	for _, k := range []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + id},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + id},
		{registry.CURRENT_USER, `Software\Microsoft\EdgeUpdate\Clients\` + id},
	} {
		if r, err := registry.OpenKey(k.root, k.path, registry.QUERY_VALUE); err == nil {
			v, _, err := r.GetStringValue("pv")
			r.Close()
			if err == nil && v != "" && v != "0.0.0.0" {
				return true
			}
		}
	}
	return false
}

func openInBrowser(url string) {
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		e := filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`)
		if base != "" && exists(e) && exec.Command(e, "--app="+url, "--window-size=1120,780").Start() == nil {
			return
		}
	}
	shellOpen(url)
}

// waitForBrowser keeps serving until the page has been closed for a while.
func (a *App) waitForBrowser() {
	for {
		time.Sleep(2 * time.Second)
		a.mu.Lock()
		quiet := time.Since(a.lastHit) > 150*time.Second
		a.mu.Unlock()
		if quiet && !a.busy() {
			return
		}
	}
}

func message(text string, flags uint32) int32 {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(title)
	r, _ := windows.MessageBox(0, t, c, flags|windows.MB_SETFOREGROUND)
	return r
}

var (
	user32  = windows.NewLazySystemDLL("user32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")
	ole32   = windows.NewLazySystemDLL("ole32.dll")
)

func findWindow(t string) uintptr {
	p, _ := windows.UTF16PtrFromString(t)
	c, _ := windows.UTF16PtrFromString("webview")
	h, _, _ := user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(p)))
	return h
}

func showWindow(h uintptr) {
	if r, _, _ := user32.NewProc("IsIconic").Call(h); r != 0 {
		user32.NewProc("ShowWindow").Call(h, 9)
	}
	user32.NewProc("SetForegroundWindow").Call(h)
}

func setDPIAware() {
	if p := user32.NewProc("SetProcessDpiAwarenessContext"); p.Find() == nil {
		p.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2 (-4)
	}
}

func dpiScale() float64 {
	if p := user32.NewProc("GetDpiForSystem"); p.Find() == nil {
		if d, _, _ := p.Call(); d >= 96 {
			return float64(d) / 96
		}
	}
	return 1
}
