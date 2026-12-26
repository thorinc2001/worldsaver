package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type Schedule struct {
	Enabled bool     `json:"enabled"`
	Every   string   `json:"every"` // hours, daily, weekly
	Hours   int      `json:"hours"`
	Time    string   `json:"time"`
	Day     string   `json:"day"`
	All     bool     `json:"all"`
	Worlds  []string `json:"worlds"` // world keys
}

type Settings struct {
	BackupDir string   `json:"backupDir"`
	Keep      int      `json:"keep"`
	Folders   []string `json:"folders"`
	Schedule  Schedule `json:"schedule"`
}

type RunItem struct {
	Name    string `json:"name"`
	Edition string `json:"edition"`
	Status  string `json:"status"` // ok, unchanged, skipped, failed, waiting
	Message string `json:"message,omitempty"`
}

type Run struct {
	Time    int64     `json:"time"`
	Trigger string    `json:"trigger"`
	Error   string    `json:"error,omitempty"`
	Items   []RunItem `json:"items"`
}

type Store struct{ Dir string }

func (s Store) write(name string, v any) error {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	p := filepath.Join(s.Dir, name)
	if err := os.WriteFile(p+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

func (s Store) Load(p Paths) Settings {
	st := Settings{Keep: 10, Schedule: Schedule{Every: "daily", Hours: 6, Time: "20:00", Day: "Friday", All: true}}
	if b, err := os.ReadFile(filepath.Join(s.Dir, "settings.json")); err == nil {
		json.Unmarshal(b, &st)
	}
	if st.BackupDir == "" {
		st.BackupDir = filepath.Join(p.Documents, "World Saver Backups")
	}
	if st.Folders == nil {
		st.Folders = []string{}
	}
	if st.Schedule.Worlds == nil {
		st.Schedule.Worlds = []string{}
	}
	return st
}

func (s Store) Save(st Settings) error { return s.write("settings.json", st) }

func (s Store) Runs() []Run {
	r := []Run{}
	if b, err := os.ReadFile(filepath.Join(s.Dir, "history.json")); err == nil {
		json.Unmarshal(b, &r)
	}
	return r
}

func (s Store) AddRun(r Run) {
	r.Time = time.Now().UnixMilli()
	l := append([]Run{r}, s.Runs()...)
	if len(l) > 50 {
		l = l[:50]
	}
	s.write("history.json", l)
}
