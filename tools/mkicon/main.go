// mkicon regenerates the app's icon PNGs from their SVGs, as macOS's Quick
// Look (qlmanage) and sips render them, then clears the corners outside the
// rounded tile to transparent so no white margin shows in the Dock.
//
//	go run ./tools/mkicon
//
// It handles both:
//   - resources/icon.svg         -> resources/icon.png        (the app / Dock)
//
// The rounded rectangle's radius, in the 1024 space, is cornerRadius.
package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
)

// cornerRadius is the rounded-corner radius the icons are drawn with, in the
// 1024-pixel space, matched to the SVGs' rect rx (0.225 of the tile).
const cornerRadius = "230"

func main() {
	render("resources/icon.svg", "resources/icon.png")
	// The chatBox plugin's icon is its folder's plugins/chatBox/plugin.png,
	// kept as shipped; it has no vector source here, so it is not regenerated.
}

// render rasterizes one SVG to its PNG and clears the corners' white to
// transparent.
func render(svg, out string) {
	if _, err := os.Stat(svg); err != nil {
		log.Fatalf("missing %s: run this from the repository root", svg)
	}
	tmp, err := os.MkdirTemp("", "mkicon")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(tmp)

	if b, err := exec.Command("qlmanage", "-t", "-s", "1024", "-o", tmp, svg).CombinedOutput(); err != nil {
		log.Fatalf("qlmanage %s: %v\n%s", svg, err, b)
	}
	src := filepath.Join(tmp, filepath.Base(svg)+".png")
	if _, err := os.Stat(src); err != nil {
		log.Fatalf("qlmanage wrote no PNG for %s: %v", svg, err)
	}
	if b, err := exec.Command("sips", "-s", "format", "png", "-z", "1024", "1024", src, "--out", out).CombinedOutput(); err != nil {
		log.Fatalf("sips: %v\n%s", err, b)
	}
	// Clear the corners outside the rounded tile to transparent.
	if b, err := exec.Command("go", "run", "./tools/transparency", out, cornerRadius).CombinedOutput(); err != nil {
		log.Fatalf("transparency: %v\n%s", err, b)
	}
	// macOS lays a Dock icon out on a grid where the artwork fills about 80%
	// of the square, with transparent margin around it. A full-bleed icon then
	// looks larger than its neighbours, so inset the tile into that area.
	if b, err := exec.Command("go", "run", "./tools/iconinset", out, "824", "1024").CombinedOutput(); err != nil {
		log.Fatalf("iconinset: %v\n%s", err, b)
	}
	log.Printf("wrote %s", out)
}
