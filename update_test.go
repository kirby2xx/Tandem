package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestUpdate(t *testing.T) {
	for v, want := range map[string]bool{appVersion: false, "0.9.9": false, "99.0.0": true, "v99": true} {
		if newer(v, appVersion) != want {
			t.Error(v)
		}
	}
	body := []byte("MZnew program")
	good := fmt.Sprintf("%x", sha256.Sum256(body))
	sum, file := good, "Tandem-99.0.0.exe"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "latest.json") {
			fmt.Fprintf(w, `{"version":"99.0.0","file":%q,"sha256":%q}`, file, sum)
			return
		}
		w.Write(body)
	}))
	defer s.Close()
	defer func(old string) { updateBase = old }(updateBase)
	updateBase = s.URL + "/"
	exe := t.TempDir() + "/Tandem.exe"
	read := func() string { b, _ := os.ReadFile(exe); return string(b) }
	_ = os.WriteFile(exe, []byte("MZold"), 0o755)
	sum = strings.Repeat("0", 64)
	if installUpdate(exe) == nil || read() != "MZold" {
		t.Error("a damaged download was accepted")
	}
	sum, file = good, "../evil.exe"
	if installUpdate(exe) == nil || read() != "MZold" {
		t.Error("a path outside the folder was accepted")
	}
	file = "Tandem-99.0.0.exe"
	if err := installUpdate(exe); err != nil || read() != string(body) {
		t.Error("good update refused", err)
	}
}
