// transparency clears the area outside a full-bleed rounded rectangle to
// transparent, so a macOS icon has no white margin at its rounded corners.
// It reads a square PNG whose tile fills the canvas with rounded radius r,
// and writes it back with the corners' white set to alpha 0 — the white glyph
// inside the tile is untouched because it lies within the rounded rect.
//
//	go run ./tools/transparency <file.png> <radius>
package main

import (
	"image"
	"image/png"
	"log"
	"math"
	"os"
	"strconv"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: transparency <file.png> <radius>")
	}
	path := os.Args[1]
	radius, err := strconv.ParseFloat(os.Args[2], 64)
	if err != nil {
		log.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		log.Fatal(err)
	}
	b := img.Bounds()
	w, h := b.Max.X, b.Max.Y
	src := image.NewNRGBA(b)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			src.Set(x, y, img.At(x, y))
		}
	}
	cx, cy := float64(w)/2, float64(h)/2
	hx, hy := float64(w)/2, float64(h)/2 // half extents; tile fills the canvas
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			dx := math.Abs(px-cx) - (hx - radius)
			dy := math.Abs(py-cy) - (hy - radius)
			var d float64
			if dx > 0 && dy > 0 {
				d = math.Hypot(dx, dy) - radius
			} else if dx > dy {
				d = dx - radius
			} else {
				d = dy - radius
			}
			if d > 0 {
				c := src.NRGBAAt(x, y)
				c.A = 0
				src.SetNRGBA(x, y, c)
			} else if d > -1 {
				c := src.NRGBAAt(x, y)
				c.A = uint8(float64(c.A) * (1 + d))
				src.SetNRGBA(x, y, c)
			}
		}
	}
	out, err := os.Create(path)
	if err != nil {
		log.Fatal(err)
	}
	defer out.Close()
	if err := png.Encode(out, src); err != nil {
		log.Fatal(err)
	}
	log.Printf("cleared corners of %s (radius %v)", path, radius)
}
