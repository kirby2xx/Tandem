package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Folder is a group of games the player made.
type Folder struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Games []string `json:"games"`
}

type pictures struct {
	Cover string `json:"cover,omitempty"`
	Hero  string `json:"hero,omitempty"`
}

// takePicture copies a picture the player chose into Tandem's own folder.
func (a *app) takePicture(src string) (string, error) {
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
	if os.MkdirAll(a.customDir(), 0o755) != nil || writeAtomic(filepath.Join(a.customDir(), name), b) != nil {
		return "", errors.New("Tandem couldn't save that picture. Check that your drive isn't full.")
	}
	return name, nil
}

// applyPictures must be called with a.mu held.
func (a *app) applyPictures() {
	for id, p := range a.state.Pictures {
		g := a.games[id]
		if g == nil || g.art == nil {
			continue
		}
		if p.Cover != "" {
			g.art["cover"] = artSource{file: filepath.Join(a.customDir(), p.Cover)}
		}
		if p.Hero != "" {
			g.art["hero"] = artSource{file: filepath.Join(a.customDir(), p.Hero)}
		}
		g.Rev, g.OwnPictures = g.Rev+p.Cover+p.Hero, true
	}
}

func (a *app) setPictures(id, cover, hero string, clear bool) error {
	c, err := a.takePicture(cover)
	if err != nil {
		return err
	}
	h, err := a.takePicture(hero)
	if err != nil {
		return err
	}
	a.mu.Lock()
	p := a.state.Pictures[id]
	drop := func(f *string, next string) {
		if next == "" && !clear {
			return
		}
		if *f != "" {
			_ = os.Remove(filepath.Join(a.customDir(), *f))
		}
		*f = next
	}
	drop(&p.Cover, c)
	drop(&p.Hero, h)
	if p == (pictures{}) {
		delete(a.state.Pictures, id)
	} else {
		a.state.Pictures[id] = p
	}
	a.save()
	a.mu.Unlock()
	a.scan()
	return nil
}

// saveFolder makes a folder (empty id), renames one, or deletes it.
func (a *app) saveFolder(id, name string, remove bool, first string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40])
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !remove {
		if name == "" {
			return "", errors.New("Give the folder a name first.")
		}
		for _, f := range a.state.Folders {
			if f.ID != id && strings.EqualFold(f.Name, name) {
				return "", errors.New("You already have a folder called " + f.Name + ".")
			}
		}
	}
	if id == "" {
		f := &Folder{ID: randomID(), Name: name, Games: []string{}}
		if a.games[first] != nil {
			f.Games = append(f.Games, first)
		}
		a.state.Folders = append(a.state.Folders, f)
		a.save()
		return f.ID, nil
	}
	for i, f := range a.state.Folders {
		if f.ID != id {
			continue
		}
		if remove {
			a.state.Folders = append(a.state.Folders[:i:i], a.state.Folders[i+1:]...)
		} else {
			f.Name = name
		}
		a.save()
		return id, nil
	}
	return "", errors.New("That folder has already been deleted.")
}

func (a *app) putInFolder(folder, game string, in bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, f := range a.state.Folders {
		if f.ID != folder {
			continue
		}
		kept := []string{}
		for _, g := range f.Games {
			if g != game {
				kept = append(kept, g)
			}
		}
		if in {
			kept = append(kept, game)
		}
		f.Games = kept
		a.save()
		return nil
	}
	return errors.New("That folder has been deleted.")
}

func (a *app) folderRoutes(m *http.ServeMux, read func(*http.Request, any) error, reply func(http.ResponseWriter, any), result func(http.ResponseWriter, error)) {
	m.HandleFunc("POST /api/group", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID, Name, Game string
			Remove         bool
		}
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		id, err := a.saveFolder(q.ID, q.Name, q.Remove, q.Game)
		if err != nil {
			result(w, err)
			return
		}
		reply(w, map[string]string{"id": id})
	})
	m.HandleFunc("POST /api/ingroup", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Group, ID string
			In        bool
		}
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		result(w, a.putInFolder(q.Group, q.ID, q.In))
	})
	m.HandleFunc("POST /api/pictures", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID, Cover, Hero string
			Clear           bool
		}
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		result(w, a.setPictures(q.ID, q.Cover, q.Hero, q.Clear))
	})
}
