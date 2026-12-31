package server

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"math"
	"strconv"
	"strings"
	"sync"
)

// Towns of 5,000 people or more, from GeoNames. It's built in, so naming where someone is doesn't tell anyone.
//
//go:embed cities/cities.gz
var citiesFile []byte

type city struct {
	name     string
	lat, lon float64
	pull     float64 // how far its name reaches, compared to others
}

var cities = sync.OnceValue(func() []city {
	z, err := gzip.NewReader(bytes.NewReader(citiesFile))
	if err != nil {
		return nil
	}
	l := make([]city, 0, 65000)
	for s := bufio.NewScanner(z); s.Scan(); {
		f := strings.Split(s.Text(), "\t")
		if len(f) != 4 {
			continue
		}
		lat, _ := strconv.ParseFloat(f[1], 64)
		lon, _ := strconv.ParseFloat(f[2], 64)
		people, _ := strconv.ParseFloat(f[3], 64)
		l = append(l, city{f[0], lat, lon, math.Pow(people+1, 0.25)})
	}
	return l
})

// nearest names the town someone is in or near, or is empty when there's none within 100 km.
// A big city reaches further than a village, or its edges would be named after the next village.
func nearest(lat, lon float64) (name string) {
	best, across := math.Inf(1), math.Cos(lat*math.Pi/180)
	for _, c := range cities() {
		dy := (c.lat - lat) * 111.2
		if math.Abs(dy) > 100 {
			continue
		}
		km := math.Hypot(dy, math.Remainder(c.lon-lon, 360)*across*111.2)
		if d := km / c.pull; km <= 100 && d < best {
			name, best = c.name, d
		}
	}
	return name
}
