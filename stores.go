package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

// storePaths is where the other stores keep their records on this PC.
type storePaths struct {
	riot string    // …\ProgramData\Riot Games
	xbox []string  // each drive's XboxGames folder
	ubi  []ubiGame // from the registry
}
type ubiGame struct{ id, name, dir string }

func (a *app) scanOthers(known []*Game) []*Game {
	p := a.h.stores()
	out := append(scanRiot(p.riot), scanXbox(p.xbox)...)
	for _, u := range p.ubi {
		if u.dir == "" || !isDir(u.dir) {
			continue
		}
		// Ubisoft also registers games bought on Steam or Epic. Those are listed already.
		dup := false
		for _, g := range known {
			dup = dup || samePath(g.Dir, u.dir) || inside(u.dir, g.Dir)
		}
		if dup {
			continue
		}
		name := u.name
		if name == "" {
			name = baseName(strings.TrimRight(strings.ReplaceAll(u.dir, "/", `\`), `\`))
		}
		out = append(out, &Game{ID: "ubisoft:" + u.id, Store: "ubisoft", Name: name, Installed: true, Dir: u.dir, launch: "uplay://launch/" + url.PathEscape(u.id) + "/0",
			art: map[string]artSource{"cover": {lookup: name}, "hero": {lookup: name}}})
	}
	return out
}

/* ---- Riot ---- */

var riotNames = map[string]string{"valorant": "VALORANT", "league_of_legends": "League of Legends", "bacon": "Legends of Runeterra", "lion": "2XKO"}

func scanRiot(root string) []*Game {
	if root == "" {
		return nil
	}
	var installs map[string]any
	b, err := os.ReadFile(filepath.Join(root, "RiotClientInstalls.json"))
	if err != nil || json.Unmarshal(b, &installs) != nil {
		return nil
	}
	client, _ := installs["rc_live"].(string)
	if client == "" {
		client, _ = installs["rc_default"].(string)
	}
	client = filepath.FromSlash(client)
	if !exists(client) {
		return nil
	}
	var out []*Game
	files, _ := filepath.Glob(filepath.Join(root, "Metadata", "*", "*.product_settings.yaml"))
	for _, f := range files {
		id := filepath.Base(filepath.Dir(f)) // for example valorant.live
		product, line, ok := strings.Cut(id, ".")
		src, err := os.ReadFile(f)
		if !ok || err != nil {
			continue
		}
		dir := ""
		for _, l := range strings.Split(string(src), "\n") {
			if v, found := strings.CutPrefix(strings.TrimRight(l, "\r"), "product_install_full_path:"); found {
				dir = filepath.FromSlash(strings.Trim(strings.TrimSpace(v), `"'`))
			}
		}
		if dir == "" || !isDir(dir) || strings.ContainsAny(id, ` "&|<>`) {
			continue
		}
		name := riotNames[product]
		if name == "" {
			name = guessName(product)
		}
		if line != "live" {
			name += " (" + line + ")"
		}
		g := &Game{ID: "riot:" + id, Store: "riot", Name: name, Installed: true, Dir: dir,
			launch: client, Args: "--launch-product=" + product + " --launch-patchline=" + line}
		icon := filepath.Join(filepath.Dir(f), id+".ico")
		g.HasIcon = exists(icon)
		g.art = map[string]artSource{"cover": {lookup: name}, "hero": {lookup: name}, "icon": {file: icon}}
		out = append(out, g)
	}
	return out
}

/* ---- Xbox ---- */

func scanXbox(roots []string) []*Game {
	var out []*Game
	seen := map[string]bool{}
	for _, root := range roots {
		dirs, _ := os.ReadDir(root)
		for _, d := range dirs {
			content := filepath.Join(root, d.Name(), "Content")
			g := xboxGame(content)
			if g != nil && !seen[g.ID] {
				seen[g.ID] = true
				out = append(out, g)
			}
		}
	}
	return out
}

func xboxGame(content string) *Game {
	b, err := os.ReadFile(filepath.Join(content, "MicrosoftGame.Config"))
	if err != nil {
		return nil
	}
	var c struct {
		Identity struct {
			Name      string `xml:"Name,attr"`
			Publisher string `xml:"Publisher,attr"`
		}
		Executables []struct {
			ID   string `xml:"Id,attr"`
			Name string `xml:"OverrideDisplayName,attr"`
			Kind string `xml:"TargetDeviceFamily,attr"`
			Dev  string `xml:"IsDevOnly,attr"`
		} `xml:"ExecutableList>Executable"`
		Visuals struct {
			Name   string `xml:"DefaultDisplayName,attr"`
			Splash string `xml:"SplashScreenImage,attr"`
			Big    string `xml:"Square480x480Logo,attr"`
			Small  string `xml:"Square150x150Logo,attr"`
		} `xml:"ShellVisuals"`
		StoreID string `xml:"StoreId"`
	}
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	if d.Decode(&c) != nil || c.Identity.Name == "" || c.Identity.Publisher == "" {
		return nil
	}
	app, name := "", ""
	for _, e := range c.Executables {
		if e.Dev == "true" || e.ID == "" || (e.Kind != "" && !strings.EqualFold(e.Kind, "PC")) {
			continue
		}
		app, name = e.ID, e.Name
		break
	}
	if app == "" {
		app = "Game" // what the Xbox app assumes when a game doesn't say
	}
	for _, n := range []string{c.Visuals.Name, name, filepath.Base(filepath.Dir(content))} {
		if n != "" && !strings.HasPrefix(n, "ms-resource:") {
			name = n
			break
		}
	}
	family := c.Identity.Name + "_" + publisherHash(c.Identity.Publisher)
	if strings.ContainsAny(family+app, ` "&|<>\/`) {
		return nil
	}
	g := &Game{ID: "xbox:" + family, Store: "xbox", Name: name, Installed: true, Dir: content,
		launch: `shell:AppsFolder\` + family + "!" + app, exeHint: `\windowsapps\` + strings.ToLower(c.Identity.Name) + "_"}
	pic := func(names ...string) string {
		for _, n := range names {
			if n == "" || strings.Contains(n, "..") {
				continue
			}
			if p := filepath.Join(content, filepath.FromSlash(strings.ReplaceAll(n, `\`, "/"))); exists(p) {
				return p
			}
		}
		return ""
	}
	g.art = map[string]artSource{
		"cover": {lookup: name, backup: pic(c.Visuals.Big, "WideLogo.png", "MediumLogo.png", c.Visuals.Small)},
		"hero":  {file: pic(c.Visuals.Splash), lookup: name},
	}
	return g
}

// publisherHash is the ending Windows gives a package family name: the first
// 64 bits of the publisher's SHA-256, in Crockford-style base 32.
func publisherHash(publisher string) string {
	var raw []byte
	for _, u := range utf16.Encode([]rune(publisher)) {
		raw = append(raw, byte(u), byte(u>>8))
	}
	sum := sha256.Sum256(raw)
	const digits = "0123456789abcdefghjkmnpqrstvwxyz"
	var out strings.Builder
	bit := func(i int) int {
		if i >= 64 {
			return 0
		}
		return int(sum[i/8]>>(7-i%8)) & 1
	}
	for i := 0; i < 13; i++ {
		v := 0
		for j := 0; j < 5; j++ {
			v = v<<1 | bit(i*5+j)
		}
		out.WriteByte(digits[v])
	}
	return out.String()
}

/* ---- pictures for games that don't come with their own ---- */

var (
	steamSearchAPI = "https://store.steampowered.com/api/storesearch/"
	steamItemsAPI  = "https://api.steampowered.com/IStoreBrowseService/GetItems/v1"
)

// lookups finds the same game on Steam's store by its exact name and borrows
// the addresses of its cover and background. Answers are kept on disk.
type lookups struct {
	file string
	mu   sync.Mutex
	got  map[string]lookedUp
	busy map[string]*sync.Mutex
}
type lookedUp struct {
	Cover string `json:"cover,omitempty"`
	Hero  string `json:"hero,omitempty"`
	At    int64  `json:"at"`
}

func newLookups(file string) *lookups {
	l := &lookups{file: file, got: map[string]lookedUp{}, busy: map[string]*sync.Mutex{}}
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, &l.got)
	}
	return l
}

func (l *lookups) find(name string) lookedUp {
	key := squash(name)
	l.mu.Lock()
	one := l.busy[key]
	if one == nil {
		one = &sync.Mutex{}
		l.busy[key] = one
	}
	l.mu.Unlock()
	one.Lock()
	defer one.Unlock()
	l.mu.Lock()
	r, ok := l.got[key]
	l.mu.Unlock()
	// A miss is worth asking about again after a week; new games get added.
	if ok && (r.Cover != "" || time.Since(time.Unix(r.At, 0)) < 7*24*time.Hour) {
		return r
	}
	r, err := askSteam(name)
	if err != nil {
		log.Println("picture lookup:", name, err)
		return lookedUp{}
	}
	r.At = time.Now().Unix()
	l.mu.Lock()
	l.got[key] = r
	b, _ := json.Marshal(l.got)
	_ = writeAtomic(l.file, b)
	l.mu.Unlock()
	return r
}

func getJSON(address string, out any) error {
	c := &http.Client{Timeout: 15 * time.Second}
	res, err := c.Get(address)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return httpStatus(res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
}

func askSteam(name string) (lookedUp, error) {
	var s struct {
		Items []struct {
			ID   int
			Name string
		}
	}
	if err := getJSON(steamSearchAPI+"?"+url.Values{"term": {shortName(name)}, "l": {"english"}, "cc": {"US"}}.Encode(), &s); err != nil {
		return lookedUp{}, err
	}
	id := 0
	for _, i := range s.Items {
		if squash(i.Name) == squash(name) {
			id = i.ID
			break
		}
	}
	if id == 0 {
		return lookedUp{}, nil
	}
	ask := `{"ids":[{"appid":` + strconv.Itoa(id) + `}],"context":{"language":"english","country_code":"US"},"data_request":{"include_assets":true}}`
	var r struct {
		Response struct {
			Items []struct {
				Assets struct {
					Format  string `json:"asset_url_format"`
					Capsule string `json:"library_capsule"`
					Big     string `json:"library_capsule_2x"`
					Hero    string `json:"library_hero"`
					HeroBig string `json:"library_hero_2x"`
				} `json:"assets"`
			} `json:"store_items"`
		} `json:"response"`
	}
	if err := getJSON(steamItemsAPI+"?"+url.Values{"input_json": {ask}}.Encode(), &r); err != nil {
		return lookedUp{}, err
	}
	if len(r.Response.Items) == 0 || r.Response.Items[0].Assets.Format == "" {
		return lookedUp{}, nil
	}
	x := r.Response.Items[0].Assets
	full := func(files ...string) string {
		for _, f := range files {
			if f != "" {
				return "https://shared.steamstatic.com/store_item_assets/" + strings.Replace(x.Format, "${FILENAME}", f, 1)
			}
		}
		return ""
	}
	return lookedUp{Cover: full(x.Capsule, x.Big), Hero: full(x.HeroBig, x.Hero)}, nil
}
