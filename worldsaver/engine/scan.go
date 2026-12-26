package engine

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	Java    = "java"
	Bedrock = "bedrock"
)

// Place is one folder on this PC that holds (or can hold) worlds.
type Place struct {
	ID      string `json:"id"`
	Edition string `json:"edition"`
	Label   string `json:"label"`
	Dir     string `json:"dir"`  // folder that contains the world folders
	Root    string `json:"root"` // .minecraft or com.mojang folder
	Exists  bool   `json:"exists"`
	Target  bool   `json:"target"` // offered when restoring
	Custom  bool   `json:"custom"`
	Worlds  int    `json:"worlds"`
}

type World struct {
	ID         string `json:"id"`
	Key        string `json:"key"` // stays the same if the Windows user name changes
	PlaceID    string `json:"placeId"`
	Edition    string `json:"edition"`
	Source     string `json:"source"`
	Dir        string `json:"dir"`
	Folder     string `json:"folder"`
	Name       string `json:"name"`
	LastPlayed int64  `json:"lastPlayed"` // ms
	Mode       string `json:"mode"`
	Hardcore   bool   `json:"hardcore"`
	Version    string `json:"version"`
	Size       int64  `json:"size"`
	Icon       string `json:"icon"` // file name inside the world folder
	InUse      bool   `json:"inUse"`
	root       string
}

// Paths are the Windows folders everything is found from.
type Paths struct{ Home, AppData, Local, Documents string }

func hashID(s string) string {
	h := sha1.Sum([]byte(strings.ToLower(filepath.ToSlash(s))))
	return hex.EncodeToString(h[:6])
}

func isDir(p string) bool  { s, err := os.Stat(p); return err == nil && s.IsDir() }
func isFile(p string) bool { s, err := os.Stat(p); return err == nil && s.Mode().IsRegular() }

func subdirs(p string) []string {
	es, _ := os.ReadDir(p)
	var out []string
	for _, e := range es {
		if e.IsDir() || e.Type()&os.ModeSymlink != 0 || e.Type()&os.ModeIrregular != 0 {
			if d := filepath.Join(p, e.Name()); isDir(d) {
				out = append(out, d)
			}
		}
	}
	return out
}

// FindPlaces looks everywhere Minecraft is known to keep worlds.
func FindPlaces(p Paths, custom []string) []Place {
	var out []Place
	seen := map[string]bool{}
	add := func(edition, label, root, dirName string, always, target, isCustom bool) {
		dir := root
		if dirName != "" {
			dir = filepath.Join(root, dirName)
		}
		if !always && !isDir(root) {
			return
		}
		k := strings.ToLower(filepath.Clean(dir))
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, Place{ID: hashID(dir), Edition: edition, Label: label, Dir: dir, Root: root,
			Exists: isDir(root), Target: target, Custom: isCustom})
	}

	// --- Bedrock ---
	gdk := func(folder, label string) {
		for _, u := range subdirs(filepath.Join(p.AppData, folder, "Users")) {
			mojang := filepath.Join(u, "games", "com.mojang")
			shared := strings.EqualFold(filepath.Base(u), "shared")
			if shared && len(subdirs(filepath.Join(mojang, "minecraftWorlds"))) == 0 {
				continue
			}
			add(Bedrock, label, mojang, "minecraftWorlds", false, !shared, false)
		}
	}
	uwp := func(pkg, label string, target bool) {
		add(Bedrock, label, filepath.Join(p.Local, "Packages", pkg, "LocalState", "games", "com.mojang"), "minecraftWorlds", false, target, false)
	}
	gdk("Minecraft Bedrock", "Bedrock Edition")
	hasGDK := len(out) > 0
	if hasGDK {
		uwp("Microsoft.MinecraftUWP_8wekyb3d8bbwe", "Bedrock Edition (old save folder)", false)
	} else {
		uwp("Microsoft.MinecraftUWP_8wekyb3d8bbwe", "Bedrock Edition", true)
	}
	gdk("Minecraft Bedrock Preview", "Bedrock Preview")
	uwp("Microsoft.MinecraftWindowsBeta_8wekyb3d8bbwe", "Bedrock Preview (old save folder)", false)
	add(Bedrock, "Minecraft Education", filepath.Join(p.AppData, "Minecraft Education Edition", "games", "com.mojang"), "minecraftWorlds", false, true, false)
	uwp("Microsoft.MinecraftEducationEdition_8wekyb3d8bbwe", "Minecraft Education", true)

	// Several accounts on one PC: number them so they can be told apart.
	count := map[string]int{}
	for _, x := range out {
		count[x.Label]++
	}
	n := map[string]int{}
	for i := range out {
		if l := out[i].Label; count[l] > 1 {
			n[l]++
			out[i].Label = fmt.Sprintf("%s (account %d)", l, n[l])
		}
	}

	// --- Java ---
	mc := filepath.Join(p.AppData, ".minecraft")
	add(Java, "Java Edition", mc, "saves", true, true, false)
	for _, f := range []string{"launcher_profiles.json", "launcher_profiles_microsoft_store.json"} {
		var lp struct {
			Profiles map[string]struct {
				Name    string `json:"name"`
				GameDir string `json:"gameDir"`
			} `json:"profiles"`
		}
		if b, err := os.ReadFile(filepath.Join(mc, f)); err == nil && json.Unmarshal(b, &lp) == nil {
			keys := make([]string, 0, len(lp.Profiles))
			for k := range lp.Profiles {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if pr := lp.Profiles[k]; pr.GameDir != "" {
					name := pr.Name
					if name == "" {
						name = filepath.Base(pr.GameDir)
					}
					add(Java, "Java – "+name, pr.GameDir, "saves", false, true, false)
				}
			}
		}
	}
	inst := func(launcher, dir string, inner ...string) {
		for _, d := range subdirs(dir) {
			name := filepath.Base(d)
			if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				continue
			}
			for _, in := range append(inner, "") {
				root := filepath.Join(d, in)
				if in != "" && !isDir(root) {
					continue
				}
				add(Java, launcher+" – "+name, root, "saves", false, true, false)
				break
			}
		}
	}
	inst("Prism Launcher", filepath.Join(p.AppData, "PrismLauncher", "instances"), "minecraft", ".minecraft")
	inst("PolyMC", filepath.Join(p.AppData, "PolyMC", "instances"), "minecraft", ".minecraft")
	inst("CurseForge", filepath.Join(p.Home, "curseforge", "minecraft", "Instances"))
	inst("CurseForge", filepath.Join(p.Documents, "Curse", "Minecraft", "Instances"))
	inst("Modrinth", filepath.Join(p.AppData, "ModrinthApp", "profiles"))
	inst("Modrinth", filepath.Join(p.AppData, "com.modrinth.theseus", "profiles"))
	inst("ATLauncher", filepath.Join(p.AppData, "ATLauncher", "instances"))
	inst("GDLauncher", filepath.Join(p.AppData, "gdlauncher_carbon", "data", "instances"), "instance")
	inst("GDLauncher", filepath.Join(p.AppData, "gdlauncher_next", "instances"))
	inst("FTB", filepath.Join(p.Local, ".ftba", "instances"))
	inst("Technic", filepath.Join(p.AppData, ".technic", "modpacks"))

	// --- Folders the user added ---
	for _, c := range custom {
		found := false
		for _, s := range []string{"", "saves", "worlds", "minecraftWorlds", "games/com.mojang/minecraftWorlds"} {
			dir := filepath.Join(c, filepath.FromSlash(s))
			for _, w := range subdirs(dir) {
				if isWorld(w) {
					add(editionOf(w), filepath.Base(c), dir, "", false, true, true)
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found && isWorld(c) {
			add(editionOf(c), filepath.Base(filepath.Dir(c)), filepath.Dir(c), "", false, true, true)
			found = true
		}
		if !found { // keep it visible; it may be an empty folder or an unplugged drive
			add(Java, filepath.Base(c), c, "", true, false, true)
		}
	}
	return out
}

func isWorld(d string) bool {
	return isFile(filepath.Join(d, "level.dat")) || isFile(filepath.Join(d, "level.dat_old"))
}

func editionOf(d string) string {
	if isDir(filepath.Join(d, "db")) || isFile(filepath.Join(d, "levelname.txt")) {
		return Bedrock
	}
	return Java
}

// worldKey identifies a world the same way on a different Windows account.
func worldKey(p Paths, edition, dir string) string {
	d := filepath.ToSlash(dir)
	for _, b := range []struct{ tag, path string }{{"%appdata%", p.AppData}, {"%localappdata%", p.Local}, {"%documents%", p.Documents}, {"%home%", p.Home}} {
		if base := filepath.ToSlash(b.path); base != "" && len(d) > len(base) && strings.EqualFold(d[:len(base)], base) && d[len(base)] == '/' {
			d = b.tag + d[len(base):]
			break
		}
	}
	return hashID(edition + "|" + d)
}

// Scan returns every place and every world in it.
func Scan(p Paths, custom []string) ([]Place, []World) {
	places := FindPlaces(p, custom)
	worlds := []World{}
	for i := range places {
		pl := &places[i]
		for _, d := range subdirs(pl.Dir) {
			if strings.HasPrefix(filepath.Base(d), tmpPrefix) || !isWorld(d) {
				continue
			}
			w := ReadWorld(p, *pl, d)
			worlds = append(worlds, w)
			pl.Worlds++
		}
	}
	sort.SliceStable(worlds, func(i, j int) bool { return worlds[i].LastPlayed > worlds[j].LastPlayed })
	return places, worlds
}

var formatCode = regexp.MustCompile(`§.`)

func cleanName(s string) string { return strings.TrimSpace(formatCode.ReplaceAllString(s, "")) }

func ReadWorld(p Paths, pl Place, dir string) World {
	w := World{ID: hashID(dir), Key: worldKey(p, pl.Edition, dir), PlaceID: pl.ID, Edition: pl.Edition,
		Source: pl.Label, Dir: dir, Folder: filepath.Base(dir), root: pl.Root}
	level := filepath.Join(dir, "level.dat")
	m, err := readLevel(level, pl.Edition)
	if err != nil {
		m, _ = readLevel(level+"_old", pl.Edition)
	}
	modes := []string{"Survival", "Creative", "Adventure", "Spectator"}
	mode := func(m map[string]any) {
		if g, ok := num(m, "GameType"); ok {
			if g >= 0 && int(g) < len(modes) {
				w.Mode = modes[g]
			} else if g == 6 {
				w.Mode = "Spectator"
			}
		}
	}
	if pl.Edition == Bedrock {
		if b, err := os.ReadFile(filepath.Join(dir, "levelname.txt")); err == nil {
			w.Name = cleanName(string(b))
		}
		if w.Name == "" && m != nil {
			s, _ := m["LevelName"].(string)
			w.Name = cleanName(s)
		}
		if t, ok := num(m, "LastPlayed"); ok {
			w.LastPlayed = t * 1000
		}
		mode(m)
		if h, _ := num(m, "IsHardcore"); h == 1 {
			w.Hardcore = true
		}
		if l, ok := m["lastOpenedWithVersion"].([]any); ok {
			var parts []string
			for i, v := range l {
				if i < 3 {
					parts = append(parts, fmt.Sprint(v))
				}
			}
			w.Version = strings.Join(parts, ".")
		}
		w.Icon = firstFile(dir, "world_icon.jpeg", "world_icon.jpg", "world_icon.png")
	} else {
		d := sub(m, "Data")
		if d == nil {
			d = m
		}
		s, _ := d["LevelName"].(string)
		w.Name = cleanName(s)
		if t, ok := num(d, "LastPlayed"); ok {
			w.LastPlayed = t
		}
		mode(d)
		if h, _ := num(d, "hardcore"); h == 1 {
			w.Hardcore = true
		}
		if h, _ := num(sub(d, "difficulty_settings"), "hardcore"); h == 1 {
			w.Hardcore = true
		}
		w.Version, _ = sub(d, "Version")["Name"].(string)
		w.Icon = firstFile(dir, "icon.png")
	}
	if w.Name == "" {
		w.Name = w.Folder
	}
	if w.LastPlayed <= 0 {
		if s, err := os.Stat(level); err == nil {
			w.LastPlayed = s.ModTime().UnixMilli()
		}
	}
	filepath.WalkDir(dir, func(_ string, e os.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() {
			if i, err := e.Info(); err == nil {
				w.Size += i.Size()
			}
		}
		return nil
	})
	w.InUse = WorldInUse(w.Edition, dir)
	return w
}

func firstFile(dir string, names ...string) string {
	for _, n := range names {
		if isFile(filepath.Join(dir, n)) {
			return n
		}
	}
	return ""
}

func lockFile(edition, dir string) string {
	if edition == Bedrock {
		return filepath.Join(dir, "db", "LOCK")
	}
	return filepath.Join(dir, "session.lock")
}

// WorldInUse reports whether Minecraft currently has the world open.
func WorldInUse(edition, dir string) bool { return fileLocked(lockFile(edition, dir)) }

// JavaVersions lists the game versions installed by the normal launcher, newest first.
func JavaVersions(p Paths) []string {
	base := filepath.Join(p.AppData, ".minecraft", "versions")
	type v struct {
		n string
		t time.Time
	}
	var vs []v
	for _, d := range subdirs(base) {
		n := filepath.Base(d)
		if s, err := os.Stat(filepath.Join(d, n+".json")); err == nil {
			vs = append(vs, v{n, s.ModTime()})
		}
	}
	sort.Slice(vs, func(i, j int) bool { return vs[i].t.After(vs[j].t) })
	out := []string{}
	for _, x := range vs {
		out = append(out, x.n)
	}
	return out
}
