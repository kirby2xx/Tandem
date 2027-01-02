// Tandem: one home screen for the Steam and Epic games on this PC.
package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var appVersion = "2.1.0"

//go:embed ui
var uiFiles embed.FS

type Game struct {
	ID            string `json:"id"`
	Store         string `json:"store"`
	Name          string `json:"name"`
	Installed     bool   `json:"installed"`
	UpdatePending bool   `json:"updatePending"`
	Size          int64  `json:"size"`
	LastPlayed    int64  `json:"lastPlayed"`
	Minutes       int64  `json:"minutes"`
	Dir           string `json:"-"`
	Pinned        bool   `json:"pinned"`
	Hidden        bool   `json:"hidden"`
	Running       bool   `json:"running"`
	Workshop      bool   `json:"workshop"`
	NoMods        bool   `json:"noMods,omitempty"`
	HasIcon       bool   `json:"hasIcon,omitempty"`
	OwnPictures   bool   `json:"ownPictures,omitempty"`

	// Only for games and apps added by hand.
	Path     string `json:"path,omitempty"`
	Args     string `json:"args,omitempty"`
	HasCover bool   `json:"hasCover,omitempty"`
	HasHero  bool   `json:"hasHero,omitempty"`
	Rev      string `json:"rev,omitempty"`

	launch  string
	exeHint string // part of the path its program may also run from
	art     map[string]artSource
}

type Settings struct {
	Fullscreen  bool              `json:"fullscreen"`
	StepAside   bool              `json:"stepAside"`
	SkipIntro   bool              `json:"skipIntro"`
	Sounds      bool              `json:"sounds"`
	Theme       string            `json:"theme"`  // ps5, ps4, ps3 or xbox
	Motion      string            `json:"motion"` // on, off, or empty to follow Windows
	NoMusic     bool              `json:"noMusic"`
	MusicLevel  int               `json:"musicLevel"`  // 1 quiet, 2 medium, 3 loud
	MusicFile   string            `json:"musicFile"`   // the player's own music, if they chose any
	MusicVolume *int              `json:"musicVolume"` // 0 to 100, nil until the slider is used
	SoundVolume *int              `json:"soundVolume"`
	SoundFiles  map[string]string `json:"soundFiles"` // own sounds: move, open, back, launch, start
}

type epicPlay struct {
	Seconds int64 `json:"seconds"`
	Last    int64 `json:"last"`
}

type State struct {
	Pinned   map[string]bool       `json:"pinned"`
	Hidden   map[string]bool       `json:"hidden"`
	Tracked  map[string]*epicPlay  `json:"epic"`               // play time Tandem measures itself
	Americas bool                  `json:"americas"`           // Americas Launcher has been offered once
	NexusKey string                `json:"nexusKey,omitempty"` // encrypted by Windows for this account
	Folders  []*Folder             `json:"folders"`
	Pictures map[string]pictures   `json:"pictures"`
	Tuned    map[string][]undoStep `json:"tuned"` // settings as they were, for Undo
	Custom   []*Custom             `json:"custom"`
	Settings Settings              `json:"settings"`
}

// host is everything that needs the operating system.
type host interface {
	steamRoot() string
	epicData() string
	open(target string) error
	start(program, args string) error
	pick(kind string) (string, error)    // empty if cancelled
	epicUninstall(name, dir string) bool // false if Windows has no entry for it
	processes() []string
	minimize()
	restore()
	fullscreen(on bool)
	quit()
	seal(secret string) (string, error) // encrypt for this Windows account
	unseal(sealed string) (string, error)
	stores() storePaths
	hardware() Hardware
	docsDir() string
	localDir() string
	findProgram(exe string) string // where Windows last saw it run from
	restart() error
}

type app struct {
	h         host
	art       *artCache
	stateFile string

	mu       sync.Mutex
	state    State
	games    map[string]*Game
	problems map[string]string
	running  map[string]bool
	launched map[string]time.Time
	aside    bool
	rev      int // goes up when a store adds, removes or updates a game
	mods     *modSites
	modArt   *artCache
	stamp    string // what the stores\' files looked like last time
	token    string
}

func newApp(h host, dataDir string) *app {
	_ = os.MkdirAll(dataDir, 0o755)
	a := &app{h: h, art: newArtCache(filepath.Join(dataDir, "art")), stateFile: filepath.Join(dataDir, "state.json"),
		games: map[string]*Game{}, problems: map[string]string{}, running: map[string]bool{}, launched: map[string]time.Time{}}
	a.state.Settings = Settings{Fullscreen: true, StepAside: true, Sounds: true}
	if b, err := os.ReadFile(a.stateFile); err == nil {
		if json.Unmarshal(b, &a.state) != nil {
			_ = os.Rename(a.stateFile, a.stateFile+".broken")
		}
	}
	if a.state.Pinned == nil {
		a.state.Pinned = map[string]bool{}
	}
	if a.state.Hidden == nil {
		a.state.Hidden = map[string]bool{}
	}
	if a.state.Tuned == nil {
		a.state.Tuned = map[string][]undoStep{}
	}
	if a.state.Pictures == nil {
		a.state.Pictures = map[string]pictures{}
	}
	a.art.look = newLookups(filepath.Join(dataDir, "lookups.json"))
	if a.state.Tracked == nil {
		a.state.Tracked = map[string]*epicPlay{}
	}
	a.modArt = newArtCache(filepath.Join(dataDir, "modart"))
	go clearOld(a.modArt.dir, 14*24*time.Hour)
	a.mods = newModSites(func() string {
		a.mu.Lock()
		sealed := a.state.NexusKey
		a.mu.Unlock()
		if sealed == "" {
			return ""
		}
		k, err := h.unseal(sealed)
		if err != nil {
			log.Println("unseal:", err)
		}
		return k
	})
	var t [24]byte
	_, _ = rand.Read(t[:])
	a.token = hex.EncodeToString(t[:])
	return a
}

// save must be called with a.mu held.
func (a *app) save() {
	b, _ := json.MarshalIndent(a.state, "", "  ")
	if err := writeAtomic(a.stateFile, b); err != nil {
		log.Println("saving state:", err)
	}
}

func (a *app) scan() {
	a.addAmericas()
	steam, serr := scanSteam(a.h.steamRoot())
	epic, eerr := scanEpic(a.h.epicData())
	bought := append(steam, epic...)
	others := a.scanOthers(bought)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.games = map[string]*Game{}
	for _, g := range append(append(bought, others...), a.customGames()...) {
		a.games[g.ID] = g
	}
	a.applyPictures()
	a.problems = map[string]string{}
	note := func(store, where string, err error) {
		if where == "" || errors.Is(err, fs.ErrNotExist) {
			a.problems[store] = "missing"
		} else if err != nil {
			a.problems[store] = "unreadable"
		}
	}
	note("steam", a.h.steamRoot(), serr)
	note("epic", a.h.epicData(), eerr)
}

type libraryView struct {
	Games    []Game            `json:"games"`
	Problems map[string]string `json:"problems"`
	Settings Settings          `json:"settings"`
	Version  string            `json:"version"`
	Folders  []*Folder         `json:"folders"`
}

func (a *app) view() libraryView {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := libraryView{Games: []Game{}, Problems: a.problems, Settings: a.state.Settings, Version: appVersion, Folders: []*Folder{}}
	for _, f := range a.state.Folders {
		c := *f
		c.Games = append([]string{}, f.Games...)
		v.Folders = append(v.Folders, &c)
	}
	for _, g := range a.games {
		c := *g
		c.Pinned, c.Hidden, c.Running = a.state.Pinned[g.ID], a.state.Hidden[g.ID], a.running[g.ID]
		if p := a.state.Tracked[g.ID]; p != nil {
			c.Minutes, c.LastPlayed = p.Seconds/60, p.Last
		}
		v.Games = append(v.Games, c)
	}
	sort.Slice(v.Games, func(i, j int) bool {
		x, y := v.Games[i], v.Games[j]
		if lx, ly := strings.ToLower(x.Name), strings.ToLower(y.Name); lx != ly {
			return lx < ly
		}
		return x.ID < y.ID
	})
	return v
}

func (a *app) play(id string) error {
	a.mu.Lock()
	g := a.games[id]
	running := a.running[id]
	a.mu.Unlock()
	if g == nil {
		return errors.New("That game isn't in your library any more. Refresh and try again.")
	}
	if running {
		return errors.New(g.Name + " is already running.")
	}
	if g.Store == "own" {
		if !exists(g.Path) {
			return fmt.Errorf("%s can't be found. It may have moved. Choose Edit details to point to it again.", baseName(g.Path))
		}
		if err := a.h.start(g.Path, g.Args); err != nil {
			log.Println("start:", err)
			return fmt.Errorf("Windows couldn't start %s.", g.Name)
		}
		a.mu.Lock()
		a.launched[id] = time.Now()
		a.track(id).Last = time.Now().Unix()
		a.save()
		a.mu.Unlock()
		return nil
	}
	if g.Store == "riot" || g.Store == "xbox" || g.Store == "ubisoft" {
		var err error
		switch g.Store {
		case "riot":
			err = a.h.start(g.launch, g.Args)
		case "xbox":
			err = a.h.start("explorer.exe", g.launch)
		default:
			err = a.h.open(g.launch)
		}
		if err != nil {
			log.Println("launch:", err)
			return fmt.Errorf("Windows couldn't start %s. Try opening it once from its own launcher.", g.Name)
		}
		a.mu.Lock()
		a.launched[id] = time.Now()
		a.track(id).Last = time.Now().Unix()
		a.save()
		a.mu.Unlock()
		return nil
	}
	var target, store string
	if g.Store == "steam" {
		store = "Steam"
		target = "steam://install/" + strings.TrimPrefix(id, "steam:")
		if g.Installed {
			target = "steam://rungameid/" + strings.TrimPrefix(id, "steam:")
		}
	} else {
		store = "the Epic Games Launcher"
		target = "com.epicgames.launcher://apps/" + g.launch + "?action=install"
		if g.Installed {
			target = "com.epicgames.launcher://apps/" + g.launch + "?action=launch&silent=true"
		}
	}
	if err := a.h.open(target); err != nil {
		log.Println("launch:", err)
		return fmt.Errorf("Couldn't open %s. Check that it's installed, then try again.", store)
	}
	if g.Installed {
		a.mu.Lock()
		a.launched[id] = time.Now()
		if g.Store == "epic" {
			a.track(id).Last = time.Now().Unix()
			a.save()
		} else {
			g.LastPlayed = time.Now().Unix()
		}
		a.mu.Unlock()
	}
	return nil
}

// uninstall hands over to the store, which asks for confirmation and does the
// removing. It reports how: "prompt" (the store is asking now) or "library"
// (Epic's library is open and the player finishes there).
func (a *app) uninstall(id string) (string, error) {
	a.mu.Lock()
	g := a.games[id]
	running := a.running[id]
	a.mu.Unlock()
	if g == nil || !g.Installed || g.Store == "own" {
		return "", errors.New("That game isn't installed.")
	}
	if running {
		return "", fmt.Errorf("Close %s first, then uninstall it.", g.Name)
	}
	if g.Store == "steam" {
		if err := a.h.open("steam://uninstall/" + strings.TrimPrefix(id, "steam:")); err != nil {
			log.Println("uninstall:", err)
			return "", errors.New("Couldn't open Steam. Check that it's installed, then try again.")
		}
		return "prompt", nil
	}
	if g.Store == "ubisoft" {
		if a.h.open("uplay://uninstall/"+strings.TrimPrefix(id, "ubisoft:")) != nil {
			return "", errors.New("Couldn't open Ubisoft Connect. Check that it's installed, then try again.")
		}
		return "prompt", nil
	}
	if g.Store == "riot" || g.Store == "xbox" {
		if a.h.open("ms-settings:appsfeatures") != nil {
			return "", errors.New("Couldn't open Windows Settings.")
		}
		return "settings", nil
	}
	if a.h.epicUninstall(g.Name, g.Dir) {
		return "prompt", nil
	}
	if err := a.h.open("com.epicgames.launcher://store/library"); err != nil {
		log.Println("uninstall:", err)
		return "", errors.New("Couldn't open the Epic Games Launcher. Check that it's installed, then try again.")
	}
	return "library", nil
}

func samePath(a, b string) bool {
	norm := func(s string) string {
		return strings.ToLower(strings.TrimRight(strings.ReplaceAll(s, "/", "\\"), "\\"))
	}
	return a != "" && norm(a) == norm(b)
}

// track must be called with a.mu held.
func (a *app) track(id string) *epicPlay {
	p := a.state.Tracked[id]
	if p == nil {
		p = &epicPlay{}
		a.state.Tracked[id] = p
	}
	return p
}

func inside(exe, dir string) bool {
	norm := func(s string) string {
		return strings.ToLower(strings.TrimRight(strings.ReplaceAll(s, "/", "\\"), "\\"))
	}
	d := norm(dir)
	return len(d) > 3 && strings.HasPrefix(norm(exe), d+"\\")
}

// storeStamp sums up the files Steam and Epic rewrite when a game is
// installed, updated or removed.
func (a *app) storeStamp() string {
	var b strings.Builder
	note := func(pattern string) {
		files, _ := filepath.Glob(pattern)
		for _, f := range files {
			if st, err := os.Stat(f); err == nil {
				fmt.Fprintf(&b, "%s %d %d\n", f, st.Size(), st.ModTime().UnixNano())
			}
		}
	}
	if root := a.h.steamRoot(); root != "" {
		for _, lib := range steamLibraries(root) {
			note(filepath.Join(lib, "steamapps", "appmanifest_*.acf"))
		}
	}
	if data := a.h.epicData(); data != "" {
		note(filepath.Join(data, "Manifests", "*.item"))
	}
	p := a.h.stores()
	if p.riot != "" {
		note(filepath.Join(p.riot, "Metadata", "*", "*.product_settings.yaml"))
	}
	for _, x := range p.xbox {
		note(filepath.Join(x, "*", "Content", "MicrosoftGame.Config"))
	}
	for _, u := range p.ubi {
		b.WriteString(u.id + u.dir + "\n")
	}
	return b.String()
}

// followStores rescans when a store has changed something.
func (a *app) followStores(first bool) {
	s := a.storeStamp()
	if s == a.stamp {
		return
	}
	a.stamp = s
	if first {
		return
	}
	a.scan()
	a.mu.Lock()
	a.rev++
	a.mu.Unlock()
}

// watch notices games starting and stopping, whichever launcher started them.
func (a *app) watch() {
	last := time.Now()
	a.followStores(true)
	for {
		time.Sleep(2 * time.Second)
		a.followStores(false)
		a.tick(a.h.processes(), time.Since(last))
		last = time.Now()
	}
}

func (a *app) tick(procs []string, elapsed time.Duration) {
	a.mu.Lock()
	now := map[string]bool{}
	for _, exe := range procs {
		for id, g := range a.games {
			if g.Store != "own" && g.Installed && !now[id] && (inside(exe, g.Dir) || (g.exeHint != "" && strings.Contains(strings.ToLower(exe), g.exeHint))) {
				now[id] = true
			}
		}
		// One emulator can start several entries: count the one started last.
		best, last := "", int64(-1)
		for id, g := range a.games {
			if g.Store != "own" || !samePath(exe, g.Path) {
				continue
			}
			var t int64
			if p := a.state.Tracked[id]; p != nil {
				t = p.Last
			}
			if t > last || (t == last && id < best) {
				best, last = id, t
			}
		}
		if best != "" {
			now[best] = true
		}
	}
	dirty, stepAside, comeBack := false, false, false
	for id := range now {
		if g := a.games[id]; g.Store != "steam" {
			p := a.track(id)
			if elapsed < 30*time.Second { // ignore time spent asleep
				before := p.Seconds / 60
				p.Seconds += int64(elapsed.Round(time.Second) / time.Second)
				dirty = dirty || p.Seconds/60 != before
			}
			p.Last = time.Now().Unix()
		}
		if t, ok := a.launched[id]; ok && !a.running[id] {
			delete(a.launched, id)
			if time.Since(t) < 5*time.Minute && a.state.Settings.StepAside {
				stepAside, a.aside = true, true
			}
		}
	}
	if len(now) == 0 && len(a.running) > 0 {
		dirty = true
		if a.aside {
			comeBack, a.aside = true, false
		}
	}
	a.running = now
	if dirty {
		a.save()
	}
	a.mu.Unlock()
	if stepAside {
		a.h.minimize()
	}
	if comeBack {
		a.h.restore()
	}
}

func (a *app) serve() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	// Browsers allow six connections per address. Commands get an address of
	// their own so slow picture downloads can never hold up the Play button.
	cmd, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr, cmdAddr := l.Addr().String(), cmd.Addr().String()
	origin := "http://" + addr
	static, _ := fs.Sub(uiFiles, "ui")
	files := http.FileServerFS(static)

	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	result := func(w http.ResponseWriter, err error) {
		if err != nil {
			reply(w, map[string]string{"error": err.Error()})
			return
		}
		reply(w, map[string]bool{"ok": true})
	}
	read := func(r *http.Request, v any) error {
		return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<16)).Decode(v)
	}

	m := http.NewServeMux()
	m.HandleFunc("GET /api/address", func(w http.ResponseWriter, r *http.Request) { reply(w, "http://"+cmdAddr) })
	m.HandleFunc("GET /api/library", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("scan") == "1" {
			a.scan()
		}
		reply(w, a.view())
	})
	m.HandleFunc("GET /api/running", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		ids := []string{}
		for id := range a.running {
			ids = append(ids, id)
		}
		rev := a.rev
		a.mu.Unlock()
		sort.Strings(ids)
		reply(w, map[string]any{"ids": ids, "rev": rev})
	})
	m.HandleFunc("POST /api/play", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ ID string }
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		result(w, a.play(q.ID))
	})
	m.HandleFunc("POST /api/uninstall", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ ID string }
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		how, err := a.uninstall(q.ID)
		if err != nil {
			result(w, err)
			return
		}
		reply(w, map[string]string{"how": how})
	})
	m.HandleFunc("POST /api/updates", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Store string }
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		// Steam's own page rather than steam://validate, which would also
		// restore any game files the player has modded.
		target, name := "steam://nav/downloads", "Steam"
		if q.Store == "epic" {
			target, name = "com.epicgames.launcher://store/library", "the Epic Games Launcher"
		}
		if err := a.h.open(target); err != nil {
			log.Println("updates:", err)
			result(w, fmt.Errorf("Couldn't open %s. Check that it's installed, then try again.", name))
			return
		}
		result(w, nil)
	})
	m.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) {
		v, err := checkUpdate()
		if err != nil {
			result(w, err)
			return
		}
		reply(w, map[string]string{"version": v})
	})
	m.HandleFunc("POST /api/update", func(w http.ResponseWriter, r *http.Request) {
		exe, err := os.Executable()
		if err == nil {
			err = installUpdate(exe)
		}
		if err == nil {
			if err = a.h.restart(); err != nil {
				log.Println("restart:", err)
				err = errors.New("The update is installed. Close Tandem and open it again to use it.")
			}
		}
		result(w, err)
		if err == nil {
			go func() { time.Sleep(200 * time.Millisecond); a.h.quit() }()
		}
	})
	m.HandleFunc("POST /api/pick", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Kind string }
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		p, err := a.h.pick(q.Kind)
		if err != nil {
			log.Println("pick:", err)
			result(w, errors.New("Windows couldn't open the file window. Try again."))
			return
		}
		out := map[string]string{"path": p}
		if p != "" && q.Kind == "program" {
			out["name"], _ = inspectExe(p)
		}
		reply(w, out)
	})
	m.HandleFunc("POST /api/custom", func(w http.ResponseWriter, r *http.Request) {
		var q customEdit
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		id, err := a.saveCustom(q)
		if err != nil {
			result(w, err)
			return
		}
		reply(w, map[string]string{"id": id})
	})
	m.HandleFunc("POST /api/forget", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ ID string }
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		result(w, a.removeCustom(q.ID))
	})
	m.HandleFunc("POST /api/folder", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ ID string }
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		a.mu.Lock()
		g := a.games[q.ID]
		a.mu.Unlock()
		if g == nil || !g.Installed {
			result(w, errors.New("That game isn't installed."))
			return
		}
		if st, err := os.Stat(g.Dir); err != nil || !st.IsDir() {
			result(w, errors.New("That game's folder can't be found. It may be on a drive that isn't connected."))
			return
		}
		result(w, a.h.open(g.Dir))
	})
	m.HandleFunc("POST /api/mark", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID             string
			Pinned, Hidden *bool
		}
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		set := func(m map[string]bool, v *bool) {
			if v != nil && *v {
				m[q.ID] = true
			} else if v != nil {
				delete(m, q.ID)
			}
		}
		a.mu.Lock()
		set(a.state.Pinned, q.Pinned)
		set(a.state.Hidden, q.Hidden)
		a.save()
		a.mu.Unlock()
		result(w, nil)
	})
	m.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		before := a.state.Settings
		next := before
		next.SoundFiles = nil // decoded fresh, so the saved map is never changed in place
		if err := read(r, &next); err != nil {
			a.mu.Unlock()
			http.Error(w, "bad request", 400)
			return
		}
		if next.SoundFiles == nil {
			next.SoundFiles = before.SoundFiles
		}
		for k, f := range next.SoundFiles {
			if !soundKinds[k] || !isMusic(f) {
				delete(next.SoundFiles, k)
			}
		}
		for _, v := range []*int{next.MusicVolume, next.SoundVolume} {
			if v != nil {
				*v = min(100, max(0, *v))
			}
		}
		if next.MusicLevel < 1 || next.MusicLevel > 3 {
			next.MusicLevel = 2
		}
		if next.MusicFile != "" && !isMusic(next.MusicFile) {
			next.MusicFile = before.MusicFile
		}
		if next.Motion != "on" && next.Motion != "off" {
			next.Motion = ""
		}
		switch next.Theme {
		case "ps4", "ps3", "xbox":
		default:
			next.Theme = "ps5"
		}
		a.state.Settings = next
		a.save()
		a.mu.Unlock()
		if before.Fullscreen != next.Fullscreen {
			a.h.fullscreen(next.Fullscreen)
		}
		result(w, nil)
	})
	m.HandleFunc("POST /api/log", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Text string }
		if read(r, &q) == nil && len(q.Text) < 200 {
			log.Printf("page: %q", q.Text)
		}
		result(w, nil)
	})
	m.HandleFunc("POST /api/window", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Action string }
		_ = read(r, &q)
		result(w, nil)
		switch q.Action {
		case "minimize":
			a.h.minimize()
		case "quit":
			go func() { time.Sleep(80 * time.Millisecond); a.h.quit() }()
		}
	})
	m.HandleFunc("GET /sound/{kind}", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		f := a.state.Settings.SoundFiles[r.PathValue("kind")]
		a.mu.Unlock()
		if !isMusic(f) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, f)
	})
	m.HandleFunc("GET /music", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		f := a.state.Settings.MusicFile
		a.mu.Unlock()
		if !isMusic(f) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, f)
	})
	m.HandleFunc("GET /art/{id}/{kind}", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		g := a.games[r.PathValue("id")]
		a.mu.Unlock()
		if g != nil {
			if p := a.art.resolve(r.PathValue("kind"), g.art[r.PathValue("kind")]); p != "" {
				b, err := os.ReadFile(p)
				if err == nil {
					w.Header().Set("Content-Type", http.DetectContentType(b))
					w.Header().Set("Cache-Control", "max-age=600")
					_, _ = w.Write(b)
					return
				}
			}
		}
		http.NotFound(w, r)
	})
	a.tuneRoutes(m, read, reply, result)
	a.folderRoutes(m, read, reply, result)
	a.modRoutes(m, read, reply, result)
	m.Handle("GET /", files)

	guard := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only the app's own window gets in: right address, right one-time key.
		if r.Host != addr && r.Host != cmdAddr {
			http.Error(w, "forbidden", 403)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' http://"+cmdAddr+"; img-src 'self' data: blob:; media-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		if r.URL.Path == "/" && r.URL.Query().Get("k") == a.token {
			http.SetCookie(w, &http.Cookie{Name: "tandem", Value: a.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		c, err := r.Cookie("tandem")
		if err != nil || c.Value != a.token || (r.Method != "GET" && r.Header.Get("Origin") != origin) {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.Host == cmdAddr {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Cache-Control", "no-store")
		}
		m.ServeHTTP(w, r)
	})
	go func() { log.Println(http.Serve(cmd, guard)) }()
	go func() { log.Println(http.Serve(l, guard)) }()
	return origin + "/?k=" + a.token, nil
}

var afterUpdate bool

func main() {
	list := flag.String("list", "", "write the detected games to this file and exit")
	flag.BoolVar(&afterUpdate, "updated", false, "wait for the previous version to close")
	flag.Parse()
	if *list != "" {
		a := newApp(newHost(), dataDir())
		a.scan()
		b, _ := json.MarshalIndent(a.view(), "", "  ")
		if err := os.WriteFile(*list, b, 0o644); err != nil {
			os.Exit(1)
		}
		return
	}
	run()
}

var soundKinds = map[string]bool{"move": true, "open": true, "back": true, "launch": true, "start": true}

// isMusic reports whether a file is one Tandem will play.
func isMusic(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".mp3", ".m4a", ".aac", ".ogg", ".opus", ".flac", ".wav":
		return filepath.IsAbs(p)
	}
	return false
}
