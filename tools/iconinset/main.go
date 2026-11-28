// iconinset shrinks a square icon PNG to a content size and centers it on a
// larger transparent canvas, so a full-bleed icon matches macOS's Dock grid
// (the artwork fills ~80% of the square, with transparent margin around it).
//
//	go run ./tools/iconinset resources/icon.png 824 1024
package main

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"strconv"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: iconinset <png> <content> <canvas>")
		os.Exit(2)
	}
	path := os.Args[1]
	content, _ := strconv.Atoi(os.Args[2])
	canvas, _ := strconv.Atoi(os.Args[3])

	f, err := os.Open(path)
	check(err)
	src, err := png.Decode(f)
	check(err)
	f.Close()

	sb := src.Bounds()
	// Nearest-neighbour scale to content×content (crisp for large art; the
	// source is already 1024, only shrinking a little).
	dst := image.NewNRGBA(image.Rect(0, 0, canvas, canvas))
	off := (canvas - content) / 2
	for y := 0; y < content; y++ {
		sy := sb.Min.Y + y*sb.Dy()/content
		for x := 0; x < content; x++ {
			sx := sb.Min.X + x*sb.Dx()/content
			dst.Set(x+off, y+off, src.At(sx, sy))
		}
	}
	// Ensure it is NRGBA with premultiplied-safe transparent margin.
	out, err := os.Create(path)
	check(err)
	defer out.Close()
	check(png.Encode(out, dst))
	_ = draw.Src
	fmt.Printf("inset %s: %d->%d on %d\n", path, content, content, canvas)
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
