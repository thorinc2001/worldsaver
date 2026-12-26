package engine

import (
	"archive/zip"
	"compress/flate"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	manifestName = "worldsaver.json"
	tmpPrefix    = ".worldsaver-"
	partial      = ".partial"
)

var (
	ErrInUse   = errors.New("this world is open in Minecraft. Save and quit to the title screen, then try again")
	ErrChanged = errors.New("the world changed while it was being copied. Close it in Minecraft and try again")
)

// Manifest is stored inside every backup, so a backup folder explains itself on any PC.
type Manifest struct {
	App         string `json:"app"`
	Format      int    `json:"format"`
	Key         string `json:"key"`
	Edition     string `json:"edition"`
	Source      string `json:"source"`
	Name        string `json:"name"`
	Folder      string `json:"folder"`
	Mode        string `json:"mode"`
	Hardcore    bool   `json:"hardcore"`
	Version     string `json:"version"`
	LastPlayed  int64  `json:"lastPlayed"`
	Created     int64  `json:"created"`
	Trigger     string `json:"trigger"` // manual, scheduled, before-restore
	Files       int    `json:"files"`
	Bytes       int64  `json:"bytes"`
	Icon        string `json:"icon"` // entry name in the archive
	Fingerprint string `json:"fingerprint"`
	Packs       []Pack `json:"packs,omitempty"`
}

// Pack is a behavior or resource pack the Bedrock world uses, copied from the PC into the backup.
type Pack struct {
	UUID    string `json:"uuid"`
	Version string `json:"version"`
	Prefix  string `json:"prefix"`
	src     string
}

type Backup struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Size int64  `json:"size"`
	Manifest
}

type item struct {
	path, name string
	size       int64
	mod        time.Time
	dir        bool
}

func skipFile(edition, rel string) bool {
	return rel == "session.lock" || rel == manifestName || (edition == Bedrock && rel == "db/LOCK")
}

func listFiles(dir, edition string) ([]item, error) {
	var out []item
	err := filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if rel == "." || skipFile(edition, rel) {
			return nil
		}
		if e.IsDir() {
			out = append(out, item{path: p, name: rel + "/", dir: true})
			return nil
		}
		if !e.Type().IsRegular() {
			return nil
		}
		i, err := e.Info()
		if err != nil {
			return err
		}
		out = append(out, item{path: p, name: rel, size: i.Size(), mod: i.ModTime()})
		return nil
	})
	return out, err
}

func fingerprint(items []item) string {
	h := sha256.New()
	for _, i := range items {
		if !i.dir {
			fmt.Fprintf(h, "%s|%d|%d\n", i.name, i.size, i.mod.Unix())
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// Fingerprint changes whenever any file in the world changes.
func Fingerprint(w World) (string, error) {
	l, err := listFiles(w.Dir, w.Edition)
	return fingerprint(l), err
}

func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	s = strings.Trim(s, " .")
	if s == "" {
		s = "World"
	}
	switch strings.ToUpper(strings.SplitN(s, ".", 2)[0]) {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "LPT1", "LPT2", "LPT3":
		s = "_" + s
	}
	return s
}

type packManifest struct {
	Header struct {
		UUID    string `json:"uuid"`
		Version any    `json:"version"`
	} `json:"header"`
}

func verString(v any) string {
	if l, ok := v.([]any); ok {
		var s []string
		for _, x := range l {
			s = append(s, fmt.Sprint(x))
		}
		return strings.Join(s, ".")
	}
	return fmt.Sprint(v)
}

func readPack(dir string) (Pack, bool) {
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return Pack{}, false
	}
	var m packManifest
	if json.Unmarshal(stripComments(b), &m) != nil || m.Header.UUID == "" {
		return Pack{}, false
	}
	return Pack{UUID: strings.ToLower(m.Header.UUID), Version: verString(m.Header.Version), src: dir}, true
}

// Bedrock accepts // and /* */ comments in pack manifests; Go's JSON reader does not.
func stripComments(b []byte) []byte {
	b = []byte(strings.TrimPrefix(string(b), "\ufeff"))
	out := make([]byte, 0, len(b))
	str := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if str {
			out = append(out, c)
			if c == '\\' && i+1 < len(b) {
				i++
				out = append(out, b[i])
			} else if c == '"' {
				str = false
			}
			continue
		}
		if c == '/' && i+1 < len(b) && b[i+1] == '/' {
			for i < len(b) && b[i] != '\n' {
				i++
			}
			out = append(out, '\n')
			continue
		}
		if c == '/' && i+1 < len(b) && b[i+1] == '*' {
			i += 2
			for i+1 < len(b) && !(b[i] == '*' && b[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		str = c == '"'
		out = append(out, c)
	}
	return out
}

var packKinds = []struct{ list, folder string }{{"world_behavior_packs.json", "behavior_packs"}, {"world_resource_packs.json", "resource_packs"}}

// worldPacks finds packs the world uses that live outside the world folder.
// Without them a world with add-ons would not work on another PC.
func worldPacks(w World) []Pack {
	if w.Edition != Bedrock || w.root == "" {
		return nil
	}
	var out []Pack
	for _, k := range packKinds {
		var used []struct {
			ID      string `json:"pack_id"`
			Version any    `json:"version"`
		}
		b, err := os.ReadFile(filepath.Join(w.Dir, k.list))
		if err != nil || json.Unmarshal(stripComments(b), &used) != nil || len(used) == 0 {
			continue
		}
		inside := map[string]bool{}
		for _, d := range subdirs(filepath.Join(w.Dir, k.folder)) {
			if p, ok := readPack(d); ok {
				inside[p.UUID] = true
			}
		}
		roots := []string{w.root}
		// The current Bedrock app keeps development packs in Users\Shared.
		if u := filepath.Dir(filepath.Dir(filepath.Dir(w.root))); strings.EqualFold(filepath.Base(u), "users") {
			for _, d := range subdirs(u) {
				if strings.EqualFold(filepath.Base(d), "shared") {
					roots = append(roots, filepath.Join(d, "games", "com.mojang"))
				}
			}
		}
		have := map[string][]Pack{}
		for _, r := range roots {
			for _, f := range []string{"development_" + k.folder, k.folder} {
				for _, d := range subdirs(filepath.Join(r, f)) {
					if p, ok := readPack(d); ok {
						have[p.UUID] = append(have[p.UUID], p)
					}
				}
			}
		}
		for n, u := range used {
			id := strings.ToLower(u.ID)
			c := have[id]
			if inside[id] || len(c) == 0 {
				continue
			}
			best := c[0]
			for _, p := range c {
				if p.Version == verString(u.Version) {
					best = p
					break
				}
			}
			inside[id] = true
			best.Prefix = fmt.Sprintf("%s/ws%d_%s/", k.folder, n, safeName(filepath.Base(best.src)))
			out = append(out, best)
		}
	}
	return out
}

type Progress func(done, total int64)

// BackupWorld writes one verified archive and returns it. Nothing in the world folder is changed.
func BackupWorld(ctx context.Context, w World, root, trigger string, prog Progress) (*Backup, error) {
	if WorldInUse(w.Edition, w.Dir) {
		return nil, ErrInUse
	}
	files, err := listFiles(w.Dir, w.Edition)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, errors.New("the world folder is empty")
	}
	fp := fingerprint(files)
	now := time.Now()
	prefix, ext, sub := w.Folder+"/", ".zip", "Java"
	if w.Edition == Bedrock {
		prefix, ext, sub = "", ".mcworld", "Bedrock"
	}
	man := Manifest{App: "World Saver", Format: 1, Key: w.Key, Edition: w.Edition, Source: w.Source, Name: w.Name,
		Folder: w.Folder, Mode: w.Mode, Hardcore: w.Hardcore, Version: w.Version, LastPlayed: w.LastPlayed,
		Created: now.UnixMilli(), Trigger: trigger, Fingerprint: fp, Packs: worldPacks(w)}
	if w.Icon != "" {
		man.Icon = prefix + w.Icon
	}
	all := make([]item, 0, len(files))
	for _, f := range files {
		f.name = prefix + f.name
		all = append(all, f)
	}
	for _, p := range man.Packs {
		pf, err := listFiles(p.src, "")
		if err != nil {
			return nil, err
		}
		for _, f := range pf {
			f.name = p.Prefix + f.name
			all = append(all, f)
		}
	}
	for _, f := range all {
		if !f.dir {
			man.Files++
			man.Bytes += f.size
		}
	}
	dir := filepath.Join(root, sub, safeName(w.Name)+" ("+w.Key[:6]+")")
	// Keep using the same folder if the world was renamed.
	for _, d := range subdirs(filepath.Join(root, sub)) {
		if strings.HasSuffix(d, " ("+w.Key[:6]+")") {
			dir = d
			break
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("can't write to the backup folder: %w", err)
	}
	base := safeName(w.Name) + " " + now.Format("2006-01-02 15-04-05")
	final := filepath.Join(dir, base+ext)
	for n := 2; isFile(final); n++ {
		final = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, n, ext))
	}
	tmp := final + partial
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmp)
		}
	}()
	total := man.Bytes * 2 // copy, then verify
	if err := writeArchive(ctx, tmp, all, man, func(d int64) { prog(d, total) }); err != nil {
		return nil, err
	}
	after, err := listFiles(w.Dir, w.Edition)
	if err != nil || fingerprint(after) != fp || WorldInUse(w.Edition, w.Dir) {
		return nil, ErrChanged
	}
	if err := verifyArchive(ctx, tmp, man, func(d int64) { prog(man.Bytes+d, total) }); err != nil {
		return nil, fmt.Errorf("the finished backup failed its check: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil {
		return nil, err
	}
	ok = true
	return readBackup(final)
}

type counter struct {
	ctx  context.Context
	n    int64
	prog func(int64)
}

func (c *counter) Write(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	c.n += int64(len(b))
	c.prog(c.n)
	return len(b), nil
}

func writeArchive(ctx context.Context, dst string, files []item, man Manifest, prog func(int64)) (err error) {
	f, err := os.Create(dst)
	if err != nil {
		return fmt.Errorf("can't write to the backup folder: %w", err)
	}
	defer func() {
		if e := f.Close(); err == nil {
			err = e
		}
	}()
	z := zip.NewWriter(f)
	z.RegisterCompressor(zip.Deflate, func(o io.Writer) (io.WriteCloser, error) { return flate.NewWriter(o, 3) })
	c := &counter{ctx: ctx, prog: prog}
	for _, it := range files {
		h := &zip.FileHeader{Name: it.name, Modified: it.mod, Method: zip.Deflate}
		if it.dir {
			h.Method = zip.Store
			h.Modified = time.Now()
			if _, err := z.CreateHeader(h); err != nil {
				return err
			}
			continue
		}
		switch strings.ToLower(path.Ext(it.name)) {
		case ".png", ".jpg", ".jpeg", ".ogg":
			h.Method = zip.Store
		}
		o, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		in, err := os.Open(it.path)
		if err != nil {
			return ErrInUseOr(err)
		}
		n, err := io.Copy(io.MultiWriter(o, c), in)
		in.Close()
		if err != nil {
			return ErrInUseOr(err)
		}
		if n != it.size {
			return ErrChanged
		}
	}
	o, err := z.CreateHeader(&zip.FileHeader{Name: manifestName, Method: zip.Deflate, Modified: time.Now()})
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(man, "", "  ")
	if _, err := o.Write(b); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	return f.Sync()
}

// ErrInUseOr turns Windows "file is being used" errors into a sentence a player understands.
func ErrInUseOr(err error) error {
	s := err.Error()
	if strings.Contains(s, "being used by another process") || strings.Contains(s, "locked a portion") {
		return ErrInUse
	}
	return err
}

// verifyArchive reads everything back; the zip reader checks each file's checksum.
func verifyArchive(ctx context.Context, p string, man Manifest, prog func(int64)) error {
	z, err := zip.OpenReader(p)
	if err != nil {
		return err
	}
	defer z.Close()
	c := &counter{ctx: ctx, prog: prog}
	files := 0
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, "/") || f.Name == manifestName {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		_, err = io.Copy(c, r)
		r.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
		files++
	}
	if files != man.Files || c.n != man.Bytes {
		return errors.New("some files are missing")
	}
	return nil
}

func readManifest(z *zip.Reader) (Manifest, error) {
	var m Manifest
	for i := len(z.File) - 1; i >= 0; i-- { // written last
		if z.File[i].Name != manifestName {
			continue
		}
		r, err := z.File[i].Open()
		if err != nil {
			return m, err
		}
		defer r.Close()
		if err := json.NewDecoder(io.LimitReader(r, 4<<20)).Decode(&m); err != nil {
			return m, err
		}
		if m.App != "World Saver" || (m.Edition != Java && m.Edition != Bedrock) {
			return m, errors.New("not a World Saver backup")
		}
		if m.Format > 1 {
			return m, errors.New("made by a newer version of World Saver")
		}
		return m, nil
	}
	return m, errors.New("not a World Saver backup")
}

type cached struct {
	size int64
	mod  time.Time
	b    *Backup
}

var (
	cacheMu sync.Mutex
	cache   = map[string]cached{}
)

func readBackup(p string) (*Backup, error) {
	s, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	cacheMu.Lock()
	c, ok := cache[p]
	cacheMu.Unlock()
	if ok && c.size == s.Size() && c.mod.Equal(s.ModTime()) {
		if c.b == nil {
			return nil, errors.New("not a World Saver backup")
		}
		return c.b, nil
	}
	var b *Backup
	z, err := zip.OpenReader(p)
	if err == nil {
		var m Manifest
		m, err = readManifest(&z.Reader)
		z.Close()
		if err == nil {
			b = &Backup{ID: hashID(p), Path: p, Size: s.Size(), Manifest: m}
		}
	}
	cacheMu.Lock()
	cache[p] = cached{s.Size(), s.ModTime(), b}
	cacheMu.Unlock()
	return b, err
}

// ListBackups finds every World Saver backup under a folder, newest first.
func ListBackups(root string) []Backup {
	out := []Backup{}
	filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		x := strings.ToLower(filepath.Ext(p))
		if e.Type().IsRegular() && (x == ".zip" || x == ".mcworld") {
			if b, err := readBackup(p); err == nil {
				out = append(out, *b)
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Created > out[j].Created })
	return out
}

// CleanPartial removes half-written archives left by a power cut or a forced shutdown.
func CleanPartial(root string) {
	filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() && (strings.HasSuffix(p, ".zip"+partial) || strings.HasSuffix(p, ".mcworld"+partial)) {
			if i, err := e.Info(); err == nil && time.Since(i.ModTime()) > 24*time.Hour {
				os.Remove(p)
			}
		}
		return nil
	})
}

// Prune keeps the newest `keep` scheduled backups of a world. Manual backups are never removed.
func Prune(root, key string, keep int) {
	if keep <= 0 {
		return
	}
	n := 0
	for _, b := range ListBackups(root) {
		if b.Key == key && b.Trigger == "scheduled" {
			if n++; n > keep {
				os.Remove(b.Path)
			}
		}
	}
}

func BackupIcon(b Backup) ([]byte, error) {
	if b.Icon == "" {
		return nil, os.ErrNotExist
	}
	z, err := zip.OpenReader(b.Path)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	f, err := z.Open(b.Icon)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 8<<20))
}

func randomFolder() string {
	b := make([]byte, 6)
	rand.Read(b)
	return "WS" + hex.EncodeToString(b)
}

// Restore puts a backup into a worlds folder.
// If the folder is taken: mode "copy" adds it next to the existing world, mode "replace" swaps it
// after first saving the existing world as a backup of its own. A folder that can't be backed up
// because it has no level.dat is kept next to the restored world as "<folder> (old)".
func Restore(ctx context.Context, p Paths, b Backup, dest Place, mode, backupRoot string, prog Progress) (name string, err error) {
	if b.Edition != dest.Edition {
		return "", errors.New("Java and Bedrock worlds use different formats, so this backup can't go there")
	}
	folder := b.Folder
	if folder == "" || folder != filepath.Base(folder) || folder == "." || folder == ".." || strings.ContainsAny(folder, `/\:`) {
		return "", errors.New("the backup has an invalid folder name")
	}
	if err := os.MkdirAll(dest.Dir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(dest.Dir, folder)
	_, serr := os.Lstat(target)
	exists := serr == nil
	if exists && mode != "copy" && mode != "replace" {
		return "", errors.New("a world with this folder already exists")
	}
	if exists && mode == "replace" && WorldInUse(dest.Edition, target) {
		return "", ErrInUse
	}

	tmp := filepath.Join(dest.Dir, tmpPrefix+randomFolder())
	defer os.RemoveAll(tmp)
	if err := extract(ctx, b, dest, tmp, func(d int64) { prog(d, b.Bytes) }); err != nil {
		return "", err
	}
	if !isWorld(tmp) {
		return "", errors.New("the backup has no level.dat, so Minecraft could not open it")
	}
	name = b.Name
	if !exists {
		return name, os.Rename(tmp, target)
	}
	if mode == "copy" {
		if b.Edition == Bedrock {
			target = filepath.Join(dest.Dir, randomFolder())
		} else {
			for n := 2; ; n++ {
				target = filepath.Join(dest.Dir, fmt.Sprintf("%s (%d)", folder, n))
				if _, err := os.Lstat(target); err != nil {
					break
				}
			}
		}
		name = b.Name + " (restored)"
		// A failure here only affects the label, so the restore still goes ahead.
		if e := setLevelName(filepath.Join(tmp, "level.dat"), b.Edition, name); e != nil && b.Edition == Java {
			name = b.Name
		}
		if b.Edition == Bedrock {
			os.WriteFile(filepath.Join(tmp, "levelname.txt"), []byte(name), 0o644)
		}
		return name, os.Rename(tmp, target)
	}
	old := filepath.Join(dest.Dir, tmpPrefix+"old-"+randomFolder())
	saved := isWorld(target)
	if saved {
		cur := ReadWorld(p, dest, target)
		if _, err := BackupWorld(ctx, cur, backupRoot, "before-restore", func(_, _ int64) {}); err != nil {
			return "", fmt.Errorf("nothing was replaced, because the current world could not be saved first: %w", err)
		}
	}
	if !saved {
		old = target + " (old)"
		for n := 2; ; n++ {
			if _, err := os.Lstat(old); os.IsNotExist(err) {
				break
			}
			old = fmt.Sprintf("%s (old %d)", target, n)
		}
	}
	if err := os.Rename(target, old); err != nil {
		return "", fmt.Errorf("nothing was replaced: %w", ErrInUseOr(err))
	}
	if err := os.Rename(tmp, target); err != nil {
		if e := os.Rename(old, target); e != nil {
			return "", fmt.Errorf("the restore stopped; your current world is safe in %s: %w", old, err)
		}
		return "", err
	}
	if saved {
		os.RemoveAll(old)
	}
	return name, nil
}

func extract(ctx context.Context, b Backup, dest Place, tmp string, prog func(int64)) error {
	z, err := zip.OpenReader(b.Path)
	if err != nil {
		return fmt.Errorf("the backup can't be opened: %w", err)
	}
	defer z.Close()
	// Packs already installed here are not copied into the world a second time.
	installed := map[string]bool{}
	for _, pk := range b.Packs {
		kind := strings.SplitN(pk.Prefix, "/", 2)[0]
		for _, f := range []string{kind, "development_" + kind} {
			for _, d := range subdirs(filepath.Join(dest.Root, f)) {
				if have, ok := readPack(d); ok && have.UUID == pk.UUID && have.Version == pk.Version {
					installed[pk.Prefix] = true
				}
			}
		}
	}
	prefix := ""
	if b.Edition == Java {
		prefix = b.Folder + "/"
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	c := &counter{ctx: ctx, prog: prog}
next:
	for _, f := range z.File {
		if f.Name == manifestName {
			continue
		}
		for pre := range installed {
			if strings.HasPrefix(f.Name, pre) {
				continue next
			}
		}
		rel, ok := strings.CutPrefix(f.Name, prefix)
		if !ok {
			return errors.New("the backup contains unexpected files")
		}
		if rel = strings.TrimSuffix(rel, "/"); rel == "" {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(rel)) || strings.Contains(rel, `\`) {
			return errors.New("the backup contains an unsafe file path")
		}
		out := filepath.Join(tmp, filepath.FromSlash(rel))
		if strings.HasSuffix(f.Name, "/") {
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		if err := extractFile(f, out, c); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
	}
	return nil
}

func extractFile(f *zip.File, out string, c *counter) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	o, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err = io.Copy(io.MultiWriter(o, c), r); err != nil {
		o.Close()
		return err
	}
	if err := o.Close(); err != nil {
		return err
	}
	return os.Chtimes(out, f.Modified, f.Modified)
}
