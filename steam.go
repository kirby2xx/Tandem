package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Installed "apps" that are plumbing rather than something you'd play.
var steamTools = map[string]bool{
	"228980": true, // Steamworks Common Redistributables
	"250820": true, // SteamVR: starts by itself with any VR game
}

type steamApp struct {
	name, kind, release string
	workshop            bool
	assets              map[string]string // cover/hero/logo -> path on Steam's CDN
}

func scanSteam(root string) ([]*Game, error) {
	if root == "" {
		return nil, nil
	}
	if _, err := os.Stat(filepath.Join(root, "steamapps")); err != nil {
		return nil, err
	}
	apps := readAppInfo(root)
	playtime := readPlaytime(root)
	games := map[string]*Game{}

	for _, lib := range steamLibraries(root) {
		files, _ := filepath.Glob(filepath.Join(lib, "steamapps", "appmanifest_*.acf"))
		for _, f := range files {
			src, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			tree, err := parseTextVDF(src)
			if err != nil {
				continue // Steam may be half way through writing it
			}
			m := tree.child("AppState")
			id, name := m.str("appid"), m.str("name")
			flags, _ := strconv.Atoi(m.str("StateFlags"))
			if id == "" || name == "" || steamTools[id] || flags&4 == 0 {
				continue
			}
			if strings.HasPrefix(name, "Proton ") || strings.HasPrefix(name, "Steam Linux Runtime") {
				continue
			}
			g := &Game{ID: "steam:" + id, Store: "steam", Name: name, Installed: true}
			g.UpdatePending = flags&2 != 0
			g.Dir = filepath.Join(lib, "steamapps", "common", m.str("installdir"))
			// Steam can keep the record of a game whose files are gone (flag 32),
			// still marked as needing an update. That game isn't installed.
			if m.str("installdir") == "" || flags&32 != 0 || !isDir(g.Dir) {
				continue
			}
			g.Size, _ = strconv.ParseInt(m.str("SizeOnDisk"), 10, 64)
			g.LastPlayed, _ = strconv.ParseInt(m.str("LastPlayed"), 10, 64)
			games[id] = g
		}
	}

	for id := range ownedSteamApps(root) {
		if a, ok := apps[id]; ok && games[id] == nil && strings.EqualFold(a.kind, "game") && a.name != "" {
			if a.release != "" && a.release != "released" {
				continue
			}
			games[id] = &Game{ID: "steam:" + id, Store: "steam", Name: a.name}
		}
	}

	out := make([]*Game, 0, len(games))
	for id, g := range games {
		if p, ok := playtime[id]; ok {
			g.Minutes = p.minutes
			g.LastPlayed = max(g.LastPlayed, p.last)
		}
		g.Workshop = apps[id].workshop
		steamArt(root, id, g, apps[id])
		out = append(out, g)
	}
	return out, nil
}

func isDir(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

func steamLibraries(root string) []string {
	libs := []string{root}
	src, err := os.ReadFile(filepath.Join(root, "steamapps", "libraryfolders.vdf"))
	if err != nil {
		return libs
	}
	tree, err := parseTextVDF(src)
	if err != nil {
		return libs
	}
	for _, v := range tree.child("libraryfolders") {
		n, ok := v.(node)
		if !ok {
			continue
		}
		p := filepath.Clean(n.str("path"))
		if p != "." && !strings.EqualFold(p, filepath.Clean(root)) {
			libs = append(libs, p)
		}
	}
	return libs
}

// readAppInfo reads names, types and art paths from appcache/appinfo, which
// Steam splits into 256 shards. Anything unreadable is skipped: installed
// games never depend on this.
func readAppInfo(root string) map[string]steamApp {
	out := map[string]steamApp{}
	files, _ := filepath.Glob(filepath.Join(root, "appcache", "appinfo", "appinfo_*.vdf"))
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil {
			readAppShard(b, out)
		}
	}
	return out
}

func readAppShard(b []byte, out map[string]steamApp) {
	const head, rec, hash = 44, 80, 20
	le := binary.LittleEndian
	if len(b) < head || le.Uint32(b) != 0x0756442a {
		return
	}
	count, strLen, dataLen := int(le.Uint32(b[16:])), int(le.Uint32(b[28:])), int(le.Uint32(b[32:]))
	strAt := head + rec*count
	dataAt := len(b) - dataLen
	if count > 1<<20 || strLen < 0 || dataLen < 0 || strAt+strLen > dataAt || dataAt < head {
		return
	}
	var keys []string
	for _, k := range bytes.Split(b[strAt:strAt+strLen], []byte{0}) {
		keys = append(keys, string(k))
	}
	for i := 0; i < count; i++ {
		r := b[head+rec*i:]
		id, off := le.Uint32(r), int(le.Uint32(r[4:]))
		if off < 0 || dataAt+off+hash >= len(b) {
			continue
		}
		tree, _, err := parseBinaryVDF(b, dataAt+off+hash, keys, 0)
		if err != nil {
			continue
		}
		c := tree.child("appinfo", "common")
		if c == nil {
			continue
		}
		a := steamApp{name: c.str("name"), kind: c.str("type"), release: c.str("ReleaseState"), assets: map[string]string{}}
		a.workshop = c.child("category")["category_30"] != nil
		for kind, key := range map[string]string{"cover": "library_capsule", "hero": "library_hero", "logo": "library_logo"} {
			for _, size := range []string{"image", "image2x"} {
				if p := c.child("library_assets_full", key, size).str("english"); p != "" {
					a.assets[kind+size[len("image"):]] = p
				}
			}
		}
		out[strconv.FormatUint(uint64(id), 10)] = a
	}
}

// ownedSteamApps lists the app ids granted by the licences on this account.
func ownedSteamApps(root string) map[string]bool {
	out := map[string]bool{}
	b, err := os.ReadFile(filepath.Join(root, "appcache", "packageinfo.vdf"))
	if err != nil || len(b) < 12 || binary.LittleEndian.Uint32(b) != 0x06565528 {
		return out
	}
	for pos := 8; pos+4 <= len(b); {
		id := binary.LittleEndian.Uint32(b[pos:])
		if id == 0xffffffff {
			break
		}
		// id, sha1, change number, access token, then a KeyValues tree
		p, next, err := parseBinaryVDF(b, pos+4+20+4+8, nil, 0)
		if err != nil {
			break
		}
		pos = next
		if p["appids"] == nil {
			p = p.child(strconv.FormatUint(uint64(id), 10))
		}
		// Package 0 is Steam itself; a non-zero status is a withdrawn licence.
		if id == 0 || p.str("status") != "0" {
			continue
		}
		for k := range p.child("appids") {
			out[p.child("appids").str(k)] = true
		}
	}
	return out
}

type played struct {
	minutes int64
	last    int64
}

// readPlaytime reads the most recently used account's localconfig.vdf.
func readPlaytime(root string) map[string]played {
	out := map[string]played{}
	files, _ := filepath.Glob(filepath.Join(root, "userdata", "*", "config", "localconfig.vdf"))
	var best string
	var when time.Time
	for _, f := range files {
		if st, err := os.Stat(f); err == nil && st.ModTime().After(when) {
			best, when = f, st.ModTime()
		}
	}
	if best == "" {
		return out
	}
	src, err := os.ReadFile(best)
	if err != nil {
		return out
	}
	tree, err := parseTextVDF(src)
	if err != nil {
		return out
	}
	for id, v := range tree.child("UserLocalConfigStore", "Software", "Valve", "Steam", "apps") {
		if n, ok := v.(node); ok {
			var p played
			p.minutes, _ = strconv.ParseInt(n.str("Playtime"), 10, 64)
			p.last, _ = strconv.ParseInt(n.str("LastPlayed"), 10, 64)
			out[id] = p
		}
	}
	return out
}

// steamArt prefers the pictures Steam already keeps on disk, then its CDN.
func steamArt(root, id string, g *Game, a steamApp) {
	dir := filepath.Join(root, "appcache", "librarycache", id)
	found := map[string]string{}
	add := func(p string) {
		if name := filepath.Base(p); found[name] == "" {
			found[name] = p
		}
	}
	top, _ := filepath.Glob(filepath.Join(dir, "*.*"))
	sub, _ := filepath.Glob(filepath.Join(dir, "*", "*.*"))
	for _, p := range append(top, sub...) {
		add(p)
	}
	pick := func(names ...string) string {
		for _, n := range names {
			if found[n] != "" {
				return found[n]
			}
		}
		return ""
	}
	cdn := func(kind string, legacy string) []string {
		var u []string
		if p := a.assets[kind]; p != "" {
			u = append(u, "https://shared.steamstatic.com/store_item_assets/steam/apps/"+id+"/"+p)
		}
		if legacy != "" {
			u = append(u, "https://shared.steamstatic.com/store_item_assets/steam/apps/"+id+"/"+legacy)
		}
		return u
	}
	g.art = map[string]artSource{
		"cover": {file: pick("library_600x900.jpg", "library_capsule.jpg"), urls: append(cdn("cover", "library_600x900.jpg"), cdn("", "header.jpg")...)},
		"hero":  {file: pick("library_hero.jpg"), sharper: cdn("hero2x", ""), urls: cdn("hero", "library_hero.jpg")},
		"logo":  {file: pick("logo.png"), urls: cdn("logo", "")},
	}
}
