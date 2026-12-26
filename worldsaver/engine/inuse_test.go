package engine

import (
	"context"
	"path/filepath"
	"testing"
)

func TestInUse(t *testing.T) {
	p := setup(t)
	places, ws := Scan(p, nil)
	w := find(t, ws, Java)
	root := filepath.Join(p.Documents, "B")
	b, err := BackupWorld(context.Background(), w, root, "manual", np)
	if err != nil {
		t.Fatal(err)
	}
	defer lockForTest(t, filepath.Join(w.Dir, "session.lock"))()
	if _, err := BackupWorld(context.Background(), w, root, "manual", np); err != ErrInUse {
		t.Fatal(err)
	}
	if _, err := Restore(context.Background(), p, *b, place(places, w.PlaceID), "replace", root, np); err != ErrInUse {
		t.Fatal(err)
	}
}
