package main

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	procShowWindow      = user32.NewProc("ShowWindow")
	procSetForeground   = user32.NewProc("SetForegroundWindow")
	procFindWindow      = user32.NewProc("FindWindowW")
	procGetWindowLong   = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLong   = user32.NewProc("SetWindowLongPtrW")
	procSetWindowPos    = user32.NewProc("SetWindowPos")
	procGetPlacement    = user32.NewProc("GetWindowPlacement")
	procSetPlacement    = user32.NewProc("SetWindowPlacement")
	procMonitorFrom     = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfo  = user32.NewProc("GetMonitorInfoW")
	procIsIconic        = user32.NewProc("IsIconic")
	procAllowForeground = user32.NewProc("AllowSetForegroundWindow")
)

const (
	windowTitle = "Tandem"
	swMinimize  = 6
	swRestore   = 9
	overlapped  = 0x00CF0000
)

type rect struct{ left, top, right, bottom int32 }
type monitorInfo struct {
	size          uint32
	monitor, work rect
	flags         uint32
}
type placement struct {
	length, flags, showCmd uint32
	min, max               [2]int32
	normal                 rect
}

type winHost struct {
	mu     sync.Mutex
	view   webview2.WebView
	hwnd   uintptr
	full   bool
	before placement
}

func newHost() host { return &winHost{} }

func dataDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "Tandem") }

func regString(root registry.Key, path, name string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	s, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return s
}

func (h *winHost) steamRoot() string {
	for _, p := range []string{
		regString(registry.CURRENT_USER, `Software\Valve\Steam`, "SteamPath"),
		regString(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Steam"),
	} {
		if p == "" {
			continue
		}
		p = filepath.Clean(filepath.FromSlash(p))
		if _, err := os.Stat(filepath.Join(p, "steamapps")); err == nil {
			return p
		}
	}
	return ""
}

func (h *winHost) epicData() string {
	for _, p := range []string{
		filepath.Join(os.Getenv("ProgramData"), "Epic", "EpicGamesLauncher", "Data"),
		regString(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Epic Games\EpicGamesLauncher`, "AppDataPath"),
	} {
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func (h *winHost) open(target string) error { return h.run(target, "", "") }

func (h *winHost) start(program, args string) error {
	return h.run(program, args, filepath.Dir(program))
}

type openFileName struct {
	size            uint32
	owner, instance uintptr
	filter          *uint16
	customFilter    *uint16
	maxCustom       uint32
	filterIndex     uint32
	file            *uint16
	maxFile         uint32
	fileTitle       *uint16
	maxFileTitle    uint32
	initialDir      *uint16
	title           *uint16
	flags           uint32
	fileOffset      uint16
	fileExtension   uint16
	defExt          *uint16
	custData        uintptr
	hook            uintptr
	template        *uint16
	reservedPtr     uintptr
	reserved, extra uint32
}

func (h *winHost) pick(kind string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED) == nil {
		defer windows.CoUninitialize()
	}
	title, filter := "Choose a program", "Programs\x00*.exe;*.bat;*.cmd\x00\x00"
	switch kind {
	case "picture":
		title, filter = "Choose a picture", "Pictures\x00*.jpg;*.jpeg;*.png;*.webp;*.gif;*.bmp\x00\x00"
	case "music":
		title, filter = "Choose a sound file", "Sound files\x00*.mp3;*.m4a;*.aac;*.ogg;*.opus;*.flac;*.wav\x00\x00"
	case "file":
		title, filter = "Choose a game file", "All files\x00*.*\x00\x00"
	}
	f := utf16.Encode([]rune(filter))
	t, _ := windows.UTF16PtrFromString(title)
	buf := make([]uint16, 4096)
	const explorer, mustExist, pathExist, noChangeDir, hideReadOnly = 0x80000, 0x1000, 0x800, 0x8, 0x4
	o := openFileName{owner: h.hwnd, filter: &f[0], file: &buf[0], maxFile: uint32(len(buf)), title: t, flags: explorer | mustExist | pathExist | noChangeDir | hideReadOnly}
	o.size = uint32(unsafe.Sizeof(o))
	dlg := windows.NewLazySystemDLL("comdlg32.dll")
	if r, _, _ := dlg.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&o))); r == 0 {
		if code, _, _ := dlg.NewProc("CommDlgExtendedError").Call(); code != 0 {
			return "", fmt.Errorf("file window error %#x", code)
		}
		return "", nil
	}
	return windows.UTF16ToString(buf), nil
}

func (h *winHost) run(target, args, dir string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED) == nil {
		defer windows.CoUninitialize()
	}
	// Let an already running Steam or Epic bring its window in front of Tandem.
	procAllowForeground.Call(^uintptr(0))
	verb, _ := windows.UTF16PtrFromString("open")
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	var a *uint16
	if args != "" {
		if a, err = windows.UTF16PtrFromString(args); err != nil {
			return err
		}
	}
	var d *uint16
	if dir != "" {
		if d, err = windows.UTF16PtrFromString(dir); err != nil {
			return err
		}
	}
	return windows.ShellExecute(0, verb, t, a, d, windows.SW_SHOWNORMAL)
}

// epicUninstall starts the entry Epic adds to Windows' installed apps list.
// Only commands that belong to Epic's own launcher are ever run.
func (h *winHost) epicUninstall(name, dir string) bool {
	file, args := epicUninstaller(name, dir)
	if file == "" {
		return false
	}
	if err := h.run(file, args, ""); err != nil {
		log.Println("epic uninstall entry:", err)
		return false
	}
	return true
}

func epicUninstaller(name, dir string) (file, args string) {
	const list = `Software\Microsoft\Windows\CurrentVersion\Uninstall`
	for _, src := range []struct {
		root registry.Key
		view uint32
	}{{registry.CURRENT_USER, 0}, {registry.LOCAL_MACHINE, registry.WOW64_64KEY}, {registry.LOCAL_MACHINE, registry.WOW64_32KEY}} {
		k, err := registry.OpenKey(src.root, list, registry.READ|src.view)
		if err != nil {
			continue
		}
		subs, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, sub := range subs {
			e, err := registry.OpenKey(src.root, list+`\`+sub, registry.QUERY_VALUE|src.view)
			if err != nil {
				continue
			}
			title, _, _ := e.GetStringValue("DisplayName")
			at, _, _ := e.GetStringValue("InstallLocation")
			cmd, _, _ := e.GetStringValue("UninstallString")
			e.Close()
			if !samePath(at, dir) && !(at == "" && strings.EqualFold(title, name)) {
				continue
			}
			argv, err := windows.DecomposeCommandLine(cmd)
			if err != nil || len(argv) == 0 {
				continue
			}
			if len(argv) == 1 && strings.HasPrefix(strings.ToLower(argv[0]), "com.epicgames.launcher://") {
				return argv[0], ""
			}
			if exe := strings.ToLower(filepath.Base(argv[0])); len(argv) > 1 && strings.HasPrefix(exe, "epicgames") && strings.HasSuffix(exe, ".exe") {
				return argv[0], windows.ComposeCommandLine(argv[1:])
			}
		}
	}
	return "", ""
}

func (h *winHost) processes() []string {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var out []string
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	buf := make([]uint16, 2048)
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID)
		if err != nil {
			continue
		}
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(p, 0, &buf[0], &n) == nil {
			out = append(out, windows.UTF16ToString(buf[:n]))
		}
		_ = windows.CloseHandle(p)
	}
	return out
}

func (h *winHost) minimize() { procShowWindow.Call(h.hwnd, swMinimize) }

func (h *winHost) restore() {
	if r, _, _ := procIsIconic.Call(h.hwnd); r != 0 {
		procShowWindow.Call(h.hwnd, swRestore)
	}
	procSetForeground.Call(h.hwnd)
}

func (h *winHost) restart() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return h.run(exe, "-updated", filepath.Dir(exe))
}

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func takeBlob(d windows.DataBlob) []byte {
	b := append([]byte(nil), unsafe.Slice(d.Data, d.Size)...)
	_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(d.Data)))
	return b
}

func (h *winHost) seal(secret string) (string, error) {
	var out windows.DataBlob
	if err := windows.CryptProtectData(blob([]byte(secret)), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(takeBlob(out)), nil
}

func (h *winHost) unseal(sealed string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return "", err
	}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(blob(b), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", err
	}
	return string(takeBlob(out)), nil
}

func (h *winHost) docsDir() string {
	// Asks Windows, because Documents is often moved into OneDrive.
	if p, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0); err == nil {
		return p
	}
	return filepath.Join(os.Getenv("USERPROFILE"), "Documents")
}

func (h *winHost) localDir() string { return os.Getenv("LOCALAPPDATA") }

type devMode struct {
	name                                          [32]uint16
	specVersion, driverVersion, size, driverExtra uint16
	fields                                        uint32
	pos                                           [2]int32
	orientation, fixedOutput                      uint32
	color, duplex, yRes, ttOption, collate        int16
	formName                                      [32]uint16
	logPixels                                     uint16
	bits, width, height, flags, hz                uint32
	rest                                          [8]uint32
}

func (h *winHost) hardware() Hardware {
	var hw Hardware
	const class = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, class, registry.READ); err == nil {
		subs, _ := k.ReadSubKeyNames(-1)
		k.Close()
		var most uint64
		for _, s := range subs {
			e, err := registry.OpenKey(registry.LOCAL_MACHINE, class+`\`+s, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			name, _, _ := e.GetStringValue("DriverDesc")
			mem, _, err := e.GetIntegerValue("HardwareInformation.qwMemorySize")
			if err != nil { // some drivers store it as raw bytes
				if b, _, err := e.GetBinaryValue("HardwareInformation.qwMemorySize"); err == nil && len(b) >= 8 {
					mem = binary.LittleEndian.Uint64(b)
				}
			}
			e.Close()
			if name != "" && !strings.Contains(name, "Basic") && (hw.GPU == "" || mem > most) {
				hw.GPU, most = name, mem
			}
		}
		hw.VRAM = int((most + 1<<29) >> 30)
	}
	hw.CPU = strings.TrimSpace(regString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "ProcessorNameString"))
	mem := struct {
		size, load uint32
		total      uint64
		rest       [6]uint64
	}{size: 64}
	if r, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&mem))); r != 0 {
		hw.RAM = int((mem.total + 1<<30) >> 30)
	}
	enum := user32.NewProc("EnumDisplaySettingsW")
	var d devMode
	d.size = uint16(unsafe.Sizeof(d))
	if r, _, _ := enum.Call(0, uintptr(uint32(0xffffffff)), uintptr(unsafe.Pointer(&d))); r != 0 { // -1: the mode in use
		hw.Width, hw.Height, hw.Hz, hw.MaxHz = int(d.width), int(d.height), int(d.hz), int(d.hz)
	}
	for i := uintptr(0); i < 5000; i++ {
		var m devMode
		m.size = uint16(unsafe.Sizeof(m))
		if r, _, _ := enum.Call(0, i, uintptr(unsafe.Pointer(&m))); r == 0 {
			break
		}
		if int(m.width) == hw.Width && int(m.height) == hw.Height && int(m.hz) > hw.MaxHz {
			hw.MaxHz = int(m.hz)
		}
	}
	return hw
}

func (h *winHost) stores() storePaths {
	p := storePaths{riot: filepath.Join(os.Getenv("ProgramData"), "Riot Games")}
	if mask, err := windows.GetLogicalDrives(); err == nil {
		for i := 0; i < 26; i++ {
			if mask&(1<<i) == 0 {
				continue
			}
			drive := string(rune('A'+i)) + `:\`
			d, _ := windows.UTF16PtrFromString(drive)
			if windows.GetDriveType(d) != windows.DRIVE_FIXED {
				continue
			}
			dir := filepath.Join(drive, "XboxGames")
			// The Xbox app notes a different folder in .GamingRoot: "RGBX", a count, then the name.
			if b, err := os.ReadFile(filepath.Join(drive, ".GamingRoot")); err == nil && len(b) > 10 && string(b[:4]) == "RGBX" {
				var u []uint16
				for j := 8; j+1 < len(b); j += 2 {
					c := uint16(b[j]) | uint16(b[j+1])<<8
					if c == 0 {
						break
					}
					u = append(u, c)
				}
				if rel := windows.UTF16ToString(u); rel != "" && !strings.Contains(rel, "..") {
					dir = filepath.Join(drive, rel)
				}
			}
			if isDir(dir) {
				p.xbox = append(p.xbox, dir)
			}
		}
	}
	const installs = `SOFTWARE\WOW6432Node\Ubisoft\Launcher\Installs`
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, installs, registry.READ); err == nil {
		ids, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, id := range ids {
			p.ubi = append(p.ubi, ubiGame{id: id,
				name: regString(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\Uplay Install `+id, "DisplayName"),
				dir:  filepath.FromSlash(regString(registry.LOCAL_MACHINE, installs+`\`+id, "InstallDir"))})
		}
	}
	return p
}

// findProgram looks through the lists Windows keeps of programs that have run.
func (h *winHost) findProgram(exe string) string {
	best, when := "", time.Time{}
	for _, list := range []string{
		`Software\Classes\Local Settings\Software\Microsoft\Windows\Shell\MuiCache`,
		`Software\Microsoft\Windows NT\CurrentVersion\AppCompatFlags\Compatibility Assistant\Store`,
	} {
		k, err := registry.OpenKey(registry.CURRENT_USER, list, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		names, _ := k.ReadValueNames(-1)
		k.Close()
		for _, n := range names {
			i := strings.Index(strings.ToLower(n), `\`+strings.ToLower(exe))
			if i < 0 {
				continue
			}
			p := n[:i+1+len(exe)]
			if st, err := os.Stat(p); err == nil && !st.IsDir() && (best == "" || st.ModTime().After(when)) {
				best, when = p, st.ModTime()
			}
		}
	}
	return best
}

// noteVersion keeps the version in Windows' installed apps list right after a
// self-update. It does nothing for a copy that wasn't put there by Setup.
func noteVersion() {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall\Tandem`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	at, _, _ := k.GetStringValue("InstallLocation")
	if exe, err := os.Executable(); err == nil && samePath(at, filepath.Dir(exe)) {
		_ = k.SetStringValue("DisplayVersion", appVersion)
	}
}

func (h *winHost) quit() { h.view.Dispatch(func() { h.view.Terminate() }) }

func (h *winHost) fullscreen(on bool) { h.view.Dispatch(func() { h.setFullscreen(on) }) }

// setFullscreen runs on the window's own thread.
func (h *winHost) setFullscreen(on bool) {
	if h.full == on {
		return
	}
	const gwlStyle = ^uintptr(15) // -16
	const nomove, nosize, nozorder, frame, noowner = 2, 1, 4, 0x20, 0x200
	style, _, _ := procGetWindowLong.Call(h.hwnd, gwlStyle)
	if on {
		h.before.length = uint32(unsafe.Sizeof(h.before))
		procGetPlacement.Call(h.hwnd, uintptr(unsafe.Pointer(&h.before)))
		mon, _, _ := procMonitorFrom.Call(h.hwnd, 2)
		mi := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
		if r, _, _ := procGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); r == 0 {
			return
		}
		procSetWindowLong.Call(h.hwnd, gwlStyle, style&^overlapped)
		m := mi.monitor
		procSetWindowPos.Call(h.hwnd, 0, uintptr(m.left), uintptr(m.top), uintptr(m.right-m.left), uintptr(m.bottom-m.top), noowner|frame)
	} else {
		procSetWindowLong.Call(h.hwnd, gwlStyle, style|overlapped)
		procSetPlacement.Call(h.hwnd, uintptr(unsafe.Pointer(&h.before)))
		procSetWindowPos.Call(h.hwnd, 0, 0, 0, 0, 0, nomove|nosize|nozorder|noowner|frame)
	}
	h.full = on
}

func fail(text string) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(windowTitle)
	_, _ = windows.MessageBox(0, t, c, windows.MB_OK|windows.MB_ICONERROR)
	os.Exit(1)
}

func run() {
	runtime.LockOSThread()
	name, _ := windows.UTF16PtrFromString("Local\\TandemGameLauncher")
	lock, err := windows.CreateMutex(nil, false, name)
	for i := 0; afterUpdate && err == windows.ERROR_ALREADY_EXISTS && i < 60; i++ {
		_ = windows.CloseHandle(lock)
		time.Sleep(250 * time.Millisecond)
		lock, err = windows.CreateMutex(nil, false, name)
	}
	if exe, e := os.Executable(); e == nil {
		_ = os.Remove(exe + ".old")
	}
	if err == windows.ERROR_ALREADY_EXISTS {
		class, _ := windows.UTF16PtrFromString("webview")
		title, _ := windows.UTF16PtrFromString(windowTitle)
		if w, _, _ := procFindWindow.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title))); w != 0 {
			(&winHost{hwnd: w}).restore()
		}
		return
	}

	dir := dataDir()
	_ = os.MkdirAll(dir, 0o755)
	if f, err := os.Create(filepath.Join(dir, "tandem.log")); err == nil {
		log.SetOutput(f)
	}

	noteVersion()
	h := &winHost{}
	a := newApp(h, dir)
	a.scan()
	url, err := a.serve()
	if err != nil {
		fail("Tandem couldn't start its local page: " + err.Error())
	}
	// Lets the background music begin with the opening scene, before the first click.
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--autoplay-policy=no-user-gesture-required")
	h.view = webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(dir, "webview"),
		WindowOptions: webview2.WindowOptions{
			Title: windowTitle, Width: 1360, Height: 800, IconId: 1, Center: true,
		},
	})
	if h.view == nil {
		fail("Tandem needs Microsoft Edge WebView2, which comes with Windows 11.\n\nInstall the Evergreen Runtime from Microsoft's WebView2 page, then open Tandem again.")
	}
	h.hwnd = uintptr(h.view.Window())
	h.view.SetSize(960, 600, webview2.HintMin)
	if a.state.Settings.Fullscreen {
		h.setFullscreen(true)
	}
	h.view.Navigate(url)
	go a.watch()
	h.view.Run()
}
