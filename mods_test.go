package main

import "testing"

func TestModNames(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"BeamNG.drive", "BeamNG.drive", true},
		{"Rainbow Six: Siege", "Tom Clancy's Rainbow Six Siege", true},
		{"Rise of the Tomb Raider", "Shadow of the Tomb Raider", false},
		{"Tomb Raider", "Rise of the Tomb Raider", false},
		{"Assetto Corsa", "Assetto Corsa Competizione", false},
		{"Rocket League", "Rocket League®", true},
		{"", "", false},
	} {
		if sameGame(c.a, c.b) != c.same {
			t.Errorf("%q / %q", c.a, c.b)
		}
	}
	if s := thunderSlug("", "Tom Clancy's Rainbow Six® Siege"); s != "rainbow-six-siege" {
		t.Error(s)
	}
	if s := thunderSlug("3164500", "Schedule I"); s != "schedule-i" {
		t.Error(s)
	}
	for u, ok := range map[string]bool{
		"https://gamebanana.com/mods/1":         true,
		"https://www.nexusmods.com/beamngdrive": true,
		"https://gamebanana.com.evil.test/":     false,
		"https://user@gamebanana.com/":          false,
		"file:///C:/Windows/System32/calc.exe":  false,
		"http://gamebanana.com/":                false,
		"https://evil.test/?gamebanana.com":     false,
	} {
		if modLink(u) != ok {
			t.Error(u)
		}
	}
	if s := tidy("A &quot;big&quot; <br> [b]mod[/b]"); s != `A "big" mod` {
		t.Error(s)
	}
}
