package server

import (
	"slices"
	"testing"
	"time"
)

func TestNearest(t *testing.T) {
	for _, c := range []struct {
		lat, lon float64
		name     string
	}{
		{52.52, 13.41, "Berlin"}, {52.44, 13.58, "Berlin"}, {40.74, -74.03, "Hoboken"}, {40.75, -73.99, "New York City"},
		{37.77, -122.42, "San Francisco"}, {-36.85, 174.76, "Auckland"}, {-17.80, 177.42, "Nadi"}, {0, -140, ""}, {90, 0, ""},
	} {
		if got := nearest(c.lat, c.lon); got != c.name {
			t.Errorf("nearest(%v, %v) = %q, want %q", c.lat, c.lon, got, c.name)
		}
	}
}

func TestFindCity(t *testing.T) {
	for _, c := range []struct{ q, name, in, zone string }{
		{"seattle", "Seattle", "US-WA", "America/Los_Angeles"}, {"zuri", "Zürich", "CH", "Europe/Zurich"}, {"São P", "São Paulo", "BR", "America/Sao_Paulo"},
		{"zuerich", "Zürich", "CH", "Europe/Zurich"}, {"sao p", "São Paulo", "BR", "America/Sao_Paulo"}, {"new yo", "New York City", "US-NY", "America/New_York"}, {"york", "New York City", "US-NY", "America/New_York"}, {"utc", "UTC", "", "UTC"}, {"mumbai", "Mumbai", "IN", "Asia/Kolkata"},
	} {
		l := findCity(c.q)
		if len(l) == 0 || !slices.Contains(l[:min(2, len(l))], found{c.name, c.in, c.zone}) || len(l) > 9 {
			t.Errorf("%q finds %v", c.q, l)
		}
	}
	if l := findCity("zzzzqq"); l == nil || len(l) != 0 {
		t.Error(l)
	}
	for _, c := range cities() {
		if _, err := time.LoadLocation(c.zone); err != nil {
			t.Fatal(c.name, err)
		}
	}
}
