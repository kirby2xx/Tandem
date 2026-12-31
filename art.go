package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type artSource struct {
	file    string   // already on this PC
	sharper []string // larger version, fetched quietly for next time
	urls    []string // used when there is no local file
	lookup  string   // the game's name, to borrow a picture from Steam's store
	backup  string   // a plainer local picture, when nothing else turns up
}

type artCache struct {
	dir   string
	mu    sync.Mutex
	locks map[string]*sync.Mutex
	miss  map[string]time.Time
	slots chan struct{}
	look  *lookups
}

func newArtCache(dir string) *artCache {
	_ = os.MkdirAll(dir, 0o755)
	return &artCache{dir: dir, locks: map[string]*sync.Mutex{}, miss: map[string]time.Time{}, slots: make(chan struct{}, 6)}
}

func (c *artCache) path(u string) string {
	h := sha1.Sum([]byte(u))
	return filepath.Join(c.dir, hex.EncodeToString(h[:]))
}

func (c *artCache) resolve(kind string, s artSource) string {
	for _, u := range s.sharper {
		if p := c.path(u); exists(p) {
			return p
		}
	}
	if s.file != "" && exists(s.file) {
		if len(s.sharper) > 0 {
			go func() {
				for _, u := range s.sharper {
					if _, err := c.fetch(u); err == nil {
						return
					}
				}
			}()
		}
		return s.file
	}
	for _, u := range s.urls {
		if p, err := c.fetch(u); err == nil {
			return p
		}
	}
	if s.lookup != "" && c.look != nil {
		u := c.look.find(s.lookup).Cover
		if kind == "hero" {
			u = c.look.find(s.lookup).Hero
		}
		if p, err := c.fetch(u); u != "" && err == nil {
			return p
		}
	}
	if s.backup != "" && exists(s.backup) {
		return s.backup
	}
	return ""
}

func exists(p string) bool { st, err := os.Stat(p); return err == nil && st.Size() > 0 && !st.IsDir() }

// artHost limits downloads to the two stores' own picture servers.
func artHost(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	for _, ok := range []string{".steamstatic.com", ".epicgames.com", ".unrealengine.com", ".epicgames.net", ".gamebanana.com", ".thunderstore.io", ".nexusmods.com"} {
		if strings.HasSuffix(h, ok) {
			return true
		}
	}
	return false
}

var artClient = &http.Client{
	Timeout: 20 * time.Second,
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 4 || !artHost(r.URL.String()) {
			return errors.New("redirect refused")
		}
		return nil
	},
}

func (c *artCache) fetch(u string) (string, error) {
	if !artHost(u) {
		return "", errors.New("unexpected picture host")
	}
	p := c.path(u)
	c.mu.Lock()
	l := c.locks[u]
	if l == nil {
		l = &sync.Mutex{}
		c.locks[u] = l
	}
	c.mu.Unlock()
	l.Lock()
	defer l.Unlock()
	if exists(p) {
		return p, nil
	}
	c.mu.Lock()
	recent := time.Since(c.miss[u]) < 10*time.Minute
	c.mu.Unlock()
	if recent {
		return "", errors.New("tried recently")
	}
	c.slots <- struct{}{}
	err := c.download(u, p)
	<-c.slots
	if err != nil {
		c.mu.Lock()
		c.miss[u] = time.Now()
		c.mu.Unlock()
		return "", err
	}
	return p, nil
}

func (c *artCache) download(u, p string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return err
	}
	res, err := artClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New(res.Status)
	}
	const limit = 20 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return err
	}
	if len(b) > limit || !strings.HasPrefix(http.DetectContentType(b), "image/") {
		return errors.New("not a picture")
	}
	return writeAtomic(p, b)
}

func writeAtomic(p string, b []byte) error {
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
