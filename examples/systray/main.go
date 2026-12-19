// Run with go run ./examples/systray on a desktop with a system tray.
package main

import (
	_ "embed"
	"log"

	"github.com/onix-engine/onix/systray"
	"github.com/onix-engine/onix/window/codec/svg"
)

//go:embed resources/active.svg
var activeSVG []byte

//go:embed resources/muted.svg
var mutedSVG []byte

type iconSize struct{}

func (iconSize) SVGIconSize() (int, int) { return 32, 32 }

func main() {
	tray := systray.Tray{Title: "Onix"}
	if err := tray.SetIconData[svg.Decoder[iconSize]](activeSVG); err != nil {
		log.Fatal(err)
	}
	// Decode both states once so the menu action only switches images.
	active := tray.Icon
	muted, err := (svg.Decoder[iconSize]{}).DecodeIcon(mutedSVG)
	if err != nil {
		log.Fatal(err)
	}
	options := []systray.Item{{Label: "Mute"}, {Label: "Volume"}}
	options[1].Action = func() { log.Print("Volume selected") }
	options[0].Action = func() {
		next := muted
		if options[0].Checked {
			next = active
		}
		if err := tray.SetIcon(next); err != nil {
			log.Print(err)
			return
		}
		options[0].Checked = !options[0].Checked
		options[1].Disabled = options[0].Checked
		if err := tray.SetMenu(tray.Menu); err != nil {
			log.Print(err)
		}
	}
	tray.Menu = []systray.Item{
		{Label: "Options", Submenu: options},
		{Separator: true},
		{Label: "Quit", Action: tray.Quit},
	}
	if err := tray.Run(); err != nil {
		log.Fatal(err)
	}
}
