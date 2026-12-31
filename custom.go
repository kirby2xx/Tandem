package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

// Custom is a game or app the player added by hand.
type Custom struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	Args  string `json:"args"`
	Cover string `json:"cover"` // file names inside the custom folder
	Hero  string `json:"hero"`
	Icon  string `json:"icon"`
}

func randomID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func baseName(p string) string {
	return p[strings.LastIndexAny(p, `\/`)+1:]
}

func isProgram(p string) bool {
	switch strings.ToLower(filepath.Ext(baseName(p))) {
	case ".exe", ".bat", ".cmd":
		return true
	}
	return false
}

const americasExe = "AmericasLauncher.exe"

// addAmericas adds Americas Launcher once if it's on this PC. After that it is
// an ordinary entry the player can edit or remove; if its folder moves, it is
// found again.
func (a *app) addAmericas() {
	a.mu.Lock()
	var c *Custom
	for _, x := range a.state.Custom {
		if strings.EqualFold(baseName(x.Path), americasExe) {
			c = x
		}
	}
	need := (c == nil && !a.state.Americas) || (c != nil && !exists(c.Path))
	a.mu.Unlock()
	if !need {
		return
	}
	path := a.h.findProgram(americasExe)
	if path == "" {
		return
	}
	_, icon := inspectExe(path)
	a.mu.Lock()
	defer a.mu.Unlock()
	if c == nil {
		c = &Custom{ID: "own:" + randomID(), Name: "Americas Launcher"}
		a.state.Custom = append(a.state.Custom, c)
	}
	c.Path = path
	if c.Icon == "" && len(icon) > 0 && os.MkdirAll(a.customDir(), 0o755) == nil {
		if n := randomID(); writeAtomic(filepath.Join(a.customDir(), n), icon) == nil {
			c.Icon = n
		}
	}
	a.state.Americas = true
	a.save()
}

func (a *app) customDir() string { return filepath.Join(filepath.Dir(a.stateFile), "custom") }

// customGames must be called with a.mu held.
func (a *app) customGames() []*Game {
	var out []*Game
	for _, c := range a.state.Custom {
		g := &Game{ID: c.ID, Store: "own", Name: c.Name, Installed: true, Path: c.Path, Args: c.Args, HasCover: c.Cover != "", HasHero: c.Hero != "", Rev: c.Cover + c.Hero + c.Icon, NoMods: strings.EqualFold(baseName(c.Path), americasExe)}
		if i := strings.LastIndexAny(c.Path, `\/`); i > 0 {
			g.Dir = c.Path[:i]
		}
		in := func(names ...string) artSource {
			for _, n := range names {
				if n != "" {
					return artSource{file: filepath.Join(a.customDir(), n)}
				}
			}
			return artSource{}
		}
		g.art = map[string]artSource{"cover": in(c.Cover), "hero": in(c.Hero, c.Cover), "icon": in(c.Icon)}
		out = append(out, g)
	}
	return out
}

type customEdit struct {
	ID, Name, Path, Args  string
	Cover, Hero           string // new pictures to copy in, if any
	ClearCover, ClearHero bool
}

func (a *app) saveCustom(q customEdit) (string, error) {
	q.Name, q.Args = strings.TrimSpace(q.Name), strings.TrimSpace(q.Args)
	if q.Name == "" {
		return "", errors.New("Give it a name first.")
	}
	if !isProgram(q.Path) || !exists(q.Path) {
		return "", errors.New("Choose the program that starts it. That file can't be found.")
	}
	if err := os.MkdirAll(a.customDir(), 0o755); err != nil {
		return "", errors.New("Tandem couldn't save that. Check that your drive isn't full.")
	}
	take := func(src string) (string, error) {
		if src == "" {
			return "", nil
		}
		st, err := os.Stat(src)
		if err != nil {
			return "", errors.New("That picture can't be found.")
		}
		if st.Size() > 30<<20 {
			return "", errors.New("That picture is over 30 MB. Choose a smaller one.")
		}
		b, err := os.ReadFile(src)
		if err != nil || !strings.HasPrefix(http.DetectContentType(b), "image/") {
			return "", errors.New("That picture can't be opened. Try a JPG, PNG or WebP.")
		}
		name := randomID()
		return name, writeAtomic(filepath.Join(a.customDir(), name), b)
	}
	cover, err := take(q.Cover)
	if err != nil {
		return "", err
	}
	hero, err := take(q.Hero)
	if err != nil {
		return "", err
	}
	_, icon := inspectExe(q.Path)
	iconName := ""
	if len(icon) > 0 {
		if n := randomID(); writeAtomic(filepath.Join(a.customDir(), n), icon) == nil {
			iconName = n
		}
	}

	a.mu.Lock()
	var c *Custom
	for _, x := range a.state.Custom {
		if x.ID == q.ID {
			c = x
		}
	}
	if c == nil {
		c = &Custom{ID: "own:" + randomID()}
		a.state.Custom = append(a.state.Custom, c)
	}
	swap := func(old *string, next string, clear bool) {
		if next == "" && !clear {
			return
		}
		if *old != "" {
			_ = os.Remove(filepath.Join(a.customDir(), *old))
		}
		*old = next
	}
	c.Name, c.Path, c.Args = q.Name, q.Path, q.Args
	swap(&c.Cover, cover, q.ClearCover)
	swap(&c.Hero, hero, q.ClearHero)
	swap(&c.Icon, iconName, true)
	id := c.ID
	a.save()
	a.mu.Unlock()
	a.scan()
	return id, nil
}

// removeCustom forgets an entry. The program itself is never touched.
func (a *app) removeCustom(id string) error {
	a.mu.Lock()
	found := false
	kept := []*Custom{}
	for _, c := range a.state.Custom {
		if c.ID != id {
			kept = append(kept, c)
			continue
		}
		found = true
		for _, f := range []string{c.Cover, c.Hero, c.Icon} {
			if f != "" {
				_ = os.Remove(filepath.Join(a.customDir(), f))
			}
		}
	}
	if found {
		a.state.Custom = kept
		delete(a.state.Pinned, id)
		delete(a.state.Hidden, id)
		delete(a.state.Tracked, id)
		a.save()
	}
	a.mu.Unlock()
	if !found {
		return errors.New("That one has already been removed.")
	}
	a.scan()
	return nil
}

// guessName tidies a file name: "my_game-launcher.exe" becomes "My game launcher".
func guessName(path string) string {
	n := baseName(path)
	n = strings.TrimSuffix(n, filepath.Ext(n))
	n = strings.Join(strings.FieldsFunc(n, func(r rune) bool { return r == '_' || r == '-' || r == ' ' }), " ")
	r := []rune(n)
	if len(r) > 0 {
		r[0] = unicode.ToUpper(r[0])
	}
	return string(r)
}

// inspectExe reads a program's own name and icon.
func inspectExe(path string) (name string, icon []byte) {
	name = guessName(path)
	defer func() { _ = recover() }() // some packed programs have damaged resources
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	rs, err := winres.LoadFromEXE(f)
	if err != nil {
		return
	}
	rs.WalkType(winres.RT_GROUP_ICON, func(id winres.Identifier, lang uint16, _ []byte) bool {
		ic, err := rs.GetIconTranslation(id, lang)
		if err != nil {
			return true
		}
		var b bytes.Buffer
		if ic.SaveICO(&b) != nil {
			return true
		}
		icon = b.Bytes()
		return false
	})
	rs.WalkType(winres.RT_VERSION, func(_ winres.Identifier, _ uint16, data []byte) bool {
		vi, err := version.FromBytes(data)
		if err != nil {
			return true
		}
		for _, t := range vi.Table() {
			for _, key := range []string{version.ProductName, version.FileDescription} {
				s := strings.TrimSpace((*t)[key])
				if l := strings.ToLower(s); s != "" && len(s) <= 60 && !strings.Contains(l, "bootstrap") && !strings.Contains(l, "microsoft") && !strings.Contains(l, "unreal engine") {
					name = s
					return false
				}
			}
		}
		return true
	})
	return
}
