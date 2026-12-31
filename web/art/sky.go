//go:build ignore

// Makes the pictures of what happens in the sky, web/static/sky, and the moon's slopes, web/static/moon-slopes.webp. Needs cwebp.
//
//	go run web/art/sky.go <folder> web/static
//
// The folder holds the photos listed below, by their number at https://images.nasa.gov, and these maps:
// earth.jpg, lights.jpg, clouds.jpg and mercury.jpg from https://www.solarsystemscope.com/textures/ (CC BY 4.0), and
// moon.png and height.png from lroc_color_poles_4k.tif and ldem_16_uint.tif at https://svs.gsfc.nasa.gov/4720/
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
	"runtime"
	"strings"
	"sync"
)

const size = 800

type vec [3]float64

func (a vec) dot(b vec) float64     { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a vec) add(b vec) vec         { return vec{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a vec) times(k float64) vec   { return vec{a[0] * k, a[1] * k, a[2] * k} }
func (a vec) unit() vec             { return a.times(1 / math.Sqrt(a.dot(a))) }
func clamp(v, a, b float64) float64 { return math.Max(a, math.Min(b, v)) }
func smooth(a, b, v float64) float64 {
	v = clamp((v-a)/(b-a), 0, 1)
	return v * v * (3 - 2*v)
}
func mix(a, b vec, k float64) vec { return a.times(1 - k).add(b.times(k)) }

// ---- pictures as numbers from 0 to 1

type plane struct {
	w, h int
	p    []vec
}

func load(path string) *plane {
	f, err := os.Open(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	m, _, err := image.Decode(f)
	if err != nil {
		panic(path + ": " + err.Error())
	}
	b := m.Bounds()
	o := &plane{b.Dx(), b.Dy(), make([]vec, b.Dx()*b.Dy())}
	rows(o.h, func(y int) {
		for x := range o.w {
			r, g, bl, _ := m.At(b.Min.X+x, b.Min.Y+y).RGBA()
			o.p[y*o.w+x] = vec{float64(r) / 65535, float64(g) / 65535, float64(bl) / 65535}
		}
	})
	return o
}
func rows(n int, f func(int)) {
	var wg sync.WaitGroup
	next := make(chan int)
	for range runtime.NumCPU() {
		wg.Go(func() {
			for y := range next {
				f(y)
			}
		})
	}
	for y := range n {
		next <- y
	}
	close(next)
	wg.Wait()
}

// round reads a map that goes all the way round, blending the four nearest pixels.
func (m *plane) round(u, v float64) vec {
	x, y := u*float64(m.w)-.5, v*float64(m.h)-.5
	i, j := int(math.Floor(x)), int(math.Floor(y))
	fx, fy := x-math.Floor(x), y-math.Floor(y)
	at := func(x, y int) vec { return m.p[max(0, min(m.h-1, y))*m.w+((x%m.w)+m.w)%m.w] }
	return mix(mix(at(i, j), at(i+1, j), fx), mix(at(i, j+1), at(i+1, j+1), fx), fy)
}

// part averages everything that ends up in one pixel. Outside the photo it's black.
func (m *plane) part(x0, y0, x1, y1 float64) (o vec) {
	var all float64
	for y := int(math.Floor(y0)); float64(y) < y1; y++ {
		for x := int(math.Floor(x0)); float64(x) < x1; x++ {
			k := (math.Min(x1, float64(x+1)) - math.Max(x0, float64(x))) * (math.Min(y1, float64(y+1)) - math.Max(y0, float64(y)))
			all += k
			if x >= 0 && y >= 0 && x < m.w && y < m.h {
				o = o.add(m.p[y*m.w+x].times(k))
			}
		}
	}
	return o.times(1 / all)
}
func save(path, quality string, wide int, at func(x, y int) vec) {
	img := image.NewNRGBA(image.Rect(0, 0, wide, wide))
	rows(wide, func(y int) {
		for x := range wide {
			c := at(x, y)
			b := func(v float64) uint8 { return uint8(math.Round(255 * clamp(v, 0, 1))) }
			img.SetNRGBA(x, y, color.NRGBA{b(c[0]), b(c[1]), b(c[2]), 255})
		}
	})
	tmp := filepath.Join(os.TempDir(), "shaker-"+filepath.Base(path)+".png")
	f, err := os.Create(tmp)
	if err != nil {
		panic(err)
	}
	png.Encode(f, img)
	f.Close()
	defer os.Remove(tmp)
	if out, err := exec.Command("cwebp", "-quiet", "-q", quality, "-m", "6", "-sharp_yuv", tmp, "-o", path).CombinedOutput(); err != nil {
		panic(string(out))
	}
}

// ---- photos

type photo struct {
	name, file string
	x, y, side float64 // the middle and side of the square to keep, as shares of the photo's width
	black      float64 // what counts as black
	gain, bend float64 // brighter, and brighter in the dark parts
}

var photos = []photo{
	{"solar-total", "AFRC2017-0233-007.jpg", .5033, .327, .60, .035, 1.15, .9},
	{"solar-partial", "NHQ202106100012.jpg", .56, .5, .86, .03, 1.05, 1},
	{"lunar-total", "GRC-2025-C-01612.jpg", .64, .4067, .50, .05, 1.25, .85},
	{"lunar-partial", "GRC-2025-C-01615.jpg", .503, .337, .50, .02, 1.05, .9},
	{"full", "iss064e048264.jpg", .483, .39, .40, 0, 1.1, .95},
	{"meteor-1", "NHQ202108110001.jpg", .55, .28, .54, .05, 1.7, .95},
	{"meteor-2", "NHQ202508030001.jpg", .62, .33, .40, .03, 1.7, .95},
	{"meteor-3", "NHQ202108100009.jpg", .52, .30, .56, .04, 1.6, .95},
	{"mars", "GSFC_20171208_Archive_e000332.jpg", .5, .49, .94, .02, 1.05, 1},
	{"jupiter", "PIA04866.jpg", .56, .625, 1.36, .01, 1.12, 1},
	{"saturn", "PIA06193.jpg", .5, .2556, .98, .015, 1.12, .95},
	{"venus", "PIA23791.jpg", .771, .243, .5, .03, 1, 1.15},
}

// Stars take a lot of room.
func (p photo) quality() string {
	if strings.HasPrefix(p.name, "meteor") {
		return "64"
	}
	return "84"
}

func (p photo) make(from, to string) {
	m := load(filepath.Join(from, p.file))
	side := p.side * float64(m.w)
	x0, y0, k := p.x*float64(m.w)-side/2, p.y*float64(m.w)-side/2, side/size
	save(filepath.Join(to, p.name+".webp"), p.quality(), size, func(x, y int) vec {
		c := m.part(x0+float64(x)*k, y0+float64(y)*k, x0+float64(x+1)*k, y0+float64(y+1)*k)
		for i := range c {
			c[i] = math.Pow(clamp((c[i]-p.black)/(1-p.black)*p.gain, 0, 1), p.bend)
		}
		return c
	})
}

// ---- globes

const fine = 3 // samples across each pixel

// draw shades a picture from places counted from its middle, -1 to 1, with up as positive.
func draw(path string, shade func(x, y float64) vec) {
	save(path, "86", size, func(px, py int) (o vec) {
		for i := range fine * fine {
			x := (float64(px)+(float64(i%fine)+.5)/fine)/size*2 - 1
			y := 1 - (float64(py)+(float64(i/fine)+.5)/fine)/size*2
			o = o.add(shade(x, y))
		}
		o = o.times(1.0 / (fine * fine))
		// From light to what a screen shows, with the brightest parts rolled off.
		for k := range o {
			v := math.Max(0, o[k])
			o[k] = math.Pow(clamp(v*(1+v/6)/(1+v*.55), 0, 1), 1/2.2)
		}
		return o
	})
}
func light(c vec) vec { return vec{math.Pow(c[0], 2.2), math.Pow(c[1], 2.2), math.Pow(c[2], 2.2)} }

// globe turns a place on the globe we see into one on its map. The pole leans in the picture and towards us, in degrees.
func globe(n vec, lean, tip, spin float64) (u, v float64, east, north vec) {
	const rad = math.Pi / 180
	pole := vec{-math.Sin(lean*rad) * math.Cos(tip*rad), math.Cos(lean*rad) * math.Cos(tip*rad), math.Sin(tip * rad)}
	front := vec{0, 0, 1}.add(pole.times(-pole[2])).unit()
	side := vec{pole[1]*front[2] - pole[2]*front[1], pole[2]*front[0] - pole[0]*front[2], pole[0]*front[1] - pole[1]*front[0]}
	up := n.dot(pole)
	u = math.Mod(math.Atan2(n.dot(side), n.dot(front))/(2*math.Pi)+.5+spin/360+2, 1)
	v = .5 - math.Asin(clamp(up, -1, 1))/math.Pi
	east = vec{pole[1]*n[2] - pole[2]*n[1], pole[2]*n[0] - pole[0]*n[2], pole[0]*n[1] - pole[1]*n[0]}
	if e := east.dot(east); e > 1e-9 {
		east = east.times(1 / math.Sqrt(e))
	}
	north = pole.add(n.times(-up))
	if e := north.dot(north); e > 1e-9 {
		north = north.times(1 / math.Sqrt(e))
	}
	return
}

// earth is how the sun lights it on the first day of a season, with the sun always on the left.
func earth(day, lights, clouds *plane, path string, lean, tip, spin float64) {
	const r = .74
	sun := vec{-.86, .12, .5}.unit()
	draw(path, func(x, y float64) vec {
		x, y = (x-.1)/r, y/r
		d := math.Hypot(x, y)
		air := vec{.18, .42, 1}
		if d > 1 {
			// The air, lit past the edge of the ground.
			n := vec{x / d, y / d, 0}
			lit := smooth(-.35, .7, n.dot(sun))
			return air.times(lit * (1.1*math.Exp(-(d-1)*70) + .16*math.Exp(-(d-1)*14)))
		}
		n := vec{x, y, math.Sqrt(1 - d*d)}
		u, v, east, north := globe(n, lean, tip, spin)
		ground := light(day.round(u, v))
		cover := math.Pow(clouds.round(u, v)[0], 1.15)
		// Clouds rise a little, so their sunny side is brighter.
		const e = .0012
		rise := vec{}.add(east.times(clouds.round(u-e, v)[0] - clouds.round(u+e, v)[0])).add(north.times(clouds.round(u, v+e*2)[0] - clouds.round(u, v-e*2)[0]))
		sunny := n.dot(sun)
		bright := smooth(-.07, .32, sunny)*.25 + math.Max(0, sunny)*.95
		over := math.Max(0, bright*(1+.9*rise.dot(sun)))
		sea := smooth(.02, .16, ground[2]-ground[0]*1.05)
		ground = mix(ground, vec{.012, .05, .13}, sea*.62)
		c := ground.times(1.9 * bright)
		half := sun.add(vec{0, 0, 1}).unit()
		c = c.add(vec{1, .92, .78}.times(sea * (1 - cover) * .55 * math.Pow(math.Max(0, n.dot(half)), 60) * smooth(0, .3, sunny)))
		c = mix(c, vec{1, 1, 1}.times(1.25*over), cover*.93)
		// Light reddens where the sun is low.
		c = vec{c[0], c[1] * (1 - .22*smooth(.25, -.05, sunny)), c[2] * (1 - .42*smooth(.25, -.05, sunny))}
		night := smooth(.02, -.16, sunny)
		city := light(lights.round(u, v))
		c = c.add(vec{1, .72, .38}.times(night * 2.4 * math.Pow(math.Max(0, city[0]-.012), .8) * (1 - .75*cover)))
		haze := math.Pow(1-n[2], 2.6)
		return c.times(1 - .4*haze).add(air.times((.035 + .85*haze) * smooth(-.18, .55, sunny)))
	})
}

func mercury(m *plane, path string) {
	const r = .74
	sun := vec{-.8, .3, .52}.unit()
	draw(path, func(x, y float64) vec {
		x, y = (x-.06)/r, y/r
		d := math.Hypot(x, y)
		if d > 1 {
			return vec{}
		}
		n := vec{x, y, math.Sqrt(1 - d*d)}
		u, v, _, _ := globe(n, 0, 5, 40)
		c := light(m.round(u, v))
		i := math.Max(0, n.dot(sun))
		return vec{c[0] * 1.02, c[1], c[2] * .95}.times(3.1 * 2 * i / (i + n[2] + .08) * smooth(-.05, .5, i))
	})
}

// annular is the sun behind a moon that's too far away to cover it.
func annular(path string) {
	const sun, moon = .60, .556
	draw(path, func(x, y float64) vec {
		d, m := math.Hypot(x, y), math.Hypot(x-.012, y+.008)
		glow := vec{1, .30, .05}.times(.20*math.Exp(-math.Max(0, d-sun)*13) + .05*math.Exp(-math.Max(0, d-sun)*3.6))
		if m < moon {
			// A little of the glow is in front, in our air.
			return glow.times(.16 * math.Exp(-(moon-m)*16))
		}
		if d > sun {
			return glow
		}
		edge := math.Sqrt(1 - d*d/sun/sun) // the sun is darker and redder at its edge
		return vec{1.9, .62 + .55*edge, .07 + .28*edge}.times(1.15 + 1.5*edge)
	})
}

// slopes is which way the ground faces on the side of the moon we see: right, up, and towards us.
func slopes(height *plane, path string) {
	const wide, deep = 560, 2.6 // times as steep as it is
	const km = 1737.4
	b := func(v float64) float64 { return v*.5 + .5 }
	save(path, "90", wide, func(px, py int) (o vec) {
		for i := range fine * fine {
			x := (float64(px)+(float64(i%fine)+.5)/fine)/wide*2 - 1
			y := 1 - (float64(py)+(float64(i/fine)+.5)/fine)/wide*2
			if d := math.Hypot(x, y); d > .995 {
				x, y = x/d*.995, y/d*.995
			}
			n := vec{x, y, math.Sqrt(1 - x*x - y*y)}
			u, v, east, north := globe(n, 0, 0, 0)
			// The map is in half meters.
			at := func(du, dv float64) float64 { return height.round(u+du, v+dv)[0] * 65535 / 2000 }
			const e = 1.0 / 5760
			across := 2 * e * 2 * math.Pi * km * math.Max(.05, math.Sqrt(1-n[1]*n[1]))
			g := n.add(east.times(-deep * (at(e, 0) - at(-e, 0)) / across)).add(north.times(-deep * (at(0, -e) - at(0, e)) / (2 * e * 2 * math.Pi * km)))
			o = o.add(g.unit())
		}
		o = o.unit()
		return vec{b(o[0]), b(o[1]), b(o[2])}
	})
}

func main() {
	from, to := os.Args[1], os.Args[2]
	sky := filepath.Join(to, "sky")
	os.MkdirAll(sky, 0o755)
	for _, p := range photos {
		p.make(from, sky)
	}
	annular(filepath.Join(sky, "solar-annular.webp"))
	mercury(load(filepath.Join(from, "mercury.jpg")), filepath.Join(sky, "mercury.webp"))
	day, lights, clouds := load(filepath.Join(from, "earth.jpg")), load(filepath.Join(from, "lights.jpg")), load(filepath.Join(from, "clouds.jpg"))
	// The pole leans towards the sun in June and away from it in December. In between it leans along the edge of the night.
	earth(day, lights, clouds, filepath.Join(sky, "march.webp"), 0, -18, 10)
	earth(day, lights, clouds, filepath.Join(sky, "june.webp"), 23.4, 8, -80)
	earth(day, lights, clouds, filepath.Join(sky, "september.webp"), 0, 20, 25)
	earth(day, lights, clouds, filepath.Join(sky, "december.webp"), -23.4, -8, 130)
	slopes(load(filepath.Join(from, "height.png")), filepath.Join(to, "moon-slopes.webp"))
}
