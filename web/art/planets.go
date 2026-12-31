//go:build ignore

// Draws web/static/planets from the maps at https://www.solarsystemscope.com/textures/ (CC BY 4.0). Needs cwebp.
//
//	go run web/art/planets.go <folder with mercury.jpg, venus_atmosphere.jpg, ... and ring.png> web/static/planets
package main

import (
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
)

const size = 480

func load(p string) image.Image {
	f, err := os.Open(p)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	m, _, err := image.Decode(f)
	if err != nil {
		panic(err)
	}
	return m
}

type rgba [4]float64

func at(m image.Image, x, y int) rgba {
	b := m.Bounds()
	x = (x%b.Dx() + b.Dx()) % b.Dx()
	y = max(0, min(b.Dy()-1, y))
	c := color.NRGBAModel.Convert(m.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
	return rgba{float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255, float64(c.A) / 255}
}

// sample reads a map at u and v from 0 to 1, blending the four nearest pixels.
func sample(m image.Image, u, v float64) (o rgba) {
	b := m.Bounds()
	x, y := u*float64(b.Dx())-.5, v*float64(b.Dy())-.5
	i, j := int(math.Floor(x)), int(math.Floor(y))
	fx, fy := x-math.Floor(x), y-math.Floor(y)
	p, q, r, s := at(m, i, j), at(m, i+1, j), at(m, i, j+1), at(m, i+1, j+1)
	for k := range o {
		o[k] = (p[k]*(1-fx)+q[k]*fx)*(1-fy) + (r[k]*(1-fx)+s[k]*fx)*fy
	}
	return
}

type planet struct {
	name, file      string
	spin, lean, tip float64 // degrees: which side is shown, how far it leans, and how far its north is tipped to us
	gain, color     float64
	ring            bool
}

func main() {
	from, to := os.Args[1], os.Args[2]
	ring := load(filepath.Join(from, "ring.png"))
	for _, p := range []planet{
		{"mercury", "mercury", 40, 0, 5, 1.25, 1, false},
		{"venus", "venus_atmosphere", 60, 8, 0, 1.08, 1.05, false},
		{"earth", "earth_daymap", 285, 20, 14, 1.25, 1.1, false},
		{"mars", "mars", 290, 18, 8, 1.15, 1.15, false},
		{"jupiter", "jupiter", 215, 4, 3, 1.12, 1.2, false},
		{"saturn", "saturn", 30, 16, 20, 1.12, 1.15, true},
		{"uranus", "uranus", 0, 75, 10, 1.05, 1.15, false},
		{"neptune", "neptune", 40, 24, 10, 1.15, 1.15, false},
	} {
		m := load(filepath.Join(from, p.file+".jpg"))
		wide, r := size, float64(size)/2-1
		if p.ring {
			wide, r = 960, 205
		}
		img := image.NewNRGBA(image.Rect(0, 0, wide, size))
		rad := math.Pi / 180
		sl, cl := math.Sincos(p.lean * rad)
		st, ct := math.Sincos(p.tip * rad)
		for py := range size {
			for px := range wide {
				var sum rgba
				const n = 3
				for k := range n * n {
					x := (float64(px) + (float64(k%n)+.5)/n - float64(wide)/2) / r
					y := -(float64(py) + (float64(k/n)+.5)/n - size/2) / r
					c := pixel(m, ring, p, x, y, sl, cl, st, ct)
					for i := range 3 {
						sum[i] += c[i] * c[3] / (n * n)
					}
					sum[3] += c[3] / (n * n)
				}
				if sum[3] == 0 {
					continue
				}
				b := func(v float64) uint8 { return uint8(math.Round(255 * math.Max(0, math.Min(1, v)))) }
				img.SetNRGBA(px, py, color.NRGBA{b(sum[0] / sum[3]), b(sum[1] / sum[3]), b(sum[2] / sum[3]), b(sum[3])})
			}
		}
		tmp := filepath.Join(os.TempDir(), "shaker-"+p.name+".png")
		f, err := os.Create(tmp)
		if err != nil {
			panic(err)
		}
		png.Encode(f, img)
		f.Close()
		if out, err := exec.Command("cwebp", "-quiet", "-q", "82", "-alpha_q", "90", "-m", "6", tmp, "-o", filepath.Join(to, p.name+".webp")).CombinedOutput(); err != nil {
			panic(string(out))
		}
		os.Remove(tmp)
	}
}

// pixel is the color at x and y, counted in the planet's radius from its middle. The light is almost straight on:
// the page draws the night side, so it can face away from the sun.
func pixel(m, ring image.Image, p planet, x, y, sl, cl, st, ct float64) rgba {
	rx, ry := x*cl+y*sl, -x*sl+y*cl // upright
	var ball, hoop rgba
	front := false
	if d := rx*rx + ry*ry; d <= 1 {
		z := math.Sqrt(1 - d)
		// the planet's own axes: north is up the page, tipped to us
		Y, Z := ry*ct+z*st, -ry*st+z*ct
		u := math.Atan2(rx, Z)/(2*math.Pi) + p.spin/360 + 1
		ball = sample(m, u-math.Floor(u), .5-math.Asin(max(-1, min(1, Y)))/math.Pi)
		grey := (ball[0] + ball[1] + ball[2]) / 3
		light := p.gain * (.42 + .58*math.Pow(z, .55))
		for i := range 3 {
			ball[i] = (grey + (ball[i]-grey)*p.color) * light
		}
		ball[3] = 1
	}
	if p.ring {
		// where the line of sight meets the plane of the rings
		h := ry / st
		R := math.Hypot(rx, h)
		front = ry < 0
		if in, out := 1.24, 2.27; R > in && R < out {
			hoop = sample(ring, math.Min(.999, (R-in)/(out-in)), .5)
			for i := range 3 {
				hoop[i] *= []float64{1.75, 1.55, 1.25}[i]
			}
		}
	}
	if hoop[3] == 0 || (!front && ball[3] == 1) {
		return ball
	}
	a := hoop[3] + ball[3]*(1-hoop[3])
	var o rgba
	for i := range 3 {
		o[i] = (hoop[i]*hoop[3] + ball[i]*ball[3]*(1-hoop[3])) / a
	}
	o[3] = a
	return o
}
