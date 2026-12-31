package server

import "testing"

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
