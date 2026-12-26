package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"io/fs"
	"net"
	"net/http"
)

//go:embed ui
var uiFiles embed.FS

func uiHandler() http.Handler {
	s, _ := fs.Sub(uiFiles, "ui")
	return http.FileServer(http.FS(s))
}

// serve starts the private local server and returns the address to open.
func (a *App) serve(addr string) (string, error) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return "", err
	}
	b := make([]byte, 24)
	rand.Read(b)
	a.token, a.host = hex.EncodeToString(b), l.Addr().String()
	go http.Serve(l, a.handler())
	go func() {
		apps := a.pf.GameApps()
		a.mu.Lock()
		a.apps = apps
		a.mu.Unlock()
		close(a.appsOK)
	}()
	return "http://" + a.host + "/?t=" + a.token, nil
}
