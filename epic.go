package main

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type epicItem struct {
	DisplayName, AppName, MainGameAppName string
	CatalogNamespace, CatalogItemId       string
	InstallLocation                       string
	InstallSize                           int64
	AppCategories                         []string
	BIsIncompleteInstall                  bool `json:"bIsIncompleteInstall"`
}

type epicCatalogItem struct {
	ID         string `json:"id"`
	Namespace  string `json:"namespace"`
	Title      string `json:"title"`
	Categories []struct {
		Path string `json:"path"`
	} `json:"categories"`
	KeyImages []struct {
		Type string `json:"type"`
		URL  string `json:"url"`
	} `json:"keyImages"`
	ReleaseInfo []struct {
		AppID    string   `json:"appId"`
		Platform []string `json:"platform"`
	} `json:"releaseInfo"`
	MainGameItem *struct {
		ID string `json:"id"`
	} `json:"mainGameItem"`
}

func (c epicCatalogItem) has(cat string) bool {
	for _, x := range c.Categories {
		if x.Path == cat || strings.HasPrefix(x.Path, cat+"/") {
			return true
		}
	}
	return false
}

// scanEpic reads the Epic launcher's data folder (…\EpicGamesLauncher\Data).
func scanEpic(data string) ([]*Game, error) {
	if data == "" {
		return nil, nil
	}
	if _, err := os.Stat(data); err != nil {
		return nil, err
	}
	catalog := readEpicCatalog(filepath.Join(data, "Catalog", "catcache.bin"))
	byItem, byApp := map[string]epicCatalogItem{}, map[string]epicCatalogItem{}
	for _, c := range catalog {
		byItem[c.Namespace+":"+c.ID] = c
		for _, r := range c.ReleaseInfo {
			byApp[r.AppID] = c
		}
	}

	items := []epicItem{}
	files, _ := filepath.Glob(filepath.Join(data, "Manifests", "*.item"))
	for _, f := range files {
		var it epicItem
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &it) == nil {
			items = append(items, it)
		}
	}
	items = append(items, readEpicInstalled(filepath.Join(data, "..", "..", "UnrealEngineLauncher", "LauncherInstalled.dat"))...)

	seen, seenItem := map[string]bool{}, map[string]bool{}
	var out []*Game
	for _, it := range items {
		if it.AppName == "" || seen[it.AppName] || it.BIsIncompleteInstall || !isDir(it.InstallLocation) {
			continue
		}
		c, known := byItem[it.CatalogNamespace+":"+it.CatalogItemId]
		if !known {
			c, known = byApp[it.AppName]
		}
		if !epicPlayable(it, c, known) {
			continue
		}
		name := it.DisplayName
		if name == "" {
			name = c.Title
		}
		if name == "" {
			name = filepath.Base(strings.ReplaceAll(it.InstallLocation, "\\", "/"))
		}
		seen[it.AppName], seenItem[it.CatalogNamespace+":"+it.CatalogItemId] = true, true
		g := &Game{ID: "epic:" + it.AppName, Store: "epic", Name: name, Installed: true, Dir: it.InstallLocation, Size: it.InstallSize}
		g.launch = epicApp(it.CatalogNamespace, it.CatalogItemId, it.AppName)
		epicArt(g, c)
		out = append(out, g)
	}

	for _, c := range catalog {
		if seenItem[c.Namespace+":"+c.ID] || c.Title == "" || c.MainGameItem != nil || !c.has("games") || c.has("addons") || c.has("mods") {
			continue
		}
		app := ""
		for _, r := range c.ReleaseInfo {
			for _, p := range r.Platform {
				if p == "Windows" && app == "" {
					app = r.AppID
				}
			}
		}
		if app == "" || seen[app] {
			continue
		}
		seen[app] = true
		g := &Game{ID: "epic:" + app, Store: "epic", Name: c.Title, launch: epicApp(c.Namespace, c.ID, app)}
		epicArt(g, c)
		out = append(out, g)
	}
	return out, nil
}

// epicPlayable drops add-ons, Unreal Engine builds and plugins.
func epicPlayable(it epicItem, c epicCatalogItem, known bool) bool {
	if it.MainGameAppName != "" && it.MainGameAppName != it.AppName {
		return false
	}
	if strings.HasPrefix(it.AppName, "UE_") || strings.HasPrefix(it.AppName, "QuixelBridge") {
		return false
	}
	if len(it.AppCategories) > 0 {
		for _, a := range it.AppCategories {
			if a == "games" {
				return true
			}
		}
		return false
	}
	return !known || (c.has("games") && c.MainGameItem == nil)
}

func epicApp(ns, item, app string) string {
	if ns == "" || item == "" {
		return url.PathEscape(app)
	}
	return url.PathEscape(ns) + "%3A" + url.PathEscape(item) + "%3A" + url.PathEscape(app)
}

func readEpicCatalog(path string) []epicCatalogItem {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(src)))
	if err != nil {
		return nil
	}
	var raw []json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	var out []epicCatalogItem
	for _, r := range raw { // one odd entry shouldn't lose the rest
		var c epicCatalogItem
		if json.Unmarshal(r, &c) == nil {
			out = append(out, c)
		}
	}
	return out
}

// readEpicInstalled is a second list Epic keeps; it covers missing .item files.
func readEpicInstalled(path string) []epicItem {
	var list struct {
		InstallationList []struct{ InstallLocation, NamespaceId, ItemId, AppName string }
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &list) != nil {
		return nil
	}
	var out []epicItem
	for _, x := range list.InstallationList {
		if _, err := os.Stat(x.InstallLocation); err != nil {
			continue
		}
		out = append(out, epicItem{AppName: x.AppName, CatalogNamespace: x.NamespaceId, CatalogItemId: x.ItemId, InstallLocation: x.InstallLocation})
	}
	return out
}

func epicArt(g *Game, c epicCatalogItem) {
	find := func(resize string, types ...string) []string {
		var u []string
		for _, t := range types {
			for _, k := range c.KeyImages {
				if k.Type == t && k.URL != "" {
					s := k.URL
					if !strings.Contains(s, "?") {
						s += resize
					}
					u = append(u, s)
				}
			}
		}
		return u
	}
	g.art = map[string]artSource{
		"cover": {urls: find("?w=600&h=800&resize=1", "DieselGameBoxTall", "OfferImageTall", "DieselStoreFrontTall", "Thumbnail"), lookup: g.Name},
		"hero":  {urls: find("?w=2560&h=1440&resize=1", "DieselGameBox", "OfferImageWide", "DieselStoreFrontWide", "Featured"), lookup: g.Name},
		"logo":  {urls: find("", "DieselGameBoxLogo")},
	}
}
