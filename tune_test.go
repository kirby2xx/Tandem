package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSettingEdits(t *testing.T) {
	ini := "[A]\r\nX=1\r\n\r\n[VIDEO]\r\nX = 2\r\nPATH=a=b\r\n"
	out, err := setSetting([]byte(ini), "v.ini", "VIDEO", "X", "9")
	if err != nil || string(out) != "[A]\r\nX=1\r\n\r\n[VIDEO]\r\nX =9\r\nPATH=a=b\r\n" {
		t.Fatalf("%q %v", out, err)
	}
	added, _ := setSetting([]byte(ini), "v.ini", "VIDEO", "NEW", "1")
	if got := removeSetting(added, "v.ini", "VIDEO", "NEW"); string(got) != ini {
		t.Fatalf("%q", got)
	}
	if _, err := setSetting([]byte(ini), "v.ini", "NOPE", "X", "1"); err == nil {
		t.Fatal("changed a section that isn't there")
	}
	js := "{\n  \"a\":0.80,\n  \"q\":\"Low\",\n  \"n\":{\n    \"z\":1\n  },\n  \"last\":false\n}"
	b, _ := setSetting([]byte(js), "s.json", "", "q", `"High"`)
	b, _ = setSetting(b, "s.json", "", "last", "true")
	b, _ = setSetting(b, "s.json", "", "added", "4")
	if !json.Valid(b) || !strings.Contains(string(b), `"q":"High"`) || !strings.Contains(string(b), `"a":0.80`) {
		t.Fatalf("%s", b)
	}
}

func TestTiers(t *testing.T) {
	for name, want := range map[string]int{"AMD Radeon RX 9070 XT": 5, "AMD Radeon RX 9070": 5, "NVIDIA GeForce RTX 4070 SUPER": 4, "NVIDIA GeForce RTX 5070 Ti": 5, "NVIDIA GeForce RTX 3060": 2, "NVIDIA GeForce RTX 3060 Ti": 3,
		"AMD Radeon(TM) RX 6800 XT": 4, "AMD Radeon RX 6800": 3, "AMD Radeon RX 7600": 2, "NVIDIA GeForce RTX 4070 Laptop GPU": 3, "Mystery 9000": 1} {
		h := Hardware{GPU: name}
		h.rate()
		if h.GPUTier != want {
			t.Errorf("%s: %d, want %d", name, h.GPUTier, want)
		}
	}
	h := Hardware{CPU: "AMD Ryzen 7 7800X3D 8-Core Processor"}
	if h.rate(); !h.FastCPU {
		t.Error("7800X3D")
	}
}
