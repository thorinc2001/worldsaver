package engine

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func tagStr(o binary.ByteOrder, s string) []byte {
	b := make([]byte, 2)
	o.PutUint16(b, uint16(len(s)))
	return append(b, s...)
}
func nameTag(o binary.ByteOrder, t byte, n string) []byte { return append([]byte{t}, tagStr(o, n)...) }

func levelDat(edition, name string) []byte {
	o := order(edition).(binary.AppendByteOrder)
	bo := order(edition)
	var b bytes.Buffer
	b.Write(nameTag(bo, 10, ""))
	if edition == Java {
		b.Write(nameTag(bo, 10, "Data"))
	}
	b.Write(nameTag(bo, 8, "LevelName"))
	b.Write(tagStr(bo, name))
	b.Write(nameTag(bo, 3, "GameType"))
	b.Write(o.AppendUint32(nil, 1))
	b.Write(nameTag(bo, 4, "LastPlayed"))
	b.Write(o.AppendUint64(nil, 1766000000))
	b.Write(nameTag(bo, 12, "Longs"))
	b.Write(o.AppendUint32(nil, 2))
	b.Write(make([]byte, 16))
	if edition == Java {
		b.WriteByte(0)
	}
	b.WriteByte(0)
	var f bytes.Buffer
	if edition == Bedrock {
		f.Write(binary.LittleEndian.AppendUint32(nil, 10))
		f.Write(binary.LittleEndian.AppendUint32(nil, uint32(b.Len())))
		f.Write(b.Bytes())
	} else {
		z := gzip.NewWriter(&f)
		z.Write(b.Bytes())
		z.Close()
	}
	return f.Bytes()
}

func put(t *testing.T, p string, b []byte) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) Paths {
	h := t.TempDir()
	p := Paths{Home: h, AppData: filepath.Join(h, "AppData", "Roaming"), Local: filepath.Join(h, "AppData", "Local"), Documents: filepath.Join(h, "Documents")}
	j := filepath.Join(p.AppData, ".minecraft", "saves", "New World")
	put(t, filepath.Join(j, "level.dat"), levelDat(Java, "Castle: Kéep?"))
	put(t, filepath.Join(j, "region", "r.0.0.mca"), bytes.Repeat([]byte("chunk"), 9000))
	put(t, filepath.Join(j, "session.lock"), []byte("x"))
	os.MkdirAll(filepath.Join(j, "data"), 0o755)
	mj := filepath.Join(p.AppData, "Minecraft Bedrock", "Users", "123", "games", "com.mojang")
	b := filepath.Join(mj, "minecraftWorlds", "aB3_x=")
	put(t, filepath.Join(b, "level.dat"), levelDat(Bedrock, "Rowan"))
	put(t, filepath.Join(b, "levelname.txt"), []byte("§aRowan"))
	put(t, filepath.Join(b, "db", "000001.ldb"), bytes.Repeat([]byte{1, 2, 3}, 500))
	put(t, filepath.Join(b, "world_behavior_packs.json"), []byte(`[{"pack_id":"AAAA","version":[1,0,0]}]`))
	put(t, filepath.Join(p.AppData, "Minecraft Bedrock", "Users", "Shared", "games", "com.mojang", "development_behavior_packs", "RowanBP", "manifest.json"),
		[]byte("// hi\n"+`{"header":{"uuid":"aaaa","version":[1,0,0],"name":"http://x"}}`))
	return p
}

func find(t *testing.T, ws []World, ed string) World {
	for _, w := range ws {
		if w.Edition == ed {
			return w
		}
	}
	t.Fatal("no world", ed)
	return World{}
}

func place(ps []Place, id string) Place {
	for _, p := range ps {
		if p.ID == id {
			return p
		}
	}
	return Place{}
}

func np(_, _ int64) {}

func TestRoundTrip(t *testing.T) {
	p := setup(t)
	root := filepath.Join(p.Documents, "B")
	places, ws := Scan(p, nil)
	if len(ws) != 2 {
		t.Fatalf("%+v", ws)
	}
	for _, ed := range []string{Java, Bedrock} {
		w := find(t, ws, ed)
		if w.Mode != "Creative" || strings.Contains(w.Name, "§") {
			t.Fatalf("%+v", w)
		}
		b, err := BackupWorld(context.Background(), w, root, "manual", np)
		if err != nil {
			t.Fatal(err)
		}
		before, _ := Fingerprint(w)
		pl := place(places, w.PlaceID)
		// copy
		n, err := Restore(context.Background(), p, *b, pl, "copy", root, np)
		if err != nil || !strings.HasSuffix(n, "(restored)") {
			t.Fatal(n, err)
		}
		_, ws2 := Scan(p, nil)
		ok := false
		for _, x := range ws2 {
			if x.Edition == ed && x.Name == w.Name+" (restored)" && x.Folder != w.Folder {
				ok = true
				m, err := readLevel(filepath.Join(x.Dir, "level.dat"), ed)
				if err != nil {
					t.Fatal(err)
				}
				if ed == Java {
					m = sub(m, "Data")
				}
				if m["LevelName"] != x.Name || m["LastPlayed"] != int64(1766000000) {
					t.Fatalf("%v", m)
				}
			}
		}
		if !ok {
			t.Fatalf("copy missing %+v", ws2)
		}
		// damage, then replace
		put(t, filepath.Join(w.Dir, "junk.txt"), []byte("junk"))
		os.Remove(filepath.Join(w.Dir, "level.dat"))
		put(t, filepath.Join(w.Dir, "level.dat_old"), levelDat(ed, "broken"))
		if _, err := Restore(context.Background(), p, *b, pl, "replace", root, np); err != nil {
			t.Fatal(err)
		}
		if ed == Java {
			if after, _ := Fingerprint(w); after != before {
				t.Fatal("restored world differs")
			}
		} else if !isFile(filepath.Join(w.Dir, "behavior_packs", "ws0_RowanBP", "manifest.json")) {
			t.Fatal("pack not carried")
		}
		if isFile(filepath.Join(w.Dir, "junk.txt")) || isFile(filepath.Join(w.Dir, manifestName)) {
			t.Fatal("leftovers")
		}
		for _, d := range subdirs(pl.Dir) {
			if strings.HasPrefix(filepath.Base(d), tmpPrefix) {
				t.Fatal("temp left", d)
			}
		}
	}
	saved := 0
	for _, b := range ListBackups(root) {
		if b.Trigger == "before-restore" {
			saved++
		}
	}
	if saved != 2 {
		t.Fatal("safety copies", saved)
	}
	// new PC, other user name: same keys
	p2 := setup(t)
	_, w2 := Scan(p2, nil)
	if find(t, w2, Java).Key != find(t, ws, Java).Key {
		t.Fatal("key changed")
	}
}

func TestBedrockSkipsInstalledPack(t *testing.T) {
	p := setup(t)
	places, ws := Scan(p, nil)
	w := find(t, ws, Bedrock)
	b, err := BackupWorld(context.Background(), w, filepath.Join(p.Documents, "B"), "manual", np)
	if err != nil {
		t.Fatal(err)
	}
	pl := place(places, w.PlaceID)
	put(t, filepath.Join(pl.Root, "behavior_packs", "R", "manifest.json"), []byte(`{"header":{"uuid":"aaaa","version":[1,0,0]}}`))
	os.RemoveAll(w.Dir)
	if _, err := Restore(context.Background(), p, *b, pl, "", "", np); err != nil {
		t.Fatal(err)
	}
	if isDir(filepath.Join(w.Dir, "behavior_packs", "ws0_RowanBP")) {
		t.Fatal("duplicate pack")
	}
	f, _ := Fingerprint(w)
	if f != b.Fingerprint {
		t.Fatal("differs")
	}
}

func TestDamagedAndHostileArchives(t *testing.T) {
	p := setup(t)
	places, ws := Scan(p, nil)
	w := find(t, ws, Java)
	root := filepath.Join(p.Documents, "B")
	b, _ := BackupWorld(context.Background(), w, root, "manual", np)
	raw, _ := os.ReadFile(b.Path)
	bad := append([]byte{}, raw...)
	for i := 200; i < 260; i++ {
		bad[i] ^= 0xff
	}
	put(t, b.Path, bad)
	fp, _ := Fingerprint(w)
	if _, err := Restore(context.Background(), p, *b, place(places, w.PlaceID), "replace", root, np); err == nil {
		t.Fatal("damaged backup accepted")
	}
	if a, _ := Fingerprint(w); a != fp {
		t.Fatal("world touched by failed restore")
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	o, _ := z.Create("New World/../../../evil.txt")
	o.Write([]byte("x"))
	z.Close()
	put(t, b.Path, buf.Bytes())
	if _, err := Restore(context.Background(), p, *b, place(places, w.PlaceID), "copy", root, np); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatal(err)
	}
}

func TestPruneKeepsManual(t *testing.T) {
	p := setup(t)
	_, ws := Scan(p, nil)
	w := find(t, ws, Java)
	root := filepath.Join(p.Documents, "B")
	for i, tr := range []string{"manual", "scheduled", "scheduled", "scheduled"} {
		if _, err := BackupWorld(context.Background(), w, root, tr, np); err != nil {
			t.Fatal(i, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	Prune(root, w.Key, 2)
	if n := len(ListBackups(root)); n != 3 {
		t.Fatal(n)
	}
}

func TestCancelLeavesNothing(t *testing.T) {
	p := setup(t)
	_, ws := Scan(p, nil)
	ctx, c := context.WithCancel(context.Background())
	c()
	root := filepath.Join(p.Documents, "B")
	if _, err := BackupWorld(ctx, find(t, ws, Java), root, "manual", np); err == nil {
		t.Fatal("not cancelled")
	}
	filepath.WalkDir(root, func(p string, e os.DirEntry, _ error) error {
		if !e.IsDir() {
			t.Fatal("left", p)
		}
		return nil
	})
}

func TestGarbageLevelDat(t *testing.T) {
	for i := 0; i < 4000; i++ {
		b := levelDat(Bedrock, "x")[8:]
		b[i%len(b)] ^= byte(i*7 + 1)
		parseNBT(b[:len(b)-i%9], binary.LittleEndian)
	}
}

// A damaged world can't be backed up before it is replaced, so its files must stay on the PC.
func TestReplaceKeepsDamagedWorld(t *testing.T) {
	p := setup(t)
	root := filepath.Join(p.Documents, "B")
	places, ws := Scan(p, nil)
	for _, ed := range []string{Java, Bedrock} {
		w := find(t, ws, ed)
		b, err := BackupWorld(context.Background(), w, root, "manual", np)
		if err != nil {
			t.Fatal(err)
		}
		for _, old := range []string{" (old)", " (old 2)"} {
			if err := os.Remove(filepath.Join(w.Dir, "level.dat")); err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(w.Dir, "precious"), []byte(old))
			if _, err := Restore(context.Background(), p, *b, place(places, w.PlaceID), "replace", root, np); err != nil {
				t.Fatal(err)
			}
			if !isWorld(w.Dir) || isFile(filepath.Join(w.Dir, "precious")) {
				t.Fatal("the backup was not restored")
			}
			if got, err := os.ReadFile(filepath.Join(w.Dir+old, "precious")); err != nil || string(got) != old {
				t.Fatalf("the damaged world was lost: %q %v", got, err)
			}
		}
	}
	if _, ws = Scan(p, nil); len(ws) != 2 {
		t.Errorf("%d worlds listed, want 2", len(ws))
	}
}
