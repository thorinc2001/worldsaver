package main

import (
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"worldsaver/engine"
)

const (
	exeName  = "World Saver.exe"
	taskName = "World Saver Backup"
	unKey    = `Software\Microsoft\Windows\CurrentVersion\Uninstall\WorldSaver`
)

type win struct {
	p    engine.Paths
	hwnd uintptr
}

func newWin() *win {
	folder := func(id *windows.KNOWNFOLDERID, fallback string) string {
		if s, err := windows.KnownFolderPath(id, 0); err == nil && s != "" {
			return s
		}
		return fallback
	}
	home := folder(windows.FOLDERID_Profile, os.Getenv("USERPROFILE"))
	return &win{p: engine.Paths{
		Home:      home,
		AppData:   folder(windows.FOLDERID_RoamingAppData, os.Getenv("APPDATA")),
		Local:     folder(windows.FOLDERID_LocalAppData, os.Getenv("LOCALAPPDATA")),
		Documents: folder(windows.FOLDERID_Documents, filepath.Join(home, "Documents")),
	}}
}

func (w *win) Paths() engine.Paths { return w.p }
func (w *win) DataDir() string     { return filepath.Join(w.p.Local, "World Saver") }
func (w *win) installDir() string  { return filepath.Join(w.p.Local, "Programs", "World Saver") }
func (w *win) installedExe() string {
	return filepath.Join(w.installDir(), exeName)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func (w *win) Installed() bool { return exists(w.installedExe()) }

// hidden runs a console tool without flashing a black window.
func hidden(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return c
}

func system32(name string) string {
	d, err := windows.GetSystemDirectory()
	if err != nil {
		return name
	}
	return filepath.Join(d, name)
}

func powershell(script string) ([]byte, error) {
	return hidden(system32(`WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script).Output()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	// A running .exe can't be overwritten but can be moved aside.
	os.Remove(dst + ".old")
	if exists(dst) {
		if err := os.Rename(dst, dst+".old"); err != nil {
			os.Remove(tmp)
			return err
		}
	}
	return os.Rename(tmp, dst)
}

func (w *win) CopyExe(dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	dst := filepath.Join(dir, exeName)
	if strings.EqualFold(self, dst) {
		return nil
	}
	if err := copyFile(self, dst); err != nil {
		return err
	}
	os.Remove(dst + ".old")
	return nil
}

// Install copies the app to the user's own Programs folder. No administrator rights needed.
func (w *win) Install() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	exe := w.installedExe()
	if err := os.MkdirAll(w.installDir(), 0o755); err != nil {
		return err
	}
	if !strings.EqualFold(self, exe) {
		if err := copyFile(self, exe); err != nil {
			return err
		}
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, unKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	k.SetStringValue("DisplayName", title)
	k.SetStringValue("DisplayVersion", version)
	k.SetStringValue("DisplayIcon", exe)
	k.SetStringValue("InstallLocation", w.installDir())
	k.SetStringValue("UninstallString", `"`+exe+`" --uninstall`)
	k.SetDWordValue("NoModify", 1)
	k.SetDWordValue("NoRepair", 1)
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Programs, windows.FOLDERID_Desktop} {
		d, err := windows.KnownFolderPath(id, 0)
		if err != nil {
			continue
		}
		if err := makeShortcut(filepath.Join(d, "World Saver.lnk"), exe); err != nil {
			return fmt.Errorf("the shortcut couldn't be made: %w", err)
		}
	}
	return nil
}

func (w *win) uninstall(quiet bool) {
	if !quiet && message("Remove World Saver from this PC?\n\nYour worlds and your backups stay where they are. Automatic backups will stop.",
		windows.MB_YESNO|windows.MB_ICONQUESTION) != 6 {
		return
	}
	hidden(system32("schtasks.exe"), "/Delete", "/TN", taskName, "/F").Run()
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Programs, windows.FOLDERID_Desktop} {
		if d, err := windows.KnownFolderPath(id, 0); err == nil {
			os.Remove(filepath.Join(d, "World Saver.lnk"))
		}
	}
	registry.DeleteKey(registry.CURRENT_USER, unKey)
	os.RemoveAll(filepath.Join(w.DataDir(), "WebView"))
	// Windows can't delete a running program, so a helper removes these exact files a moment later.
	dir := w.installDir()
	c := hidden(system32("cmd.exe"))
	c.SysProcAttr.CmdLine = fmt.Sprintf(`cmd /d /c "ping -n 4 127.0.0.1 >nul & del /q "%s" "%s.old" & rmdir "%s""`, w.installedExe(), w.installedExe(), dir)
	c.Dir = os.TempDir()
	c.Start()
	if !quiet {
		message("World Saver was removed.", windows.MB_ICONINFORMATION)
	}
}

// ---------------------------------------------------------------- Task Scheduler

func taskXML(s engine.Schedule, exe, sid string, now time.Time) string {
	esc := func(v string) string {
		var b strings.Builder
		xml.EscapeText(&b, []byte(v))
		return b.String()
	}
	at, _ := time.Parse("15:04", s.Time)
	start := time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, now.Location())
	const f = "2006-01-02T15:04:05"
	var trig string
	switch s.Every {
	case "hours":
		trig = fmt.Sprintf(`<TimeTrigger><Repetition><Interval>PT%dH</Interval><StopAtDurationEnd>false</StopAtDurationEnd></Repetition><StartBoundary>%s</StartBoundary><Enabled>true</Enabled></TimeTrigger>`,
			s.Hours, now.Add(2*time.Minute).Format(f))
	case "weekly":
		day := "Friday"
		for _, d := range []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"} {
			if s.Day == d {
				day = d
			}
		}
		trig = fmt.Sprintf(`<CalendarTrigger><StartBoundary>%s</StartBoundary><Enabled>true</Enabled><ScheduleByWeek><DaysOfWeek><%s /></DaysOfWeek><WeeksInterval>1</WeeksInterval></ScheduleByWeek></CalendarTrigger>`,
			start.Format(f), day)
	default:
		trig = fmt.Sprintf(`<CalendarTrigger><StartBoundary>%s</StartBoundary><Enabled>true</Enabled><ScheduleByDay><DaysInterval>1</DaysInterval></ScheduleByDay></CalendarTrigger>`, start.Format(f))
	}
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
<RegistrationInfo><Description>Backs up your Minecraft worlds with World Saver.</Description></RegistrationInfo>
<Triggers>` + trig + `</Triggers>
<Principals><Principal id="Author"><UserId>` + esc(sid) + `</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>
<Settings>
<MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
<StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
<StartWhenAvailable>true</StartWhenAvailable>
<ExecutionTimeLimit>PT6H</ExecutionTimeLimit>
<Enabled>true</Enabled>
</Settings>
<Actions Context="Author"><Exec><Command>` + esc(exe) + `</Command><Arguments>--scheduled-backup</Arguments></Exec></Actions>
</Task>`
}

func (w *win) ApplySchedule(s engine.Schedule) error {
	if !s.Enabled {
		if !w.ScheduleActive() {
			return nil
		}
		if out, err := hidden(system32("schtasks.exe"), "/Delete", "/TN", taskName, "/F").CombinedOutput(); err != nil {
			return fmt.Errorf("Windows didn't remove the scheduled task: %s", strings.TrimSpace(string(out)))
		}
		return nil
	}
	u, err := user.Current()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "worldsaver-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	f.Write([]byte{0xff, 0xfe})
	binary.Write(f, binary.LittleEndian, utf16.Encode([]rune(taskXML(s, w.installedExe(), u.Uid, time.Now()))))
	f.Close()
	if out, err := hidden(system32("schtasks.exe"), "/Create", "/TN", taskName, "/XML", f.Name(), "/F").CombinedOutput(); err != nil {
		return fmt.Errorf("Windows didn't accept the scheduled task: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func (w *win) ScheduleActive() bool {
	return hidden(system32("schtasks.exe"), "/Query", "/TN", taskName).Run() == nil
}

// ---------------------------------------------------------------- installed games

func (w *win) GameApps() []GameApp {
	out := []GameApp{}
	b, err := powershell(`[Console]::OutputEncoding=[Text.Encoding]::UTF8; @(Get-AppxPackage -Name 'Microsoft.Minecraft*' | Select-Object Name,Version) | ConvertTo-Json -Compress`)
	if err != nil {
		return out
	}
	type pkg struct{ Name, Version string }
	var l []pkg
	if json.Unmarshal(b, &l) != nil {
		var one pkg // PowerShell writes a single result without the list
		if json.Unmarshal(b, &one) != nil {
			return out
		}
		l = []pkg{one}
	}
	for _, p := range l {
		n := strings.ToLower(p.Name)
		switch {
		case strings.Contains(n, "windowsbeta"):
			out = append(out, GameApp{"Bedrock Preview", engine.Bedrock, p.Version})
		case strings.Contains(n, "education"):
			out = append(out, GameApp{"Minecraft Education", engine.Bedrock, p.Version})
		case n == "microsoft.minecraftuwp":
			out = append(out, GameApp{"Bedrock Edition", engine.Bedrock, p.Version})
		}
	}
	return out
}

// ---------------------------------------------------------------- shell

func shellOpen(target string) error {
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	v, _ := windows.UTF16PtrFromString("open")
	return windows.ShellExecute(0, v, t, nil, nil, windows.SW_SHOWNORMAL)
}

func (w *win) OpenFolder(p string) error { return shellOpen(p) }

type comObj struct{ vtbl *[64]uintptr }

// The directive keeps pointers passed as numbers alive and in place during the call.
//
//go:uintptrescapes
func (o *comObj) call(i int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.vtbl[i], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(r) < 0 {
		return windows.Errno(uint32(r))
	}
	return nil
}

func comCreate(clsid, iid string) (*comObj, error) {
	c, err := windows.GUIDFromString(clsid)
	if err != nil {
		return nil, err
	}
	i, err := windows.GUIDFromString(iid)
	if err != nil {
		return nil, err
	}
	var o *comObj
	r, _, _ := ole32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&c)), 0, 1, uintptr(unsafe.Pointer(&i)), uintptr(unsafe.Pointer(&o)))
	if int32(r) < 0 || o == nil {
		return nil, windows.Errno(uint32(r))
	}
	return o, nil
}

// withCOM runs f on its own thread, as Windows dialogs and shortcuts require.
func withCOM(f func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread() // the thread ends with this goroutine
		if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) {
			done <- err
			return
		}
		err := f()
		windows.CoUninitialize()
		done <- err
	}()
	return <-done
}

func makeShortcut(lnk, exe string) error {
	return withCOM(func() error {
		l, err := comCreate("{00021401-0000-0000-C000-000000000046}", "{000214F9-0000-0000-C000-000000000046}") // IShellLinkW
		if err != nil {
			return err
		}
		defer l.call(2)
		pExe, _ := windows.UTF16PtrFromString(exe)
		pDir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
		pDesc, _ := windows.UTF16PtrFromString("Back up and restore your Minecraft worlds")
		pLnk, _ := windows.UTF16PtrFromString(lnk)
		if err := l.call(20, uintptr(unsafe.Pointer(pExe))); err != nil { // SetPath
			return err
		}
		l.call(7, uintptr(unsafe.Pointer(pDesc)))                                  // SetDescription
		l.call(9, uintptr(unsafe.Pointer(pDir)))                                   // SetWorkingDirectory
		iid, _ := windows.GUIDFromString("{0000010B-0000-0000-C000-000000000046}") // IPersistFile
		var f *comObj
		if err := l.call(0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&f))); err != nil {
			return err
		}
		defer f.call(2)
		err = f.call(6, uintptr(unsafe.Pointer(pLnk)), 1) // Save
		runtime.KeepAlive([]*uint16{pExe, pDir, pDesc, pLnk})
		return err
	})
}

// PickFolder shows the normal Windows folder chooser. An empty result means Cancel.
func (w *win) PickFolder(caption, start string) (string, error) {
	var path string
	err := withCOM(func() error {
		d, err := comCreate("{DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7}", "{D57C7288-D4AD-4768-BE02-9D969532D960}") // IFileOpenDialog
		if err != nil {
			return err
		}
		defer d.call(2)
		var opt uint32
		d.call(10, uintptr(unsafe.Pointer(&opt)))
		if err := d.call(9, uintptr(opt|0x20|0x40)); err != nil { // pick folders, real folders only
			return err
		}
		pt, _ := windows.UTF16PtrFromString(caption)
		d.call(17, uintptr(unsafe.Pointer(pt)))
		if start != "" && exists(start) {
			iid, _ := windows.GUIDFromString("{43826D1E-E718-42EE-BC55-A1E261C37BFE}") // IShellItem
			ps, _ := windows.UTF16PtrFromString(start)
			var it *comObj
			r, _, _ := shell32.NewProc("SHCreateItemFromParsingName").Call(uintptr(unsafe.Pointer(ps)), 0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&it)))
			if int32(r) >= 0 && it != nil {
				d.call(12, uintptr(unsafe.Pointer(it)))
				it.call(2)
			}
		}
		if err := d.call(3, w.hwnd); err != nil {
			if err == windows.Errno(0x800704C7) { // cancelled
				return nil
			}
			return err
		}
		var it *comObj
		if err := d.call(20, uintptr(unsafe.Pointer(&it))); err != nil {
			return err
		}
		defer it.call(2)
		var s *uint16
		if err := it.call(5, 0x80058000, uintptr(unsafe.Pointer(&s))); err != nil {
			return err
		}
		path = windows.UTF16PtrToString(s)
		windows.CoTaskMemFree(unsafe.Pointer(s))
		return nil
	})
	if err != nil {
		return "", errors.New("the folder window couldn't open. Type the folder path instead")
	}
	return path, nil
}
