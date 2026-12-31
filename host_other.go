//go:build !windows

package main

import (
	"fmt"
	"os"
	"strings"
)

// Development stand-in so the interface can be exercised away from Windows.
type devHost struct{}

func newHost() host               { return devHost{} }
func dataDir() string             { return os.Getenv("TANDEM_DATA") }
func (devHost) steamRoot() string { return os.Getenv("TANDEM_STEAM") }
func (devHost) epicData() string  { return os.Getenv("TANDEM_EPIC") }
func (devHost) open(t string) error {
	fmt.Println("open", t)
	return nil
}
func (devHost) epicUninstall(name, dir string) bool {
	fmt.Println("epicUninstall", name)
	return os.Getenv("TANDEM_EPICREG") != ""
}
func (devHost) start(p, args string) error {
	fmt.Println("start", p, args)
	return nil
}
func (devHost) pick(kind string) (string, error) {
	b, _ := os.ReadFile(os.Getenv("TANDEM_DATA") + "/pick-" + kind)
	return strings.TrimSpace(string(b)), nil
}
func (devHost) processes() []string {
	b, _ := os.ReadFile(os.Getenv("TANDEM_PROCS"))
	return strings.Fields(string(b))
}
func (devHost) minimize()                       { fmt.Println("minimize") }
func (devHost) restore()                        { fmt.Println("restore") }
func (devHost) fullscreen(b bool)               { fmt.Println("fullscreen", b) }
func (devHost) seal(s string) (string, error)   { return "x" + s, nil }
func (devHost) unseal(s string) (string, error) { return s[1:], nil }
func (devHost) docsDir() string                 { return os.Getenv("TANDEM_DOCS") }
func (devHost) localDir() string                { return os.Getenv("TANDEM_LOCAL") }
func (devHost) hardware() Hardware {
	return Hardware{GPU: "AMD Radeon RX 9070 XT", VRAM: 16, CPU: "AMD Ryzen 7 7800X3D 8-Core Processor", RAM: 32, Width: 2560, Height: 1440, Hz: 320, MaxHz: 320}
}
func (devHost) stores() storePaths {
	p := storePaths{riot: os.Getenv("TANDEM_RIOT")}
	if x := os.Getenv("TANDEM_XBOX"); x != "" {
		p.xbox = []string{x}
		p.ubi = []ubiGame{{"5595", "Trackmania", x + "/../ubi/Trackmania"}, {"635", "Rainbow Six", os.Getenv("TANDEM_STEAM") + "/steamapps/common/Tom Clancy's Rainbow Six Siege"}, {"1", "Gone", "/nope"}}
	}
	return p
}
func (devHost) findProgram(string) string { return os.Getenv("TANDEM_AMERICAS") }
func (devHost) restart() error            { fmt.Println("restart"); return nil }
func (devHost) quit()                     { os.Exit(0) }

func run() {
	a := newApp(newHost(), dataDir())
	a.scan()
	u, err := a.serve()
	if err != nil {
		panic(err)
	}
	fmt.Println(u)
	a.watch()
}

func init() {
	if u := os.Getenv("TANDEM_MODS"); u != "" { // a local stand-in for the mod sites
		steamSearchAPI, steamItemsAPI = u+"/st/search", u+"/st/items"
		bananaAPI, thunderAPI, nexusAPI = u+"/gb", u+"/ts", u+"/nx"
	}
}
