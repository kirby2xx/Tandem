package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Addresses are variables so tests can stand in for the real sites.
var (
	bananaAPI  = "https://gamebanana.com/apiv11"
	thunderAPI = "https://thunderstore.io/api/cyberstorm/listing"
	nexusAPI   = "https://api.nexusmods.com/v2/graphql"
)

// Steam app id -> Thunderstore community, for games whose names don't match.
//
//go:embed thunderstore.json
var thunderJSON []byte
var thunderByApp = func() map[string]string {
	m := map[string]string{}
	_ = json.Unmarshal(thunderJSON, &m)
	return m
}()

type Mod struct {
	Name      string `json:"name"`
	Author    string `json:"author"`
	Summary   string `json:"summary"`
	Image     string `json:"image"`
	URL       string `json:"url"`
	Downloads int64  `json:"downloads"`
	Likes     int64  `json:"likes"`
	Views     int64  `json:"views"`
	Updated   int64  `json:"updated"`
}

type modPage struct {
	State string `json:"state"` // ok, none (site doesn't cover the game), key, error
	Total int    `json:"total"`
	More  bool   `json:"more"`
	Mods  []Mod  `json:"mods"`
	Page  string `json:"page"` // the game's own page on the site
}

var errNeedsKey = errors.New("the site wants a personal key")

type httpStatus int

func (s httpStatus) Error() string { return "HTTP " + strconv.Itoa(int(s)) }

const perPage = 24

type modSites struct {
	client *http.Client
	mu     sync.Mutex
	cache  map[string]cached
	games  map[string]string // site + game name -> the site's id for it
	key    func() string     // the player's own Nexus key, if they added one
}
type cached struct {
	at   time.Time
	body []byte
}

func newModSites(key func() string) *modSites {
	return &modSites{client: &http.Client{Timeout: 20 * time.Second}, cache: map[string]cached{}, games: map[string]string{}, key: key}
}

// get fetches JSON, remembering answers for ten minutes so flicking between
// tabs doesn't keep asking the site the same thing.
func (m *modSites) get(address string, post []byte, out any) error {
	id := address + "\n" + string(post)
	m.mu.Lock()
	c, ok := m.cache[id]
	m.mu.Unlock()
	if !ok || time.Since(c.at) > 10*time.Minute {
		method, body := "GET", io.Reader(nil)
		if post != nil {
			method, body = "POST", bytes.NewReader(post)
		}
		req, err := http.NewRequest(method, address, body)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Tandem/"+appVersion+" (+https://github.com/kirby2xx/Tandem)")
		if post != nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Application-Name", "Tandem")
			req.Header.Set("Application-Version", appVersion)
			if k := m.key(); k != "" {
				req.Header.Set("apikey", k)
			}
		}
		res, err := m.client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return httpStatus(res.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		if err != nil {
			return err
		}
		c = cached{time.Now(), b}
		m.mu.Lock()
		if len(m.cache) > 300 {
			m.cache = map[string]cached{}
		}
		m.cache[id] = c
		m.mu.Unlock()
	}
	return json.Unmarshal(c.body, out)
}

func (m *modSites) forget() {
	m.mu.Lock()
	m.cache = map[string]cached{}
	m.mu.Unlock()
}

// gameID remembers a site's answer to "do you have this game?".
func (m *modSites) gameID(site, name string, find func() (string, error)) (string, error) {
	k := site + "\n" + name
	m.mu.Lock()
	id, ok := m.games[k]
	m.mu.Unlock()
	if ok {
		return id, nil
	}
	id, err := find()
	if err == nil {
		m.mu.Lock()
		m.games[k] = id
		m.mu.Unlock()
	}
	return id, err
}

func (m *modSites) list(site, appID, name, q, sort string, page int) (modPage, error) {
	switch site {
	case "gamebanana":
		return m.banana(name, q, sort, page)
	case "thunderstore":
		return m.thunder(appID, name, q, sort, page)
	case "nexus":
		return m.nexus(name, q, sort, page)
	}
	return modPage{}, errors.New("unknown site")
}

/* ---- matching names ---- */

func squash(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// sameGame allows for a publisher's prefix ("Tom Clancy's …") but not sequels.
func sameGame(a, b string) bool {
	x, y := squash(a), squash(b)
	if x == y {
		return x != ""
	}
	if len(x) < len(y) {
		x, y = y, x
	}
	return len(y) >= 12 && strings.HasSuffix(x, y)
}

// shortName drops the marks and prefixes that confuse the sites' search.
func shortName(s string) string {
	s = strings.NewReplacer("™", "", "®", "", "©", "", "’", "'").Replace(s)
	return strings.TrimSpace(strings.TrimPrefix(s, "Tom Clancy's "))
}

var tags = regexp.MustCompile(`<[^>]*>|\[/?[a-zA-Z*]+(=[^\]]*)?\]`)

func tidy(s string) string {
	s = strings.Join(strings.Fields(html.UnescapeString(tags.ReplaceAllString(html.UnescapeString(s), " "))), " ")
	if r := []rune(s); len(r) > 260 {
		s = string(r[:260]) + "…"
	}
	return s
}

func unix(s string) int64 {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0
	}
	return t.Unix()
}

/* ---- GameBanana: open, no key ---- */

func (m *modSites) banana(name, q, sort string, page int) (modPage, error) {
	id, err := m.gameID("gamebanana", name, func() (string, error) {
		var r struct {
			Records []struct {
				ID   int64  `json:"_idRow"`
				Name string `json:"_sName"`
			} `json:"_aRecords"`
		}
		v := url.Values{"_sModelName": {"Game"}, "_sOrder": {"best_match"}, "_sSearchString": {shortName(name)}}
		if err := m.get(bananaAPI+"/Util/Search/Results?"+v.Encode(), nil, &r); err != nil {
			return "", err
		}
		for _, x := range r.Records {
			if squash(x.Name) == squash(name) {
				return strconv.FormatInt(x.ID, 10), nil
			}
		}
		for _, x := range r.Records {
			if sameGame(x.Name, name) {
				return strconv.FormatInt(x.ID, 10), nil
			}
		}
		return "", nil
	})
	if err != nil || id == "" {
		return modPage{State: "none"}, err
	}
	v := url.Values{"_nPerpage": {strconv.Itoa(perPage)}, "_nPage": {strconv.Itoa(page)}, "_aFilters[Generic_Game]": {id}, "_sSort": {"Generic_MostLiked"}}
	if sort == "new" {
		v.Set("_sSort", "Generic_LatestModified")
	}
	if q = strings.TrimSpace(strings.ReplaceAll(q, ",", " ")); q != "" {
		v.Set("_aFilters[Generic_Name]", "contains,"+q)
	}
	var r struct {
		Meta struct {
			Count    int  `json:"_nRecordCount"`
			Complete bool `json:"_bIsComplete"`
		} `json:"_aMetadata"`
		Records []struct {
			Name     string `json:"_sName"`
			URL      string `json:"_sProfileUrl"`
			Modified int64  `json:"_tsDateModified"`
			Likes    int64  `json:"_nLikeCount"`
			Views    int64  `json:"_nViewCount"`
			Ratings  bool   `json:"_bHasContentRatings"`
			Shown    string `json:"_sInitialVisibility"`
			By       struct {
				Name string `json:"_sName"`
			} `json:"_aSubmitter"`
			Category struct {
				Name string `json:"_sName"`
			} `json:"_aRootCategory"`
			Media json.RawMessage `json:"_aPreviewMedia"`
		} `json:"_aRecords"`
	}
	if err := m.get(bananaAPI+"/Mod/Index?"+v.Encode(), nil, &r); err != nil {
		return modPage{}, err
	}
	p := modPage{State: "ok", Total: r.Meta.Count, More: !r.Meta.Complete && len(r.Records) > 0, Mods: []Mod{}, Page: "https://gamebanana.com/games/" + id}
	for _, x := range r.Records {
		if x.Ratings || (x.Shown != "" && x.Shown != "show") { // flagged as adult or graphic
			continue
		}
		var media struct {
			Images []struct {
				Base string `json:"_sBaseUrl"`
				File string `json:"_sFile"`
				Mid  string `json:"_sFile530"`
			} `json:"_aImages"`
		}
		_ = json.Unmarshal(x.Media, &media)
		img := ""
		if len(media.Images) > 0 {
			f := media.Images[0].Mid
			if f == "" {
				f = media.Images[0].File
			}
			img = media.Images[0].Base + "/" + f
		}
		p.Mods = append(p.Mods, Mod{Name: tidy(x.Name), Author: x.By.Name, Summary: x.Category.Name, Image: img, URL: x.URL, Likes: x.Likes, Views: x.Views, Updated: x.Modified})
	}
	return p, nil
}

/* ---- Thunderstore: open, no key ---- */

func thunderSlug(appID, name string) string {
	if s := thunderByApp[appID]; s != "" {
		return s
	}
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(shortName(name)) {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		case r == '\'':
		default:
			dash = true
		}
	}
	return b.String()
}

func (m *modSites) thunder(appID, name, q, sort string, page int) (modPage, error) {
	slug := thunderSlug(appID, name)
	if slug == "" {
		return modPage{State: "none"}, nil
	}
	v := url.Values{"ordering": {"most-downloaded"}, "page": {strconv.Itoa(page)}}
	if sort == "new" {
		v.Set("ordering", "last-updated")
	}
	if q != "" {
		v.Set("q", q)
	}
	var r struct {
		Count   int     `json:"count"`
		Next    *string `json:"next"`
		Results []struct {
			Name        string `json:"name"`
			Namespace   string `json:"namespace"`
			Description string `json:"description"`
			Icon        string `json:"icon_url"`
			Downloads   int64  `json:"download_count"`
			Rating      int64  `json:"rating_count"`
			Updated     string `json:"last_updated"`
			NSFW        bool   `json:"is_nsfw"`
			Deprecated  bool   `json:"is_deprecated"`
		} `json:"results"`
	}
	err := m.get(thunderAPI+"/"+slug+"/?"+v.Encode(), nil, &r)
	var code httpStatus
	if errors.As(err, &code) && code == 404 {
		return modPage{State: "none"}, nil
	}
	if err != nil {
		return modPage{}, err
	}
	site := "https://thunderstore.io/c/" + slug + "/"
	p := modPage{State: "ok", Total: r.Count, More: r.Next != nil, Mods: []Mod{}, Page: site}
	for _, x := range r.Results {
		if x.NSFW || x.Deprecated {
			continue
		}
		p.Mods = append(p.Mods, Mod{Name: strings.ReplaceAll(x.Name, "_", " "), Author: x.Namespace, Summary: tidy(x.Description), Image: x.Icon,
			URL: site + "p/" + url.PathEscape(x.Namespace) + "/" + url.PathEscape(x.Name) + "/", Downloads: x.Downloads, Likes: x.Rating, Updated: unix(x.Updated)})
	}
	return p, nil
}

/* ---- Nexus Mods: works with the player's own key if it asks for one ---- */

const nexusGames = `query Games($name: String!) { games(count: 20, filter: {name: [{value: $name, op: MATCHES}]}) { nodes { name domainName modCount } } }`
const nexusMods = `query Mods($filter: ModsFilter!, $sort: [ModsSort!], $count: Int!, $offset: Int!) { mods(filter: $filter, sort: $sort, count: $count, offset: $offset) { totalCount nodes { modId name summary author downloads endorsements updatedAt thumbnailUrl pictureUrl adultContent } } }`

func (m *modSites) ask(query string, vars map[string]any, data any) error {
	b, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
	var r struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	err := m.get(nexusAPI, b, &r)
	var code httpStatus
	if errors.As(err, &code) && (code == 401 || code == 403) {
		return errNeedsKey
	}
	if err != nil {
		return err
	}
	if len(r.Errors) > 0 {
		if t := strings.ToLower(r.Errors[0].Message); strings.Contains(t, "auth") || strings.Contains(t, "logged in") || strings.Contains(t, "permission") {
			return errNeedsKey
		}
		return errors.New("nexus: " + r.Errors[0].Message)
	}
	return json.Unmarshal(r.Data, data)
}

func (m *modSites) nexus(name, q, sort string, page int) (modPage, error) {
	domain, err := m.gameID("nexus", name, func() (string, error) {
		var d struct {
			Games struct {
				Nodes []struct{ Name, DomainName string }
			}
		}
		if err := m.ask(nexusGames, map[string]any{"name": shortName(name)}, &d); err != nil {
			return "", err
		}
		for _, x := range d.Games.Nodes {
			if squash(x.Name) == squash(name) {
				return x.DomainName, nil
			}
		}
		for _, x := range d.Games.Nodes {
			if sameGame(x.Name, name) {
				return x.DomainName, nil
			}
		}
		return "", nil
	})
	if err != nil || domain == "" {
		return modPage{State: "none"}, err
	}
	filter := map[string]any{"op": "AND",
		"gameDomainName": []any{map[string]any{"value": domain, "op": "EQUALS"}},
		"adultContent":   []any{map[string]any{"value": false, "op": "EQUALS"}}}
	if q != "" {
		filter["name"] = []any{map[string]any{"value": q, "op": "WILDCARD"}}
	}
	order := "downloads"
	if sort == "new" {
		order = "updatedAt"
	}
	var d struct {
		Mods struct {
			TotalCount int
			Nodes      []struct {
				ModID                    int64
				Name, Summary, Author    string
				Downloads, Endorsements  int64
				UpdatedAt                string
				ThumbnailURL, PictureURL string
				AdultContent             bool
			}
		}
	}
	err = m.ask(nexusMods, map[string]any{"filter": filter, "sort": []any{map[string]any{order: map[string]any{"direction": "DESC"}}}, "count": perPage, "offset": (page - 1) * perPage}, &d)
	if err != nil {
		return modPage{}, err
	}
	site := "https://www.nexusmods.com/" + url.PathEscape(domain)
	p := modPage{State: "ok", Total: d.Mods.TotalCount, More: page*perPage < d.Mods.TotalCount && len(d.Mods.Nodes) > 0, Mods: []Mod{}, Page: site}
	for _, x := range d.Mods.Nodes {
		if x.AdultContent {
			continue
		}
		img := x.ThumbnailURL
		if img == "" {
			img = x.PictureURL
		}
		p.Mods = append(p.Mods, Mod{Name: tidy(x.Name), Author: x.Author, Summary: tidy(x.Summary), Image: img, URL: fmt.Sprintf("%s/mods/%d", site, x.ModID), Downloads: x.Downloads, Likes: x.Endorsements, Updated: unix(x.UpdatedAt)})
	}
	return p, nil
}

/* ---- links and folders ---- */

var modSitesAllowed = []string{"nexusmods.com", "gamebanana.com", "thunderstore.io", "beamng.com", "overtake.gg"}

// modLink only lets the mod sites themselves through to the web browser.
func modLink(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	for _, ok := range modSitesAllowed {
		if h == ok || strings.HasSuffix(h, "."+ok) {
			return true
		}
	}
	return false
}

// modsFolder finds where a game keeps its mods, or "" if there isn't one yet.
func modsFolder(g *Game) string {
	var try []string
	if squash(g.Name) == "beamngdrive" {
		local := os.Getenv("LOCALAPPDATA")
		try = append(try, filepath.Join(local, "BeamNG", "BeamNG.drive", "current", "mods"), filepath.Join(local, "BeamNG.drive", "current", "mods"))
	}
	if g.Dir != "" {
		if squash(g.Name) == "assettocorsa" {
			try = append(try, filepath.Join(g.Dir, "content"))
		}
		for _, d := range [][]string{{"BepInEx", "plugins"}, {"Mods"}, {"mods"}, {"~mods"}} {
			try = append(try, filepath.Join(append([]string{g.Dir}, d...)...))
		}
	}
	for _, p := range try {
		if isDir(p) {
			return p
		}
	}
	return ""
}

func (a *app) modRoutes(m *http.ServeMux, read func(*http.Request, any) error, reply func(http.ResponseWriter, any), result func(http.ResponseWriter, error)) {
	game := func(id string) *Game {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.games[id]
	}
	m.HandleFunc("GET /api/mods", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		g := game(v.Get("id"))
		if g == nil {
			reply(w, modPage{State: "none", Mods: []Mod{}})
			return
		}
		page, _ := strconv.Atoi(v.Get("page"))
		q := strings.TrimSpace(v.Get("q"))
		if len(q) > 80 {
			q = q[:80]
		}
		p, err := a.mods.list(v.Get("site"), strings.TrimPrefix(g.ID, "steam:"), g.Name, q, v.Get("sort"), max(page, 1))
		switch {
		case errors.Is(err, errNeedsKey):
			p = modPage{State: "key"}
		case err != nil:
			log.Println("mods:", v.Get("site"), g.Name, err)
			p = modPage{State: "error"}
		}
		if p.Mods == nil {
			p.Mods = []Mod{}
		}
		reply(w, p)
	})
	m.HandleFunc("GET /api/modsinfo", func(w http.ResponseWriter, r *http.Request) {
		g := game(r.URL.Query().Get("id"))
		if g == nil {
			http.NotFound(w, r)
			return
		}
		a.mu.Lock()
		hasKey := a.state.NexusKey != ""
		a.mu.Unlock()
		reply(w, map[string]any{"folder": modsFolder(g) != "", "nexusKey": hasKey})
	})
	m.HandleFunc("POST /api/modsfolder", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ ID string }
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		g := game(q.ID)
		p := ""
		if g != nil {
			p = modsFolder(g)
		}
		if p == "" {
			result(w, errors.New("There's no mods folder for this game yet."))
			return
		}
		result(w, a.h.open(p))
	})
	m.HandleFunc("POST /api/workshop", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ ID string }
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		g := game(q.ID)
		if g == nil || !g.Workshop {
			result(w, errors.New("This game doesn't have a Steam Workshop."))
			return
		}
		if a.h.open("steam://url/SteamWorkshopPage/"+strings.TrimPrefix(g.ID, "steam:")) != nil {
			result(w, errors.New("Couldn't open Steam. Check that it's installed, then try again."))
			return
		}
		result(w, nil)
	})
	m.HandleFunc("POST /api/link", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ URL string }
		if err := read(r, &q); err != nil || !modLink(q.URL) {
			result(w, errors.New("Tandem can't open that link."))
			return
		}
		if a.h.open(q.URL) != nil {
			result(w, errors.New("Couldn't open your web browser."))
			return
		}
		result(w, nil)
	})
	m.HandleFunc("POST /api/nexuskey", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Key string }
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		sealed := ""
		if k := strings.TrimSpace(q.Key); k != "" {
			var err error
			if sealed, err = a.h.seal(k); err != nil {
				log.Println("seal:", err)
				result(w, errors.New("Windows couldn't store the key safely, so it wasn't saved."))
				return
			}
		}
		a.mu.Lock()
		a.state.NexusKey = sealed
		a.save()
		a.mu.Unlock()
		a.mods.forget()
		result(w, nil)
	})
	m.HandleFunc("GET /modart", func(w http.ResponseWriter, r *http.Request) {
		p, err := a.modArt.fetch(r.URL.Query().Get("u"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		b, err := os.ReadFile(p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", http.DetectContentType(b))
		w.Header().Set("Cache-Control", "max-age=86400")
		_, _ = w.Write(b)
	})
}

// clearOld keeps the mod pictures from piling up.
func clearOld(dir string, age time.Duration) {
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if i, err := f.Info(); err == nil && time.Since(i.ModTime()) > age {
			_ = os.Remove(filepath.Join(dir, f.Name()))
		}
	}
}
