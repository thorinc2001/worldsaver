package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"worldsaver/engine"
)

const version = "1.0.0"

// GameApp is a Minecraft app found in Windows' own list of installed apps.
type GameApp struct {
	Name    string `json:"name"`
	Edition string `json:"edition"`
	Version string `json:"version"`
}

// platform holds everything that depends on Windows.
type platform interface {
	Paths() engine.Paths
	DataDir() string
	PickFolder(title, start string) (string, error)
	OpenFolder(path string) error
	Installed() bool
	Install() error
	CopyExe(dir string) error
	ApplySchedule(s engine.Schedule) error
	ScheduleActive() bool
	GameApps() []GameApp
}

type Job struct {
	ID      int              `json:"id"`
	Kind    string           `json:"kind"`  // backup, restore
	State   string           `json:"state"` // running, done
	Current string           `json:"current"`
	Index   int              `json:"index"`
	Count   int              `json:"count"`
	Percent float64          `json:"percent"`
	Items   []engine.RunItem `json:"items"`
	Error   string           `json:"error"`
	Stopped bool             `json:"stopped"`
}

type App struct {
	pf      platform
	store   engine.Store
	mu      sync.Mutex // guards the fields below
	job     Job
	cancel  context.CancelFunc
	worlds  []engine.World
	places  []engine.Place
	apps    []GameApp
	appsOK  chan struct{}
	lastHit time.Time
	token   string
	host    string
}

func newApp(pf platform) *App {
	return &App{pf: pf, store: engine.Store{Dir: pf.DataDir()}, appsOK: make(chan struct{}), lastHit: time.Now()}
}

func (a *App) settings() engine.Settings { return a.store.Load(a.pf.Paths()) }

func (a *App) scan() ([]engine.Place, []engine.World) {
	p, w := engine.Scan(a.pf.Paths(), a.settings().Folders)
	a.mu.Lock()
	a.places, a.worlds = p, w
	a.mu.Unlock()
	return p, w
}

func (a *App) world(id string) (engine.World, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, w := range a.worlds {
		if w.ID == id {
			return w, true
		}
	}
	return engine.World{}, false
}

func friendly(err error) string {
	if errors.Is(err, context.Canceled) {
		return "Stopped"
	}
	s := engine.ErrInUseOr(err).Error()
	if strings.Contains(s, "not enough space") || strings.Contains(s, "no space left") {
		return "The drive with the backup folder is full."
	}
	if s != "" {
		s = strings.ToUpper(s[:1]) + s[1:]
	}
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// start runs one job at a time.
func (a *App) start(kind string, count int, run func(ctx context.Context)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job.State == "running" {
		return errors.New("World Saver is still busy with the last job")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.job = Job{ID: a.job.ID + 1, Kind: kind, State: "running", Count: count, Items: []engine.RunItem{}}
	go func() {
		defer cancel()
		run(ctx)
		a.mu.Lock()
		a.job.State = "done"
		a.job.Stopped = ctx.Err() != nil
		a.mu.Unlock()
	}()
	return nil
}

func (a *App) busy() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.job.State == "running"
}

func (a *App) backupJob(ws []engine.World) error {
	st := a.settings()
	if err := checkBackupDir(st.BackupDir, a.pf.Paths(), a.places); err != nil {
		return err
	}
	return a.start("backup", len(ws), func(ctx context.Context) {
		var total, before int64
		for _, w := range ws {
			total += w.Size + 1
		}
		for i, w := range ws {
			if ctx.Err() != nil {
				break
			}
			a.mu.Lock()
			a.job.Current, a.job.Index = w.Name, i+1
			a.mu.Unlock()
			_, err := engine.BackupWorld(ctx, w, st.BackupDir, "manual", func(d, t int64) {
				if t > 0 {
					a.mu.Lock()
					a.job.Percent = 100 * (float64(before) + float64(w.Size+1)*float64(d)/float64(t)) / float64(total)
					a.mu.Unlock()
				}
			})
			it := engine.RunItem{Name: w.Name, Edition: w.Edition, Status: "ok"}
			if err != nil {
				it.Status, it.Message = "failed", friendly(err)
			}
			before += w.Size + 1
			a.mu.Lock()
			a.job.Items = append(a.job.Items, it)
			a.job.Percent = 100 * float64(before) / float64(total)
			a.mu.Unlock()
		}
		a.mu.Lock()
		items := append([]engine.RunItem{}, a.job.Items...)
		a.mu.Unlock()
		a.store.AddRun(engine.Run{Trigger: "manual", Items: items})
	})
}

// restoreItem is what the page sends: one backup and the place it should go to.
type restoreItem struct{ ID, Dest string }

type restore struct {
	backup engine.Backup
	dest   *engine.Place // nil if this PC has no place for it
}

func (r restore) target() string { return filepath.Join(r.dest.Dir, r.backup.Folder) }

func pathExists(p string) bool { _, err := os.Lstat(p); return err == nil }

func (a *App) restores(items []restoreItem) ([]restore, error) {
	if len(items) == 0 {
		return nil, errors.New("no worlds selected")
	}
	byID := map[string]engine.Backup{}
	for _, b := range engine.ListBackups(a.settings().BackupDir) {
		byID[b.ID] = b
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []restore
	for _, it := range items {
		b, ok := byID[it.ID]
		if !ok {
			return nil, errors.New("a backup you picked is no longer there")
		}
		r := restore{backup: b}
		for _, p := range a.places {
			if p.ID == it.Dest {
				r.dest = &p
				break
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// restoreJob restores one or more backups. mode says what happens to worlds that are already
// on this PC: "copy" keeps both, "replace" swaps them, "skip" leaves them alone.
func (a *App) restoreJob(rs []restore, mode string) error {
	return a.start("restore", len(rs), func(ctx context.Context) {
		var total, before int64
		// Only worlds that were here before the job may be replaced or skipped. Two backups can
		// share a folder name, and the second must not overwrite the one just restored.
		old := map[string]bool{}
		for _, r := range rs {
			total += r.backup.Bytes + 1
			if r.dest != nil && pathExists(r.target()) {
				old[strings.ToLower(r.target())] = true
			}
		}
		root := a.settings().BackupDir
		for i, r := range rs {
			if ctx.Err() != nil {
				break
			}
			b, share := r.backup, float64(r.backup.Bytes+1)
			a.mu.Lock()
			a.job.Current, a.job.Index = b.Name, i+1
			a.mu.Unlock()
			it := engine.RunItem{Name: b.Name, Edition: b.Edition, Status: "ok"}
			if r.dest == nil {
				it.Status, it.Message = "failed", "There is no save folder for this world on this PC yet. Install Minecraft, open it once and sign in, then try again."
			} else if key := strings.ToLower(r.target()); mode == "skip" && old[key] {
				it.Status, it.Message = "skipped", "Already on this PC."
			} else {
				m := "copy"
				if mode == "replace" && old[key] {
					m = "replace"
				}
				name, err := engine.Restore(ctx, a.pf.Paths(), b, *r.dest, m, root, func(d, t int64) {
					if t > 0 {
						a.mu.Lock()
						a.job.Percent = 100 * (float64(before) + share*min(1, float64(d)/float64(t))) / float64(total)
						a.mu.Unlock()
					}
				})
				if err != nil {
					it.Status, it.Message = "failed", friendly(err)
				} else {
					it.Name = name
					if m == "replace" {
						delete(old, key)
					}
				}
			}
			before += b.Bytes + 1
			a.mu.Lock()
			a.job.Items = append(a.job.Items, it)
			a.job.Percent = 100 * float64(before) / float64(total)
			a.mu.Unlock()
		}
	})
}

func inside(child, parent string) bool {
	r, err := filepath.Rel(parent, child)
	return err == nil && (r == "." || filepath.IsLocal(r))
}

func checkBackupDir(dir string, p engine.Paths, places []engine.Place) error {
	if !filepath.IsAbs(dir) {
		return errors.New("choose a full folder path for backups, like D:\\Minecraft Backups")
	}
	for _, r := range []string{filepath.Join(p.AppData, ".minecraft"), filepath.Join(p.AppData, "Minecraft Bedrock"), filepath.Join(p.Local, "Packages")} {
		if inside(dir, r) {
			return errors.New("backups can't be kept inside Minecraft's own folder. Choose another one")
		}
	}
	for _, pl := range places {
		if inside(dir, pl.Dir) {
			return errors.New("backups can't be kept inside a worlds folder. Choose another one")
		}
	}
	return nil
}

// runScheduled is what Windows Task Scheduler starts. It has no window.
func (a *App) runScheduled(retry, limit time.Duration) engine.Run {
	run := engine.Run{Trigger: "scheduled", Items: []engine.RunItem{}}
	defer func() { a.store.AddRun(run) }()
	st := a.settings()
	places, ws := a.scan()
	if err := checkBackupDir(st.BackupDir, a.pf.Paths(), places); err != nil {
		run.Error = friendly(err)
		return run
	}
	if err := os.MkdirAll(st.BackupDir, 0o755); err != nil {
		run.Error = "The backup folder can't be reached: " + st.BackupDir
		return run
	}
	engine.CleanPartial(st.BackupDir)
	chosen := map[string]bool{}
	for _, k := range st.Schedule.Worlds {
		chosen[k] = true
	}
	newest := map[string]string{}
	for _, b := range engine.ListBackups(st.BackupDir) { // newest first
		if _, ok := newest[b.Key]; !ok {
			newest[b.Key] = b.Fingerprint
		}
	}
	deadline := time.Now().Add(limit)
	pending := []engine.World{}
	for _, w := range ws {
		if st.Schedule.All || chosen[w.Key] {
			pending = append(pending, w)
		}
	}
	for len(pending) > 0 {
		var later []engine.World
		for _, w := range pending {
			it := engine.RunItem{Name: w.Name, Edition: w.Edition}
			fp, err := engine.Fingerprint(w)
			if err == nil && newest[w.Key] == fp {
				it.Status = "unchanged"
				run.Items = append(run.Items, it)
				continue
			}
			_, err = engine.BackupWorld(context.Background(), w, st.BackupDir, "scheduled", func(_, _ int64) {})
			if (errors.Is(err, engine.ErrInUse) || errors.Is(err, engine.ErrChanged)) && time.Now().Before(deadline) {
				later = append(later, w) // someone is playing: wait until they quit
				continue
			}
			it.Status = "ok"
			if err != nil {
				it.Status, it.Message = "failed", friendly(err)
			} else {
				engine.Prune(st.BackupDir, w.Key, st.Keep)
			}
			run.Items = append(run.Items, it)
		}
		pending = later
		if len(pending) > 0 {
			time.Sleep(retry)
		}
	}
	return run
}

// ---------------------------------------------------------------- web side

type stateWorld struct {
	engine.World
	LastBackup int64 `json:"lastBackup"`
	Backups    int   `json:"backups"`
	Changed    bool  `json:"changed"`
}

type stateOut struct {
	Version        string          `json:"version"`
	Places         []engine.Place  `json:"places"`
	Worlds         []stateWorld    `json:"worlds"`
	JavaVersions   []string        `json:"javaVersions"`
	JavaFound      bool            `json:"javaFound"`
	Settings       engine.Settings `json:"settings"`
	Installed      bool            `json:"installed"`
	ScheduleActive bool            `json:"scheduleActive"`
	Runs           []engine.Run    `json:"runs"`
	BackupCount    int             `json:"backupCount"`
	BackupBytes    int64           `json:"backupBytes"`
}

func (a *App) state() stateOut {
	places, ws := a.scan()
	st := a.settings()
	p := a.pf.Paths()
	s := stateOut{Version: version, Places: places, JavaVersions: engine.JavaVersions(p), Settings: st,
		Installed: a.pf.Installed(), ScheduleActive: a.pf.ScheduleActive(), Runs: a.store.Runs(), Worlds: []stateWorld{}}
	last := map[string]engine.Backup{}
	n := map[string]int{}
	for _, b := range engine.ListBackups(st.BackupDir) {
		s.BackupCount++
		s.BackupBytes += b.Size
		n[b.Key]++
		if _, ok := last[b.Key]; !ok {
			last[b.Key] = b
		}
	}
	for _, w := range ws {
		sw := stateWorld{World: w, Backups: n[w.Key]}
		if b, ok := last[w.Key]; ok {
			sw.LastBackup = b.Created
			fp, _ := engine.Fingerprint(w)
			sw.Changed = fp != b.Fingerprint
		}
		s.Worlds = append(s.Worlds, sw)
	}
	for _, pl := range places {
		if pl.Edition == engine.Java && pl.Exists && !pl.Custom {
			s.JavaFound = true
		}
	}
	return s
}

func (a *App) backup(id string) (engine.Backup, bool) {
	for _, b := range engine.ListBackups(a.settings().BackupDir) {
		if b.ID == id {
			return b, true
		}
	}
	return engine.Backup{}, false
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(map[string]string{"error": friendly(err)})
		return
	}
	if v == nil {
		v = map[string]bool{"ok": true}
	}
	json.NewEncoder(w).Encode(v)
}

func image(w http.ResponseWriter, b []byte, err error) {
	ct := http.DetectContentType(b)
	if err != nil || !strings.HasPrefix(ct, "image/") {
		w.WriteHeader(404)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

func (a *App) handler() http.Handler {
	m := http.NewServeMux()
	get := func(path string, f func(r *http.Request) (any, error)) {
		m.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) { v, err := f(r); reply(w, v, err) })
	}
	type body struct {
		ID, Dest, Mode, Title, Start, Path string
		IDs                                []string
		Items                              []restoreItem
		All                                bool
		Settings                           engine.Settings
		Schedule                           engine.Schedule
	}
	post := func(path string, f func(b body) (any, error)) {
		m.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			var b body
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&b); err != nil {
				reply(w, nil, errors.New("bad request"))
				return
			}
			v, err := f(b)
			reply(w, v, err)
		})
	}
	m.Handle("GET /", uiHandler())
	get("/api/state", func(*http.Request) (any, error) { return a.state(), nil })
	get("/api/apps", func(*http.Request) (any, error) {
		select {
		case <-a.appsOK:
		case <-time.After(20 * time.Second):
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		return append([]GameApp{}, a.apps...), nil
	})
	get("/api/backups", func(*http.Request) (any, error) { return engine.ListBackups(a.settings().BackupDir), nil })
	get("/api/job", func(*http.Request) (any, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		j := a.job
		j.Items = append([]engine.RunItem{}, j.Items...)
		return j, nil
	})
	m.HandleFunc("GET /api/icon/{id}", func(w http.ResponseWriter, r *http.Request) {
		wd, ok := a.world(r.PathValue("id"))
		if !ok || wd.Icon == "" {
			w.WriteHeader(404)
			return
		}
		b, err := os.ReadFile(filepath.Join(wd.Dir, wd.Icon))
		image(w, b, err)
	})
	m.HandleFunc("GET /api/backup-icon/{id}", func(w http.ResponseWriter, r *http.Request) {
		b, ok := a.backup(r.PathValue("id"))
		if !ok {
			w.WriteHeader(404)
			return
		}
		i, err := engine.BackupIcon(b)
		image(w, i, err)
	})
	post("/api/backup", func(b body) (any, error) {
		_, ws := a.scan()
		if !b.All {
			want := map[string]bool{}
			for _, id := range b.IDs {
				want[id] = true
			}
			var sel []engine.World
			for _, w := range ws {
				if want[w.ID] {
					sel = append(sel, w)
				}
			}
			ws = sel
		}
		if len(ws) == 0 {
			return nil, errors.New("no worlds selected")
		}
		return nil, a.backupJob(ws)
	})
	post("/api/restore", func(b body) (any, error) {
		rs, err := a.restores(b.Items)
		if err != nil {
			return nil, err
		}
		if b.Mode != "copy" && b.Mode != "replace" && b.Mode != "skip" {
			return nil, errors.New("choose what to do with worlds that are already on this PC")
		}
		return nil, a.restoreJob(rs, b.Mode)
	})
	// Says which restores would land on an existing world, so the app can ask first.
	post("/api/restore-check", func(b body) (any, error) {
		rs, err := a.restores(b.Items)
		if err != nil {
			return nil, err
		}
		ids := []string{}
		for _, r := range rs {
			if r.dest != nil && pathExists(r.target()) {
				ids = append(ids, r.backup.ID)
			}
		}
		return map[string][]string{"exists": ids}, nil
	})
	post("/api/cancel", func(body) (any, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.cancel != nil {
			a.cancel()
		}
		return nil, nil
	})
	post("/api/delete-backup", func(b body) (any, error) {
		bk, ok := a.backup(b.ID)
		if !ok {
			return nil, errors.New("that backup is no longer there")
		}
		if a.busy() {
			return nil, errors.New("wait until the current job is finished")
		}
		return nil, os.Remove(bk.Path)
	})
	post("/api/settings", func(b body) (any, error) {
		cur := a.settings()
		n := b.Settings
		n.Schedule = cur.Schedule
		n.BackupDir = strings.Trim(strings.TrimSpace(n.BackupDir), `"`)
		if n.Keep < 0 || n.Keep > 999 {
			return nil, errors.New("keep between 1 and 999 backups")
		}
		a.mu.Lock()
		places := a.places
		a.mu.Unlock()
		if n.BackupDir != cur.BackupDir {
			if err := checkBackupDir(n.BackupDir, a.pf.Paths(), places); err != nil {
				return nil, err
			}
			if err := os.MkdirAll(n.BackupDir, 0o755); err != nil {
				return nil, fmt.Errorf("that folder can't be used: %w", err)
			}
		}
		return nil, a.store.Save(n)
	})
	post("/api/schedule", func(b body) (any, error) {
		s := b.Schedule
		if _, err := time.Parse("15:04", s.Time); err != nil {
			return nil, errors.New("choose a time of day")
		}
		if s.Hours < 1 || s.Hours > 23 {
			return nil, errors.New("choose between 1 and 23 hours")
		}
		if s.Enabled && !s.All && len(s.Worlds) == 0 {
			return nil, errors.New("pick at least one world, or choose all worlds")
		}
		if s.Enabled && !a.pf.Installed() {
			// The task needs the app at a place that won't move or be deleted.
			if err := a.pf.Install(); err != nil {
				return nil, fmt.Errorf("World Saver couldn't install itself: %w", err)
			}
		}
		if err := a.pf.ApplySchedule(s); err != nil {
			return nil, err
		}
		st := a.settings()
		st.Schedule = s
		return nil, a.store.Save(st)
	})
	post("/api/install", func(body) (any, error) { return nil, a.pf.Install() })
	post("/api/copy-app", func(body) (any, error) {
		d := a.settings().BackupDir
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
		return nil, a.pf.CopyExe(d)
	})
	post("/api/pick-folder", func(b body) (any, error) {
		p, err := a.pf.PickFolder(b.Title, b.Start)
		return map[string]string{"path": p}, err
	})
	post("/api/open-backups", func(body) (any, error) {
		d := a.settings().BackupDir
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
		return nil, a.pf.OpenFolder(d)
	})

	// Only the app's own window may talk to it: loopback host, secret cookie, same origin.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != a.host {
			http.Error(w, "forbidden", 403)
			return
		}
		if t := r.URL.Query().Get("t"); t != "" && t == a.token {
			http.SetCookie(w, &http.Cookie{Name: "ws", Value: a.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", 302)
			return
		}
		c, err := r.Cookie("ws")
		if err != nil || c.Value != a.token {
			http.Error(w, "forbidden", 403)
			return
		}
		if o := r.Header.Get("Origin"); r.Method != "GET" && o != "http://"+a.host {
			http.Error(w, "forbidden", 403)
			return
		}
		a.mu.Lock()
		a.lastHit = time.Now()
		a.mu.Unlock()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		m.ServeHTTP(w, r)
	})
}
