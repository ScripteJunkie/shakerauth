package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Open-Meteo is free and needs no key. The server asks it, so browsers never contact it themselves,
// and nothing is sent until someone adds a weather widget.
var (
	forecastURL = "https://api.open-meteo.com/v1/forecast"
	placesURL   = "https://geocoding-api.open-meteo.com/v1/search"
)

const weatherFor = 15 * time.Minute

type weather struct {
	sync.Mutex
	kept map[string]forecast
}

type forecast struct {
	Now  float64 `json:"now"` // degrees Celsius
	Code int     `json:"code"`
	Day  bool    `json:"day"`
	Days []day   `json:"days"`

	Hours   []hour  `json:"hours"`  // the next 24, starting with this one
	Offset  int     `json:"offset"` // seconds from UTC there
	Zone    string  `json:"zone"`   // such as Europe/Berlin
	Sunrise string  `json:"sunrise"`
	Sunset  string  `json:"sunset"`
	Wind    float64 `json:"wind"` // km/h
	Gusts   float64 `json:"gusts"`
	From    float64 `json:"from"` // degrees the wind comes from
	Feels   float64 `json:"feels"`
	Humid   float64 `json:"humid"` // percent
	Near    string  `json:"near"`  // the closest town, for a widget that follows the device
	at      time.Time
}

type hour struct {
	Hour   int     `json:"hour"`
	Temp   float64 `json:"temp"`
	Chance float64 `json:"chance"` // of rain, in percent
	Rain   float64 `json:"rain"`   // mm
	Code   int     `json:"code"`
	Day    bool    `json:"day"`
}

type day struct {
	Date string  `json:"date"`
	Code int     `json:"code"`
	High float64 `json:"high"`
	Low  float64 `json:"low"`

	Chance float64 `json:"chance"` // of rain, in percent
	Rain   float64 `json:"rain"`   // mm
	UV     float64 `json:"uv"`     // the highest index of the day
}

var weatherClient = &http.Client{Timeout: 8 * time.Second}

func fetch(r *http.Request, base string, q url.Values, into any) error {
	req, err := http.NewRequestWithContext(r.Context(), "GET", base+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	res, err := weatherClient.Do(req)
	if err == nil {
		defer res.Body.Close()
		if res.StatusCode != 200 {
			err = fmt.Errorf("status %d", res.StatusCode)
		} else {
			err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(into)
		}
	}
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err // without the address, which says where someone is
		}
		if r.Context().Err() == nil {
			slog.Warn("Couldn't reach the weather service", "err", err)
		}
		return problem{502, "Couldn't reach the weather service.", false}
	}
	return nil
}

func (s *Server) places(v *visit) (any, error) {
	q := strings.TrimSpace(v.URL.Query().Get("q"))
	if len(q) < 2 || len(q) > 100 {
		return []any{}, nil
	}
	var got struct {
		Results []struct {
			Name, Admin1, Country string
			Latitude, Longitude   float64
		}
	}
	if err := fetch(v.Request, placesURL, url.Values{"name": {q}, "count": {"6"}, "language": {"en"}, "format": {"json"}}, &got); err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(got.Results))
	for _, p := range got.Results {
		var in []string
		for _, x := range []string{p.Admin1, p.Country} {
			if x != "" && x != p.Name {
				in = append(in, x)
			}
		}
		out = append(out, map[string]any{"place": p.Name, "in": strings.Join(in, ", "), "lat": p.Latitude, "lon": p.Longitude})
	}
	return out, nil
}

// at is a value of a list that may be shorter than the others.
func at[T any](l []T, i int) (v T) {
	if i < len(l) {
		v = l[i]
	}
	return v
}

func (s *Server) forecast(v *visit) (any, error) {
	lat, err1 := strconv.ParseFloat(v.URL.Query().Get("lat"), 64)
	lon, err2 := strconv.ParseFloat(v.URL.Query().Get("lon"), 64)
	if err1 != nil || err2 != nil || !(lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180) {
		return nil, bad("Choose a location.")
	}
	// Two decimals is about a kilometer: enough for weather, and neighbors share an answer.
	la, lo := fmt.Sprintf("%.2f", lat), fmt.Sprintf("%.2f", lon)
	key := la + "," + lo
	s.weather.Lock()
	f, ok := s.weather.kept[key]
	s.weather.Unlock()
	if ok && time.Since(f.at) < weatherFor {
		return f, nil
	}
	var got struct {
		Offset  int    `json:"utc_offset_seconds"`
		Zone    string `json:"timezone"`
		Current struct {
			Time        string
			Wind        float64 `json:"wind_speed_10m"`
			Gusts       float64 `json:"wind_gusts_10m"`
			From        float64 `json:"wind_direction_10m"`
			Temperature float64 `json:"temperature_2m"`
			Code        int     `json:"weather_code"`
			Day         int     `json:"is_day"`
			Feels       float64 `json:"apparent_temperature"`
			Humid       float64 `json:"relative_humidity_2m"`
		}
		Daily struct {
			Time []string
			Code []int     `json:"weather_code"`
			High []float64 `json:"temperature_2m_max"`
			Low  []float64 `json:"temperature_2m_min"`

			Chance []float64 `json:"precipitation_probability_max"`
			Rain   []float64 `json:"precipitation_sum"`
			UV     []float64 `json:"uv_index_max"`

			Sunrise, Sunset []string
		}
		Hourly struct {
			Time   []string
			Temp   []float64 `json:"temperature_2m"`
			Chance []float64 `json:"precipitation_probability"`
			Rain   []float64 `json:"precipitation"`
			Code   []int     `json:"weather_code"`
			Day    []int     `json:"is_day"`
		}
	}
	err := fetch(v.Request, forecastURL, url.Values{"latitude": {la}, "longitude": {lo}, "timezone": {"auto"}, "forecast_days": {"10"},
		"current": {"temperature_2m,weather_code,is_day,wind_speed_10m,wind_gusts_10m,wind_direction_10m,apparent_temperature,relative_humidity_2m"},
		"hourly":  {"temperature_2m,precipitation_probability,precipitation,weather_code,is_day"},
		"daily":   {"weather_code,temperature_2m_max,temperature_2m_min,sunrise,sunset,precipitation_probability_max,precipitation_sum,uv_index_max"}}, &got)
	if err != nil {
		if ok && time.Since(f.at) < 3*time.Hour {
			return f, nil // a little old is better than nothing
		}
		return nil, err
	}
	d := got.Daily
	f = forecast{Now: got.Current.Temperature, Code: got.Current.Code, Day: got.Current.Day == 1, Days: []day{}, Hours: []hour{}, at: time.Now(),
		Offset: got.Offset, Zone: got.Zone, Wind: got.Current.Wind, Gusts: got.Current.Gusts, From: got.Current.From,
		Feels: got.Current.Feels, Humid: got.Current.Humid, Near: nearest(lat, lon)}
	if len(d.Sunrise) > 0 && len(d.Sunset) > 0 {
		f.Sunrise, f.Sunset = d.Sunrise[0], d.Sunset[0]
	}
	h := got.Hourly
	for i := range min(len(h.Time), len(h.Temp), len(h.Chance), len(h.Rain)) {
		// Times look like 2026-12-28T15:45, and are all in the same zone, so the hour compares as text.
		if len(f.Hours) < 24 && len(h.Time[i]) >= 13 && len(got.Current.Time) >= 13 && h.Time[i][:13] >= got.Current.Time[:13] {
			n, _ := strconv.Atoi(h.Time[i][11:13])
			f.Hours = append(f.Hours, hour{n, h.Temp[i], h.Chance[i], h.Rain[i], at(h.Code, i), at(h.Day, i) == 1})
		}
	}
	for i := range min(len(d.Time), len(d.Code), len(d.High), len(d.Low)) {
		f.Days = append(f.Days, day{d.Time[i], d.Code[i], d.High[i], d.Low[i], at(d.Chance, i), at(d.Rain, i), at(d.UV, i)})
	}
	s.weather.Lock()
	defer s.weather.Unlock()
	if s.weather.kept == nil || len(s.weather.kept) >= 200 {
		s.weather.kept = map[string]forecast{}
	}
	s.weather.kept[key] = f
	return f, nil
}
