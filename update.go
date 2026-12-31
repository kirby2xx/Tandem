package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Updates come from the releases of this repository and nowhere else.
var updateAPI = "https://api.github.com/repos/kirby2xx/Tandem/releases/latest"

type release struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Size   int64  `json:"size"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

var errNoReleases = errors.New("no releases")

func latestRelease() (*release, error) {
	c := &http.Client{Timeout: 15 * time.Second}
	res, err := c.Get(updateAPI)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return nil, errNoReleases
	}
	if res.StatusCode != 200 {
		return nil, errors.New(res.Status)
	}
	var r release
	return &r, json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&r)
}

func newer(tag, than string) bool {
	parse := func(s string) (v [3]int) {
		for i, p := range strings.SplitN(strings.TrimPrefix(strings.TrimSpace(s), "v"), ".", 3) {
			v[i], _ = strconv.Atoi(p)
		}
		return
	}
	a, b := parse(tag), parse(than)
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// checkUpdate returns the newer version's number, or "" when this is current.
func checkUpdate() (string, error) {
	r, err := latestRelease()
	if errors.Is(err, errNoReleases) {
		return "", errors.New("No updates have been published yet.")
	}
	if err != nil {
		log.Println("update check:", err)
		return "", errors.New("Couldn't check for updates. Check your internet connection and try again.")
	}
	if !newer(r.Tag, appVersion) {
		return "", nil
	}
	return strings.TrimPrefix(r.Tag, "v"), nil
}

// installUpdate swaps in the new Tandem.exe. The caller restarts the app.
func installUpdate(exe string) error {
	failed := errors.New("The update didn't download properly, so nothing was changed. Try again.")
	r, err := latestRelease()
	if err != nil || !newer(r.Tag, appVersion) {
		return errors.New("Couldn't get the update. Try again in a few minutes.")
	}
	for _, a := range r.Assets {
		if a.Name != "Tandem.exe" {
			continue
		}
		want, ok := strings.CutPrefix(a.Digest, "sha256:")
		if !ok || !strings.HasPrefix(strings.ToLower(a.URL), strings.ToLower(strings.Replace(strings.TrimSuffix(updateAPI, "/latest"), "api.github.com/repos", "github.com", 1)+"/download/")) {
			return failed
		}
		c := &http.Client{Timeout: 5 * time.Minute}
		res, err := c.Get(a.URL)
		if err != nil {
			log.Println("update download:", err)
			return failed
		}
		defer res.Body.Close()
		b, err := io.ReadAll(io.LimitReader(res.Body, 200<<20))
		sum := sha256.Sum256(b)
		if err != nil || res.StatusCode != 200 || hex.EncodeToString(sum[:]) != strings.ToLower(want) || !strings.HasPrefix(string(b[:min(2, len(b))]), "MZ") {
			log.Println("update download failed its check:", res.Status, len(b), err)
			return failed
		}
		return swapExe(exe, b)
	}
	return failed
}

func swapExe(exe string, b []byte) error {
	blocked := errors.New("Tandem can't write to its own folder. Move Tandem.exe somewhere like Documents and try again.")
	next, old := exe+".new", exe+".old"
	if err := os.WriteFile(next, b, 0o755); err != nil {
		log.Println("update:", err)
		return blocked
	}
	_ = os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		_ = os.Remove(next)
		log.Println("update:", err)
		return blocked
	}
	if err := os.Rename(next, exe); err != nil {
		_ = os.Rename(old, exe)
		log.Println("update:", err)
		return blocked
	}
	return nil
}
