package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Hardware is what this PC has, as Windows reports it.
type Hardware struct {
	GPU     string `json:"gpu"`
	VRAM    int    `json:"vram"` // GB
	CPU     string `json:"cpu"`
	RAM     int    `json:"ram"` // GB
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Hz      int    `json:"hz"`    // in use now
	MaxHz   int    `json:"maxHz"` // the most the screen offers at this size
	GPUTier int    `json:"tier"`  // 1 (entry) to 5 (top)
	FastCPU bool   `json:"fastCPU"`
}

var tiers = []struct {
	tier int
	re   *regexp.Regexp
}{
	{5, regexp.MustCompile(`RTX (4080|4090|5070 TI|5080|5090)|RX (7900 XTX?|9070( XT)?)\b`)},
	{4, regexp.MustCompile(`RTX (3080|3090|4070|5070)|RX (6800 XT|69[05]0 XT|7800 XT|7900 GRE)`)},
	{3, regexp.MustCompile(`RTX (2080|3060 TI|3070|4060|5060)|RX (67[05]0 XT|6800|7600 XT|7700 XT|9060)|ARC.*(A770|B5[78]0)`)},
	{2, regexp.MustCompile(`RTX (20[67]0|3050|3060|4050|5050)|GTX (1070|1080|16[56]0)|RX (5[67]00|6[56][05]0|7600|VEGA)|ARC.*A7?[57]`)},
}

// rate works out how strong the parts are. Unknown cards go by their memory.
func (h *Hardware) rate() {
	g := strings.ToUpper(h.GPU)
	g = strings.NewReplacer("(TM)", "", "(R)", "", "SUPER", "").Replace(g)
	g = strings.Join(strings.Fields(g), " ")
	h.GPUTier = 0
	for _, t := range tiers {
		if t.re.MatchString(g) {
			h.GPUTier = t.tier
			break
		}
	}
	if h.GPUTier == 0 {
		h.GPUTier = min(4, max(1, h.VRAM/4)) // 4 GB: 1, 8 GB: 2, 12 GB: 3, 16 GB: 4
	}
	if strings.Contains(g, "LAPTOP") || strings.Contains(g, "MOBILE") {
		h.GPUTier = max(1, h.GPUTier-1)
	}
	h.FastCPU = regexp.MustCompile(`X3D|RYZEN \d 5[6-9]\d\d|RYZEN \d [79]\d\d\d|I[579]-1[2-9]\d\d\d|ULTRA [579]`).MatchString(strings.ToUpper(h.CPU))
}

// level is 1 to 5: how much this PC can afford at this screen size and goal.
func (h Hardware) level(goal string) int {
	l := h.GPUTier
	if px := h.Width * h.Height; px >= 3840*2160 {
		l--
	} else if px > 0 && px <= 1920*1080 {
		l++
	}
	switch goal {
	case "balanced":
		l--
	case "fps":
		l -= 4
	}
	if !h.FastCPU && goal != "looks" {
		l-- // an older processor holds the frame rate back too
	}
	return min(5, max(1, l))
}

// Change is one setting. From and To are what the player reads; the rest says
// where it lives.
type Change struct {
	Label string `json:"label"`
	From  string `json:"from"`
	To    string `json:"to"`

	file, section, key, value string
}

type plan struct {
	Goal     string   `json:"goal"`
	Hardware Hardware `json:"hardware"`
	Changes  []Change `json:"changes"`
	Same     int      `json:"same"` // settings that are already right
	Tips     []string `json:"tips"`
	Edits    bool     `json:"edits"` // Tandem knows this game's settings file
	Missing  bool     `json:"missing"`
	Undo     bool     `json:"undo"`
}

// undoStep remembers one setting as it was before Tandem changed it.
type undoStep struct {
	File    string `json:"file"`
	Section string `json:"section"`
	Key     string `json:"key"`
	Old     string `json:"old"`
	Had     bool   `json:"had"`
}

type want struct {
	section, key, value, label string
	skipNew                    bool // leave it alone if the file doesn't mention it
}

type profile struct {
	competitive bool
	files       func(a *app, g *Game) string // "" if the game hasn't saved its settings yet
	wants       func(h Hardware, goal string, g *Game) []want
	names       map[string]map[string]string // key -> raw value -> words
	tips        func(h Hardware, goal string) []string
}

func newest(pattern string) string {
	files, _ := filepath.Glob(pattern)
	best, when := "", time.Time{}
	for _, f := range files {
		if st, err := os.Stat(f); err == nil && st.ModTime().After(when) {
			best, when = f, st.ModTime()
		}
	}
	return best
}

func step(l int, values ...string) string { return values[min(l, len(values))-1] } // level 1 is the first

var onOff = map[string]string{"0": "Off", "1": "On", "true": "On", "false": "Off", "True": "On", "False": "Off"}
var six = map[string]string{"0": "Minimum", "1": "Low", "2": "Medium", "3": "High", "4": "Very high", "5": "Maximum"}
var sixOff = map[string]string{"0": "Off", "1": "Minimum", "2": "Low", "3": "Medium", "4": "High", "5": "Maximum"}
var epic = map[string]string{"0": "Low", "1": "Medium", "2": "High", "3": "Epic", "4": "Cinematic"}

var profiles = map[string]profile{
	"beamngdrive": {
		files: func(a *app, g *Game) string {
			for _, d := range []string{filepath.Join("BeamNG", "BeamNG.drive"), "BeamNG.drive"} {
				if f := filepath.Join(a.h.localDir(), d, "current", "settings", "settings.json"); exists(f) {
					return f
				}
			}
			return ""
		},
		wants: func(h Hardware, goal string, g *Game) []want {
			// The values come from the presets that ship with the game itself.
			name := step(h.level(goal), "Low", "Normal", "Normal", "High", "Ultra")
			if goal == "fps" && h.GPUTier <= 1 {
				name = "Lowest"
			}
			var presets map[string]map[string]any
			b, err := os.ReadFile(filepath.Join(g.Dir, "lua", "ge", "extensions", "core", "settings", "settingsPresets.json"))
			if err != nil || json.Unmarshal(b, &presets) != nil || len(presets[name]) == 0 {
				return nil
			}
			labels := map[string]string{"GraphicMeshQuality": "Car and object detail", "GraphicTerrainQuality": "Ground detail", "GraphicTextureQuality": "Textures", "GraphicLightingQuality": "Lighting", "GraphicShadowsQuality": "Shadows",
				"GraphicAnisotropic": "Texture sharpness", "GraphicGrassDensity": "Grass", "GraphicDynReflectionQuality": "Reflections", "GraphicDynMirrorsQuality": "Mirrors", "GraphicCloudsQuality": "Clouds", "GraphicClusteredQuality": "Light sources",
				"PostFXSSAOGeneralQuality": "Contact shadows", "PostFXScreenSpaceShadowsEnabled": "Fine shadows", "GraphicMaxDecalCount": "Skid marks and dirt",
				"lastSplitCastersEnabled": "Extra distant shadows", "vehicleShadowEnabled": "Extra car shadows", "PostFXSpecularOcclusionEnabled": "Shine detail", "PostFXSSREnabled": "Screen reflections", "PostFXSSRQuality": "Screen reflection quality", "SkipGenerateLicencePlate": "Number plates"}
			always := map[string]bool{} // off in every preset
			for k := range presets[name] {
				always[k] = true
				for n, p := range presets {
					if n != "Custom" && fmt.Sprint(p[k]) != "false" && fmt.Sprint(p[k]) != "Off" {
						always[k] = false
					}
				}
			}
			w := []want{{"", "GraphicOverallQuality", `"` + name + `"`, "Overall quality", false}}
			for _, k := range sortedKeys(presets[name]) {
				v, _ := json.Marshal(presets[name][k])
				label := labels[k]
				if label == "" {
					label = k
				}
				w = append(w, want{"", k, string(v), label, always[k]})
			}
			if h.MaxHz > 30 {
				w = append(w, want{"", "GraphicDisplayRefreshRates", strconv.Itoa(h.MaxHz), "Refresh rate (Hz)", false})
			}
			return w
		},
		names: map[string]map[string]string{"GraphicGrassDensity": {"0": "Off", "0.25": "25%", "0.5": "50%", "0.75": "75%", "1": "100%"}, "GraphicAnisotropic": {"0": "Off", "2": "2x", "4": "4x", "8": "8x", "16": "16x"},
			"SkipGenerateLicencePlate": {"true": "Off", "false": "On"}, "GraphicDynMirrorsQuality": {"Disabled": "Off"}, "GraphicDynReflectionQuality": {"Disabled": "Off"}, "GraphicCloudsQuality": {"Disabled": "Off"}},
		tips: func(h Hardware, goal string) []string {
			return []string{"BeamNG leans on the processor when lots of cars are around. If it stutters, use fewer traffic cars before lowering graphics."}
		},
	},
	"assettocorsa": {
		files: func(a *app, g *Game) string {
			f := filepath.Join(a.h.docsDir(), "Assetto Corsa", "cfg", "video.ini")
			if exists(f) {
				return f
			}
			return ""
		},
		wants: func(h Hardware, goal string, g *Game) []want {
			l := h.level(goal)
			w := []want{
				{"VIDEO", "AASAMPLES", step(l, "1", "2", "4"), "Anti-aliasing", false},
				{"VIDEO", "ANISOTROPIC", step(l, "8", "16"), "Texture sharpness", false},
				{"VIDEO", "SHADOW_MAP_SIZE", step(l, "1024", "2048", "2048", "3072", "4096"), "Shadows", false},
				{"VIDEO", "VSYNC", "0", "V-Sync", false},
				{"ASSETTOCORSA", "WORLD_DETAIL", step(l, "2", "3", "4", "5", "5"), "World detail", false},
				{"EFFECTS", "SMOKE", step(l, "1", "2", "3", "4", "5"), "Smoke", false},
				{"EFFECTS", "MOTION_BLUR", "0", "Motion blur", false},
				{"EFFECTS", "RENDER_SMOKE_IN_MIRROR", step(l, "0", "0", "0", "1"), "Smoke in mirrors", false},
				{"MIRROR", "SIZE", step(l, "512", "512", "1024", "1024", "2048"), "Mirrors", false},
				{"MIRROR", "HQ", step(l, "0", "0", "1"), "High quality mirrors", false},
				{"CUBEMAP", "SIZE", step(l, "512", "1024", "1024", "1024", "2048"), "Reflections", false},
				{"CUBEMAP", "FACES_PER_FRAME", step(l, "1", "2", "2", "3", "4"), "Reflection updates per frame", false},
				{"POST_PROCESS", "QUALITY", step(l, "2", "3", "4", "5"), "Effects quality", false},
				{"POST_PROCESS", "GLARE", step(l, "2", "3", "4", "4", "5"), "Glare", false},
				{"POST_PROCESS", "DOF", "0", "Depth of field", false},
			}
			if h.MaxHz >= 100 {
				// Just under the refresh rate keeps FreeSync or G-Sync working.
				w = append(w, want{"VIDEO", "FPS_CAP_MS", strconv.FormatFloat(1000/float64(h.MaxHz-3), 'f', 4, 64), "Frame rate limit", false})
			}
			return w
		},
		names: map[string]map[string]string{"VSYNC": onOff, "WORLD_DETAIL": six, "SMOKE": sixOff, "QUALITY": six, "GLARE": sixOff, "DOF": sixOff, "HQ": onOff, "RENDER_SMOKE_IN_MIRROR": onOff, "MOTION_BLUR": onOff,
			"AASAMPLES": {"1": "Off", "2": "2x", "4": "4x", "8": "8x"}, "ANISOTROPIC": {"0": "Off", "2": "2x", "4": "4x", "8": "8x", "16": "16x"}},
		tips: func(h Hardware, goal string) []string {
			t := []string{"Racing against a full grid needs more power than driving alone. If it slows down, lower Reflections and Mirrors first."}
			if goal == "looks" {
				t = append(t, "If you use Custom Shaders Patch, its own effects such as rain and weather aren't changed here.")
			}
			return t
		},
	},
	"fortnite": {
		competitive: true,
		files: func(a *app, g *Game) string {
			f := filepath.Join(a.h.localDir(), "FortniteGame", "Saved", "Config", "WindowsClient", "GameUserSettings.ini")
			if exists(f) {
				return f
			}
			return ""
		},
		wants: func(h Hardware, goal string, g *Game) []want {
			const s, f = "ScalabilityGroups", "/Script/FortniteGame.FortGameUserSettings"
			l := h.level(goal)
			q, tex := "0", step(h.GPUTier, "0", "1", "2", "3")
			var w []want
			if goal != "fps" { // in Performance mode it barely matters, so leave the player's choice
				q = step(l, "0", "1", "2", "2", "3")
				w = append(w, want{s, "sg.ViewDistanceQuality", step(l, "1", "2", "2", "3"), "View distance", false})
			}
			return append(w, []want{
				{s, "sg.TextureQuality", tex, "Textures", false}, {s, "sg.ShadowQuality", q, "Shadows", false},
				{s, "sg.EffectsQuality", q, "Effects", false}, {s, "sg.PostProcessQuality", q, "Post processing", false}, {s, "sg.ResolutionQuality", "100.000000", "3D resolution (%)", false},
				{f, "bUseVSync", "False", "V-Sync", false}, {f, "bMotionBlur", "False", "Motion blur", false}, {f, "bUseDynamicResolution", "False", "Changing resolution", false},
			}...)
		},
		names: map[string]map[string]string{"sg.ViewDistanceQuality": {"0": "Near", "1": "Medium", "2": "Far", "3": "Epic"}, "sg.TextureQuality": epic, "sg.ShadowQuality": {"0": "Off", "1": "Medium", "2": "High", "3": "Epic"}, "sg.EffectsQuality": epic, "sg.PostProcessQuality": epic, "bUseVSync": onOff, "bMotionBlur": onOff, "bUseDynamicResolution": onOff, "sg.ResolutionQuality": {"100.000000": "100"}},
		tips: func(h Hardware, goal string) []string {
			if goal == "fps" {
				return []string{"In Fortnite's video settings, Rendering Mode should be Performance. It gives the highest frame rate."}
			}
			return []string{"To see the better graphics, change Rendering Mode to DirectX 12 in Fortnite's video settings. Performance mode ignores most of them.", "The first few matches after switching can stutter while the game prepares. It settles down."}
		},
	},
	"rocketleague": {
		competitive: true,
		files: func(a *app, g *Game) string {
			f := filepath.Join(a.h.docsDir(), "My Games", "Rocket League", "TAGame", "Config", "TASystemSettings.ini")
			if exists(f) {
				return f
			}
			return ""
		},
		wants: func(h Hardware, goal string, g *Game) []want {
			const s = "SystemSettings"
			l := h.level(goal)
			// The same settings the game's own low and high detail profiles use.
			b := func(on bool) string {
				if on {
					return "True"
				}
				return "False"
			}
			nice := goal != "fps" && l >= 2
			return []want{
				{s, "DetailMode", step(l, "0", "1", "2"), "World detail", false}, {s, "DynamicShadows", b(nice), "Shadows", false}, {s, "AmbientOcclusion", b(nice && l >= 3), "Contact shadows", false},
				{s, "Bloom", b(nice), "Bloom", false}, {s, "bAllowLightShafts", b(goal == "looks" && l >= 3), "Light shafts", false}, {s, "LensFlares", b(goal == "looks" && l >= 3), "Lens flares", false},
				{s, "MotionBlur", "False", "Motion blur", false}, {s, "DepthOfField", "False", "Depth of field", false}, {s, "MaxAnisotropy", step(l, "4", "8", "16"), "Texture sharpness", false}, {s, "UseVsync", "False", "V-Sync", false},
			}
		},
		names: map[string]map[string]string{"DetailMode": {"0": "Low", "1": "Medium", "2": "High"}, "DynamicShadows": onOff, "AmbientOcclusion": onOff, "Bloom": onOff, "bAllowLightShafts": onOff, "LensFlares": onOff, "MotionBlur": onOff, "DepthOfField": onOff, "UseVsync": onOff, "MaxAnisotropy": {"4": "4x", "8": "8x", "16": "16x", "2": "2x", "0": "Off"}},
		tips: func(h Hardware, goal string) []string {
			return []string{fmt.Sprintf("In the game's video settings, set Frames Per Second to %s.", fpsWords(h))}
		},
	},
	"rainbowsixsiege": {
		competitive: true,
		files: func(a *app, g *Game) string {
			return newest(filepath.Join(a.h.docsDir(), "My Games", "Rainbow Six - Siege", "*", "GameSettings.ini"))
		},
		wants: func(h Hardware, goal string, g *Game) []want {
			w := []want{{"DISPLAY_SETTINGS", "VSync", "0", "V-Sync", false}, {"DISPLAY", "FPSLimit", "0", "Frame rate limit", false}}
			if h.MaxHz > 30 {
				w = append(w, want{"DISPLAY_SETTINGS", "RefreshRate", fmt.Sprintf("%d.000000", h.MaxHz), "Refresh rate (Hz)", false})
			}
			return w
		},
		names: map[string]map[string]string{"VSync": onOff, "FPSLimit": {"0": "None"}},
		tips: func(h Hardware, goal string) []string {
			t := []string{"Tandem only changes the screen settings here. Siege doesn't explain its quality numbers, so set those in the game."}
			switch goal {
			case "fps":
				return append(t, "In the game: Textures High if you have 8 GB of video memory or more, everything else Low, and no upscaling if you already reach your screen's refresh rate.")
			case "balanced":
				return append(t, "In the game: start from the High preset, then set Shadows to Medium and turn Lens Effects and Depth of Field off.")
			}
			return append(t, "In the game: start from the Ultra preset, then turn Lens Effects and Depth of Field off so you can see clearly.")
		},
	},
}

// advice covers games whose settings Tandem can't change, by squashed name.
var advice = map[string]struct {
	competitive bool
	tips        func(h Hardware, goal string) []string
}{
	"forzahorizon6": {tips: func(h Hardware, goal string) []string {
		return []string{presetTip(h, goal), rayTip(h, goal), upscaleTip(h, goal), "Turn V-Sync off and set the frame rate to unlocked if your screen has FreeSync or G-Sync."}
	}},
	"shadowofthetombraider": {tips: tombTips}, "riseofthetombraider": {tips: tombTips},
	"valorant": {competitive: true, tips: func(h Hardware, goal string) []string {
		return []string{"Turn Multithreaded Rendering on. It helps most on a processor with many cores.", "Set Material, Detail and UI quality to Low and turn Vignette, V-Sync and Bloom off. Enemies are easier to see and it runs faster.", "MSAA 4x smooths edges and costs very little on a strong card.", "Leave the frame rate unlimited, or cap it at " + fpsWords(h) + "."}
	}},
	"heavyrain": {tips: storyTips}, "beyondtwosouls": {tips: storyTips},
	"superhotvr": {tips: func(h Hardware, goal string) []string {
		return []string{"The headset's resolution matters most here. Raise it in SteamVR until you drop below your headset's refresh rate, then go back one step."}
	}},
}

func tombTips(h Hardware, goal string) []string {
	return []string{"Use DirectX 12, or DirectX 11 if it stutters.", presetTip(h, goal), rayTip(h, goal), "Hair quality (TressFX or PureHair) is one of the most expensive settings. Lower it first if you need more speed."}
}
func storyTips(h Hardware, goal string) []string {
	return []string{presetTip(h, goal), "This is a slower, cinematic game, so steady frames matter more than high ones. A limit of 60 is plenty.", "Turn V-Sync on if you see tearing."}
}
func presetTip(h Hardware, goal string) string {
	return "Start from the " + step(h.level(goal), "Low", "Medium", "High", "second-highest", "highest") + " graphics preset."
}
func rayTip(h Hardware, goal string) string {
	if goal == "looks" && h.GPUTier >= 5 {
		return "Your card can handle ray tracing. Turn it on one step at a time, and keep an eye on the frame rate."
	}
	return "Leave ray tracing off. It costs a lot of frames for a small difference."
}
func upscaleTip(h Hardware, goal string) string {
	n := "FSR"
	if strings.Contains(strings.ToUpper(h.GPU), "NVIDIA") {
		n = "DLSS"
	} else if strings.Contains(strings.ToUpper(h.GPU), "INTEL") {
		n = "XeSS"
	}
	if goal == "looks" && h.GPUTier >= 4 {
		return "Leave upscaling off at first. If you need more frames, use " + n + " on Quality."
	}
	return "Use " + n + " on Quality for more frames with almost the same picture."
}
func fpsWords(h Hardware) string {
	if h.MaxHz >= 100 {
		return strconv.Itoa(h.MaxHz - 3)
	}
	return "your screen's refresh rate"
}

func sortedKeys(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	// Shown in a sensible order rather than at random.
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func profileFor(name string) (profile, bool) {
	n := squash(name)
	for k, p := range profiles {
		if n == k || (len(k) >= 12 && strings.HasSuffix(n, k)) {
			return p, true
		}
	}
	return profile{}, false
}

/* ---- reading and changing single settings, leaving everything else alone ---- */

func isJSON(file string) bool { return strings.EqualFold(filepath.Ext(file), ".json") }

func jsonLine(key string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^(\s*"` + regexp.QuoteMeta(key) + `"\s*:\s*)("(?:[^"\\]|\\.)*"|-?[0-9.eE+-]+|true|false|null)(\s*,?\s*)$`)
}

func getSetting(src []byte, file, section, key string) (string, bool) {
	if isJSON(file) {
		m := jsonLine(key).FindSubmatch(src)
		if m == nil {
			return "", false
		}
		return string(m[2]), true
	}
	_, _, v, ok := findINI(src, section, key)
	return v, ok
}

// findINI returns where a value starts and ends within the file.
func findINI(src []byte, section, key string) (from, to int, value string, ok bool) {
	in, pos := section == "", 0
	for _, line := range bytes.SplitAfter(src, []byte("\n")) {
		text := bytes.TrimRight(line, "\r\n")
		t := bytes.TrimSpace(bytes.TrimPrefix(text, []byte("\xef\xbb\xbf")))
		if len(t) > 1 && t[0] == '[' && t[len(t)-1] == ']' {
			in = strings.EqualFold(string(t[1:len(t)-1]), section)
		} else if in && len(t) > 0 && t[0] != ';' {
			if i := bytes.IndexByte(text, '='); i > 0 && strings.EqualFold(string(bytes.TrimSpace(text[:i])), key) {
				return pos + i + 1, pos + len(text), strings.TrimSpace(string(text[i+1:])), true
			}
		}
		pos += len(line)
	}
	return 0, 0, "", false
}

func setSetting(src []byte, file, section, key, value string) ([]byte, error) {
	if isJSON(file) {
		re := jsonLine(key)
		if m := re.FindSubmatchIndex(src); m != nil {
			return append(append(append([]byte{}, src[:m[4]]...), value...), src[m[5]:]...), nil
		}
		i := bytes.IndexByte(src, '{')
		if i < 0 {
			return nil, errors.New("not a settings file")
		}
		return append(append(append([]byte{}, src[:i+1]...), "\n  \""+key+"\":"+value+","...), src[i+1:]...), nil
	}
	if from, to, _, ok := findINI(src, section, key); ok {
		return append(append(append([]byte{}, src[:from]...), value...), src[to:]...), nil
	}
	nl := "\n"
	if bytes.Contains(src, []byte("\r\n")) {
		nl = "\r\n"
	}
	pos := 0
	for _, line := range bytes.SplitAfter(src, []byte("\n")) {
		pos += len(line)
		if strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(string(line), "\xef\xbb\xbf")), "["+section+"]") {
			gap := ""
			if !bytes.HasSuffix(line, []byte("\n")) {
				gap = nl
			}
			return append(append(append([]byte{}, src[:pos]...), gap+key+"="+value+nl...), src[pos:]...), nil
		}
	}
	return nil, errors.New("section " + section + " isn't there")
}

func removeSetting(src []byte, file, section, key string) []byte {
	if isJSON(file) {
		if m := jsonLine(key).FindIndex(src); m != nil {
			end := m[1]
			if end < len(src) && src[end] == '\n' {
				end++
			}
			out := append(append([]byte{}, src[:m[0]]...), src[end:]...)
			if json.Valid(out) {
				return out
			}
		}
		return src
	}
	if from, to, _, ok := findINI(src, section, key); ok {
		start := bytes.LastIndexByte(src[:from], '\n') + 1
		for to < len(src) && src[to] != '\n' {
			to++
		}
		return append(append([]byte{}, src[:start]...), src[min(to+1, len(src)):]...)
	}
	return src
}

func same(a, b string) bool {
	a, b = strings.Trim(a, `"`), strings.Trim(b, `"`)
	x, e1 := strconv.ParseFloat(a, 64)
	y, e2 := strconv.ParseFloat(b, 64)
	if e1 == nil && e2 == nil {
		return x-y < 0.01 && y-x < 0.01
	}
	return strings.EqualFold(a, b)
}

func (p profile) words(key, v string, had bool) string {
	if !had {
		return "Default"
	}
	v = strings.Trim(v, `"`)
	if n := p.names[key][v]; n != "" {
		return n
	}
	if key == "FPS_CAP_MS" {
		if ms, err := strconv.ParseFloat(v, 64); err == nil && ms > 0 {
			return strconv.FormatFloat(1000/ms, 'f', 0, 64) + " fps"
		}
		return "None"
	}
	if n := onOff[v]; n != "" && len(v) > 1 {
		return n
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return v
}

func (a *app) plan(g *Game, goal string) plan {
	h := a.h.hardware()
	h.rate()
	prof, known := profileFor(g.Name)
	adv, hasAdvice := advice[squash(g.Name)]
	if goal != "fps" && goal != "balanced" && goal != "looks" {
		goal = "balanced"
		if prof.competitive || adv.competitive {
			goal = "fps"
		}
	}
	p := plan{Goal: goal, Hardware: h, Changes: []Change{}, Tips: []string{}, Edits: known}
	a.mu.Lock()
	p.Undo = len(a.state.Tuned[g.ID]) > 0
	a.mu.Unlock()
	switch {
	case known:
		p.Tips = prof.tips(h, goal)
		file := prof.files(a, g)
		src, err := os.ReadFile(file)
		if file == "" || err != nil || !utf8.Valid(src) || bytes.IndexByte(src, 0) >= 0 {
			p.Missing = true
			break
		}
		for _, w := range prof.wants(h, goal, g) {
			old, had := getSetting(src, file, w.section, w.key)
			if !had && w.skipNew {
				continue
			}
			if had && same(old, w.value) {
				p.Same++
				continue
			}
			p.Changes = append(p.Changes, Change{Label: w.label, From: prof.words(w.key, old, had), To: prof.words(w.key, w.value, true), file: file, section: w.section, key: w.key, value: w.value})
		}
	case hasAdvice:
		p.Tips = adv.tips(h, goal)
	default:
		p.Tips = []string{presetTip(h, goal), rayTip(h, goal), upscaleTip(h, goal), "Set the resolution to match your screen, and turn motion blur off if you prefer a clearer picture."}
	}
	return p
}

func (a *app) tune(g *Game, goal string) (int, error) {
	if a.isRunning(g.ID) {
		return 0, fmt.Errorf("Close %s first. It saves over its settings when it shuts down.", g.Name)
	}
	p := a.plan(g, goal)
	if len(p.Changes) == 0 {
		return 0, errors.New("There's nothing to change.")
	}
	file := p.Changes[0].file
	src, err := os.ReadFile(file)
	if err != nil {
		return 0, errors.New("Tandem couldn't read this game's settings.")
	}
	out := src
	var steps []undoStep
	for _, c := range p.Changes {
		old, had := getSetting(out, file, c.section, c.key)
		next, err := setSetting(out, file, c.section, c.key, c.value)
		if err != nil {
			log.Println("tune:", g.Name, c.key, err)
			continue
		}
		out = next
		steps = append(steps, undoStep{file, c.section, c.key, old, had})
	}
	if len(steps) == 0 || (isJSON(file) && !json.Valid(out)) {
		return 0, errors.New("This game's settings file isn't in the shape Tandem expects, so nothing was changed.")
	}
	// A whole copy of the first file Tandem ever touched, in case it's needed.
	keep := filepath.Join(filepath.Dir(a.stateFile), "settings-backup", strings.ReplaceAll(g.ID, ":", "-")+"-"+filepath.Base(file))
	if !exists(keep) {
		if os.MkdirAll(filepath.Dir(keep), 0o755) != nil || writeAtomic(keep, src) != nil {
			return 0, errors.New("Tandem couldn't back up your current settings, so nothing was changed.")
		}
	}
	if err := writeInPlace(file, out, src); err != nil {
		log.Println("tune:", err)
		return 0, errors.New("Tandem couldn't save the settings. The file may be read-only or in use.")
	}
	a.mu.Lock()
	// Undo always goes back to how things were before Tandem's first change.
	seen := map[string]bool{}
	for _, s := range a.state.Tuned[g.ID] {
		seen[s.Section+"\n"+s.Key] = true
	}
	for _, s := range steps {
		if !seen[s.Section+"\n"+s.Key] {
			a.state.Tuned[g.ID] = append(a.state.Tuned[g.ID], s)
		}
	}
	a.save()
	a.mu.Unlock()
	return len(steps), nil
}

func (a *app) untune(g *Game) error {
	if a.isRunning(g.ID) {
		return fmt.Errorf("Close %s first. It saves over its settings when it shuts down.", g.Name)
	}
	a.mu.Lock()
	steps := append([]undoStep{}, a.state.Tuned[g.ID]...)
	a.mu.Unlock()
	if len(steps) == 0 {
		return errors.New("There's nothing to undo for this game.")
	}
	file := steps[0].File
	src, err := os.ReadFile(file)
	if err != nil {
		return errors.New("Tandem couldn't find this game's settings any more.")
	}
	out := src
	for _, s := range steps {
		if !s.Had {
			out = removeSetting(out, file, s.Section, s.Key)
		} else if next, err := setSetting(out, file, s.Section, s.Key, s.Old); err == nil {
			out = next
		}
	}
	if isJSON(file) && !json.Valid(out) {
		return errors.New("This game's settings file has changed shape, so Tandem left it alone.")
	}
	if err := writeInPlace(file, out, src); err != nil {
		return errors.New("Tandem couldn't save the settings. The file may be read-only or in use.")
	}
	a.mu.Lock()
	delete(a.state.Tuned, g.ID)
	a.save()
	a.mu.Unlock()
	return nil
}

// writeInPlace keeps the file itself, so permissions and cloud sync carry on.
func writeInPlace(file string, b, old []byte) error {
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err != nil {
		_ = f.Truncate(0) // a full disk, most likely: put it back as it was
		_, _ = f.WriteAt(old, 0)
	}
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

func (a *app) isRunning(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running[id]
}

func (a *app) tuneRoutes(m *http.ServeMux, read func(*http.Request, any) error, reply func(http.ResponseWriter, any), result func(http.ResponseWriter, error)) {
	game := func(id string) *Game {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.games[id]
	}
	m.HandleFunc("GET /api/tune", func(w http.ResponseWriter, r *http.Request) {
		g := game(r.URL.Query().Get("id"))
		if g == nil {
			http.NotFound(w, r)
			return
		}
		reply(w, a.plan(g, r.URL.Query().Get("goal")))
	})
	m.HandleFunc("POST /api/tune", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID, Goal string
			Undo     bool
		}
		if err := read(r, &q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		g := game(q.ID)
		if g == nil {
			result(w, errors.New("That game isn't in your library any more."))
			return
		}
		if q.Undo {
			result(w, a.untune(g))
			return
		}
		n, err := a.tune(g, q.Goal)
		if err != nil {
			result(w, err)
			return
		}
		reply(w, map[string]int{"changed": n})
	})
	m.HandleFunc("POST /api/display", func(w http.ResponseWriter, r *http.Request) {
		if a.h.open("ms-settings:display-advanced") != nil {
			result(w, errors.New("Couldn't open Windows Settings."))
			return
		}
		result(w, nil)
	})
}
