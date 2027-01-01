package server

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	_ "embed"
	"math"
	"slices"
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
	in       string  // its country, and the state in the US: DE, US-WA
	zone     string
	plain    string // the name to search
	other    string // another way to write it, such as zuerich
}

var cities = sync.OnceValue(func() []city {
	z, err := gzip.NewReader(bytes.NewReader(citiesFile))
	if err != nil {
		return nil
	}
	l := make([]city, 0, 65000)
	for s := bufio.NewScanner(z); s.Scan(); {
		f := strings.Split(s.Text(), "\t")
		if len(f) != 7 {
			continue
		}
		lat, _ := strconv.ParseFloat(f[1], 64)
		lon, _ := strconv.ParseFloat(f[2], 64)
		people, _ := strconv.ParseFloat(f[3], 64)
		l = append(l, city{f[0], lat, lon, math.Pow(people+1, 0.25), f[4], f[5], folded(f[0]), strings.ToLower(f[6])})
	}
	return l
})

// letters is what can be typed for letters with accents.
var letters = map[string]string{
	"'":  "ʻ‘’",
	"-":  "–",
	"a":  "àáâãäåāăąạảấầẩậắằ",
	"ae": "æ",
	"c":  "çćċč",
	"d":  "ðďđḍḏḑ",
	"e":  "èéêëēĕėęěẽếềễệ",
	"g":  "ğġģ",
	"h":  "ħḥḩẖ",
	"i":  "ìíîïĩīĭıḯỉị",
	"k":  "ķḳḵ",
	"l":  "ļľł",
	"n":  "ñńňṅ",
	"o":  "òóôõöøōŏőơọỏốồổỗộớờợ",
	"oe": "œ",
	"r":  "řṟ",
	"s":  "śşšșṣ",
	"ss": "ß",
	"t":  "ţťțṭṯ",
	"u":  "ùúûüũūŭůųưụủứừửự",
	"y":  "ýÿỳỷỹ",
	"z":  "źżžẕ",
}

// folded is a name in lowercase, without accents.
var folded = func() func(string) string {
	var l []string
	for plain, all := range letters {
		for _, c := range all {
			l = append(l, string(c), plain)
		}
	}
	r := strings.NewReplacer(l...)
	return func(s string) string { return r.Replace(strings.ToLower(s)) }
}()

type found struct {
	Name string `json:"name"`
	In   string `json:"in"`
	Zone string `json:"zone"`
}

// findCity lists the largest towns with a word that starts with q. Nothing is sent anywhere.
func findCity(q string) []found {
	q = folded(strings.TrimSpace(q))
	if q == "" || len(q) > 100 {
		return []found{}
	}
	type match struct {
		*city
		rank float64
	}
	var l []match
	all := cities()
	for i := range all {
		c, rank := &all[i], 0.0
		switch {
		case c.plain == q || c.other == q:
			rank = 3
		case strings.HasPrefix(c.plain, q) || strings.HasPrefix(c.other, q):
			rank = 2
		case strings.Contains(c.plain, " "+q):
			rank = 1
		default:
			continue
		}
		l = append(l, match{c, rank * c.pull})
	}
	slices.SortStableFunc(l, func(a, b match) int { return cmp.Compare(b.rank, a.rank) })
	out := []found{}
	if q == "utc" || q == "gmt" {
		out = append(out, found{"UTC", "", "UTC"})
	}
	for _, c := range l[:min(8, len(l))] {
		out = append(out, found{c.name, c.in, c.zone})
	}
	return out
}

func (s *Server) findCities(v *visit) (any, error) { return findCity(v.URL.Query().Get("q")), nil }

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
