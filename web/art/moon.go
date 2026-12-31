//go:build ignore

// Draws web/static/moon.jpg, the side of the moon that faces Earth, from NASA's map of it:
//
//	go run moon.go lroc_color_2k.jpg ../static/moon.jpg
package main

import (
	"image"
	"image/color"
	"image/jpeg"
	"log"
	"math"
	"os"
)

func main() {
	f, err := os.Open(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	src, err := jpeg.Decode(f)
	if err != nil {
		log.Fatal(err)
	}
	const size, fine = 560, 3
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	at := func(x, y int) [3]float64 {
		r, g, b, _ := src.At(((x%w)+w)%w, min(max(y, 0), h-1)).RGBA()
		return [3]float64{float64(r) / 65535, float64(g) / 65535, float64(b) / 65535}
	}
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	for py := range size {
		for px := range size {
			var sum [3]float64
			for i := range fine * fine {
				x := (float64(px)+(float64(i%fine)+.5)/fine)/size*2 - 1
				y := 1 - (float64(py)+(float64(i/fine)+.5)/fine)/size*2
				if r := math.Hypot(x, y); r > .999 { // the edge goes on past the disc, so it can be cut anywhere
					x, y = x/r*.999, y/r*.999
				}
				z := math.Sqrt(1 - x*x - y*y)
				u, v := (math.Atan2(x, z)/(2*math.Pi)+.5)*float64(w)-.5, (.5-math.Asin(y)/math.Pi)*float64(h)-.5
				x0, y0 := math.Floor(u), math.Floor(v)
				a, b, c, d := at(int(x0), int(y0)), at(int(x0)+1, int(y0)), at(int(x0), int(y0)+1), at(int(x0)+1, int(y0)+1)
				for k := range 3 {
					t := (a[k]*(1-u+x0)+b[k]*(u-x0))*(1-v+y0) + (c[k]*(1-u+x0)+d[k]*(u-x0))*(v-y0)
					sum[k] += (.5 + (t*.6+(a[1]+b[1]+c[1]+d[1])*.1-.5)*1.3 - .03) * (.62 + .38*math.Pow(z, .45)) / (fine * fine)
				}
			}
			to := func(v float64) uint8 { return uint8(math.Round(255 * min(max(v, 0), 1))) }
			out.Set(px, py, color.RGBA{to(sum[0]), to(sum[1] * .985), to(sum[2] * .94), 255})
		}
	}
	o, err := os.Create(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	if err := jpeg.Encode(o, out, &jpeg.Options{Quality: 82}); err != nil {
		log.Fatal(err)
	}
	if err := o.Close(); err != nil {
		log.Fatal(err)
	}
}
