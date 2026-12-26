package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"worldsaver/engine"
)

type fakePlatform struct {
	platform
	home string
}

func (f fakePlatform) Paths() engine.Paths {
	return engine.Paths{Home: f.home, AppData: filepath.Join(f.home, "Roaming"), Local: filepath.Join(f.home, "Local"), Documents: filepath.Join(f.home, "Documents")}
}
func (f fakePlatform) DataDir() string { return filepath.Join(f.home, "data") }

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func finish(t *testing.T, a *App) []engine.RunItem {
	t.Helper()
	for range 500 {
		if !a.busy() {
			return a.job.Items
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the job did not finish")
	return nil
}

// Three worlds: A and B are in the normal folder. The third is also called A, but comes from a
// launcher that is gone, so it is restored to the normal folder too.
func batch(t *testing.T) (a *App, saves string, rs []restore) {
	pf := fakePlatform{home: t.TempDir()}
	saves = filepath.Join(pf.Paths().AppData, ".minecraft", "saves")
	prism := filepath.Join(pf.Paths().AppData, "PrismLauncher", "instances", "Pack")
	write(t, filepath.Join(saves, "A", "level.dat"), "A saved")
	write(t, filepath.Join(saves, "B", "level.dat"), "B saved")
	write(t, filepath.Join(prism, "saves", "A", "level.dat"), "other A saved")
	a = newApp(pf)
	_, ws := a.scan()
	if len(ws) != 3 {
		t.Fatalf("%+v", ws)
	}
	bk := map[string]engine.Backup{}
	for _, w := range ws {
		b, err := engine.BackupWorld(context.Background(), w, a.settings().BackupDir, "manual", func(_, _ int64) {})
		if err != nil {
			t.Fatal(err)
		}
		bk[read(t, filepath.Join(w.Dir, "level.dat"))] = *b
	}
	os.RemoveAll(prism)
	a.scan()
	var dest string
	for _, p := range a.places {
		if p.Dir == saves {
			dest = p.ID
		}
	}
	rs, err := a.restores([]restoreItem{{bk["A saved"].ID, dest}, {bk["other A saved"].ID, dest}, {bk["B saved"].ID, dest}})
	if err != nil {
		t.Fatal(err)
	}
	return a, saves, rs
}

func expect(t *testing.T, saves string, want map[string]string) {
	t.Helper()
	es, _ := os.ReadDir(saves)
	if len(es) != len(want) {
		t.Errorf("found %v, want %v", es, want)
	}
	for f, s := range want {
		if got := read(t, filepath.Join(saves, f, "level.dat")); got != s {
			t.Errorf("%s: %q, want %q", f, got, s)
		}
	}
}

func statuses(items []engine.RunItem) (s string) {
	for _, i := range items {
		s += i.Status + " "
	}
	return s
}

func TestRestoreManyToEmptyPC(t *testing.T) {
	for _, mode := range []string{"copy", "replace", "skip"} {
		a, saves, rs := batch(t)
		os.RemoveAll(saves)
		if err := a.restoreJob(rs, mode); err != nil {
			t.Fatal(err)
		}
		if s := statuses(finish(t, a)); s != "ok ok ok " || a.job.Percent != 100 {
			t.Errorf("%s: %s %v", mode, s, a.job)
		}
		// Same folder name twice: both must survive.
		expect(t, saves, map[string]string{"A": "A saved", "A (2)": "other A saved", "B": "B saved"})
	}
}

func TestRestoreManyReplace(t *testing.T) {
	a, saves, rs := batch(t)
	write(t, filepath.Join(saves, "A", "level.dat"), "A played on")
	n := len(engine.ListBackups(a.settings().BackupDir))
	if err := a.restoreJob(rs, "replace"); err != nil {
		t.Fatal(err)
	}
	if s := statuses(finish(t, a)); s != "ok ok ok " {
		t.Error(s, a.job.Items)
	}
	expect(t, saves, map[string]string{"A": "A saved", "A (2)": "other A saved", "B": "B saved"})
	if got := len(engine.ListBackups(a.settings().BackupDir)); got != n+2 {
		t.Errorf("%d backups, want the 2 replaced worlds saved as well as the first %d", got, n)
	}
}

func TestRestoreManySkipAndFailure(t *testing.T) {
	a, saves, rs := batch(t)
	write(t, filepath.Join(saves, "A", "level.dat"), "A played on")
	os.RemoveAll(filepath.Join(saves, "B"))
	rs[1].dest = nil // one world with nowhere to go must not stop the others
	if err := a.restoreJob(rs, "skip"); err != nil {
		t.Fatal(err)
	}
	if s := statuses(finish(t, a)); s != "skipped failed ok " {
		t.Error(s, a.job.Items)
	}
	expect(t, saves, map[string]string{"A": "A played on", "B": "B saved"})
}

func TestRestoresRejectsUnknown(t *testing.T) {
	a, _, _ := batch(t)
	if _, err := a.restores(nil); err == nil {
		t.Error("an empty list was accepted")
	}
	if _, err := a.restores([]restoreItem{{"nope", ""}}); err == nil {
		t.Error("an unknown backup was accepted")
	}
}
