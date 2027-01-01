package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"shakerauth/internal/store"
)

var (
	colorRE    = regexp.MustCompile(`^#[0-9a-f]{6}$`)
	wallpapers = []string{"yosemite", "twilight", "autumn", "andes", "wave", "fuji", "wheat", "cliff", "haystacks",
		"nebula", "saturn", "earthset", "mars", "atoll", "bahamas", "starfield", "lights", "daybreak",
		"aurora", "silk", "waves", "glass", "drift", "liquid", "ribbons", "dots", "contours",
		"orchid", "dusk", "tide", "coral", "fern", "honey", "flare", "halo", "smoke",
		"bloom", "orbs", "loops", "blocks", "arches", "ember", "lagoon", "moss", "slate", "own"}
)

func (s *Server) listApps(v *visit) (any, error) {
	l, err := s.db.AppsFor(v.user)
	for i := range l {
		l[i].Glyph = s.drawing(l[i].Icon)
	}
	return l, err
}

func (s *Server) allApps(v *visit) (any, error) {
	l, err := s.db.AllApps()
	for i := range l {
		l[i].Glyph = s.drawing(l[i].Icon)
	}
	return l, err
}

// drawing is the inside of the SVG for a glyph: icon. It only ever comes from the built-in set.
func (s *Server) drawing(icon string) string {
	if n, ok := strings.CutPrefix(icon, "glyph:"); ok {
		return s.glyphs[n][0]
	}
	return ""
}

func (s *Server) addApp(v *visit) (any, error) {
	var a store.AdminApp
	if err := read(v.Request, &a); err != nil {
		return nil, err
	}
	if err := s.checkApp(&a.App); err != nil {
		return nil, err
	}
	if a.Groups == nil {
		a.Groups = []int64{}
	}
	if a.People == nil {
		a.People = []int64{}
	}
	if err := s.db.AddApp(&a); err != nil {
		return nil, err
	}
	a.Glyph = s.drawing(a.Icon)
	s.log(v.Request, v.user.Name, true, "Admin", "Added "+a.Name)
	return &a, nil
}

func (s *Server) saveApp(v *visit) (any, error) {
	var a store.App
	if err := read(v.Request, &a); err != nil {
		return nil, err
	}
	if err := s.checkApp(&a); err != nil {
		return nil, err
	}
	var err error
	if a.ID, err = pathID(v); err != nil {
		return nil, err
	}
	if err := s.db.SaveApp(&a); err != nil {
		return nil, err
	}
	saved, err := s.db.App(a.ID)
	if err != nil {
		return nil, err
	}
	saved.Glyph = s.drawing(saved.Icon)
	s.log(v.Request, v.user.Name, true, "Admin", "Changed "+a.Name)
	return saved, nil
}

func (s *Server) setAppAccess(v *visit) (any, error) {
	var in struct{ Groups, People []int64 }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	if in.Groups == nil || in.People == nil {
		return nil, notUnderstood
	}
	a, err := s.pathApp(v)
	if err != nil {
		return nil, err
	}
	if err := s.db.SetAppAccess(a.ID, in.Groups, in.People); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Changed access to "+a.Name)
	return nil, nil
}

func pathID(v *visit) (int64, error) {
	id, err := strconv.ParseInt(v.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, store.ErrNotFound
	}
	return id, nil
}

func (s *Server) pathApp(v *visit) (*store.App, error) {
	id, err := pathID(v)
	if err != nil {
		return nil, err
	}
	return s.db.App(id)
}

// checkApp tidies an app's details, or says what is wrong with them.
func (s *Server) checkApp(a *store.App) error {
	a.ID, a.Glyph, a.SSO, a.Data, a.Own = 0, "", "", "", false
	a.Name, a.Category, a.URL = strings.TrimSpace(a.Name), strings.TrimSpace(a.Category), strings.TrimSpace(a.URL)
	if a.Name == "" || utf8.RuneCountInString(a.Name) > 60 {
		return bad("Enter a name of up to 60 characters.")
	}
	if utf8.RuneCountInString(a.Category) > 30 {
		return bad("Keep the category under 30 characters.")
	}
	u, err := url.Parse(a.URL)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || len(a.URL) > 2000 {
		return bad("Enter the full address, starting with http:// or https://.")
	}
	a.Color = strings.ToLower(a.Color)
	if g, isGlyph := strings.CutPrefix(a.Icon, "glyph:"); isGlyph {
		if _, ok := s.glyphs[g]; !ok || !colorRE.MatchString(a.Color) {
			return bad("Pick an icon and a color.")
		}
	} else if id, own := strings.CutPrefix(a.Icon, "image:"); own {
		a.Color = ""
		if !imageRE.MatchString(id) {
			return bad("Pick an icon.")
		}
		if ok, err := s.db.HasImage(id); err != nil {
			return err
		} else if !ok {
			return bad("Upload that image again.")
		}
	} else if a.Color = ""; s.logos.all[a.Icon] == nil {
		return bad("Pick an icon.")
	}
	return nil
}

func (s *Server) removeApp(v *visit) (any, error) {
	a, err := s.pathApp(v)
	if err != nil {
		return nil, err
	}
	if err := s.db.RemoveApp(a.ID); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Deleted "+a.Name)
	return nil, nil
}

// ownLink reads a link someone is adding for themselves, or changing.
func (s *Server) ownLink(v *visit) (*store.App, error) {
	var a store.App
	if err := read(v.Request, &a); err != nil {
		return nil, err
	}
	return &a, s.checkApp(&a)
}

func (s *Server) addOwn(v *visit) (any, error) {
	a, err := s.ownLink(v)
	if err != nil {
		return nil, err
	}
	if err := s.db.AddOwn(v.user.ID, a); errors.Is(err, store.ErrTooMany) {
		return nil, bad("You've reached the limit of 200 links.")
	} else if err != nil {
		return nil, err
	}
	a.Glyph = s.drawing(a.Icon)
	return a, nil
}

func (s *Server) saveOwn(v *visit) (any, error) {
	a, err := s.ownLink(v)
	if err != nil {
		return nil, err
	}
	if a.ID, err = pathID(v); err != nil {
		return nil, err
	}
	if err := s.db.SaveOwn(v.user.ID, a); err != nil {
		return nil, err
	}
	a.Glyph = s.drawing(a.Icon)
	return a, nil
}

func (s *Server) removeOwn(v *visit) (any, error) {
	id, err := pathID(v)
	if err != nil {
		return nil, err
	}
	return nil, s.db.RemoveOwn(v.user.ID, id)
}

func (s *Server) events(v *visit) (any, error) { return s.db.Events(200) }

// clock is how the launcher's own clock looks. Anything empty is the default.
type clock struct {
	Style  string `json:"style"`
	Weight int    `json:"weight"`
	Round  int    `json:"round"`
	Size   int    `json:"size"`
	Color  string `json:"color"`
	Date   string `json:"date"`
	Font   string `json:"font"`
}

func (c clock) valid() bool {
	in := func(v string, of ...string) bool { return slices.Contains(of, v) }
	return in(c.Style, "", "outline", "glass", "dots") && in(c.Date, "", "above", "none") && in(c.Font, "", "serif") &&
		(c.Weight == 0 || c.Weight >= 100 && c.Weight <= 900) && c.Round >= 0 && c.Round <= 100 && (c.Size == 0 || c.Size >= 40 && c.Size <= 200) &&
		(c.Color == "" || c.Color == "auto" || hexRE.MatchString(c.Color))
}

var hexRE = regexp.MustCompile(`^#[0-9a-f]{6}$`)

type prefs struct {
	Wallpaper  string  `json:"wallpaper"`
	Dim        float64 `json:"dim"`
	Blur       int     `json:"blur"`
	Size       int     `json:"size"`
	View       string  `json:"view"`
	Theme      string  `json:"theme"`
	HideClock  bool    `json:"hideClock"`
	HideSearch bool    `json:"hideSearch"`
	HideNames  bool    `json:"hideNames"`
	Clock      clock   `json:"clock"`
	Rev        int64   `json:"rev"` // changes with each upload, so browsers fetch the new image
	NewTab     bool    `json:"newTab"`
	Hours      string  `json:"hours"` // 12 or 24, or empty for what the browser uses
	Units      string  `json:"units"` // c or f, or empty for the same
	// Asked is set once they've answered whether they want a passkey.
	Asked bool `json:"asked"`
}

// public is the part of someone's settings that the sign-in page may use when their session has expired.
// Their own image is never part of it.
func public(saved json.RawMessage) map[string]any {
	var p prefs
	if json.Unmarshal(saved, &p) != nil || p.Wallpaper == "" || p.Wallpaper == "own" {
		return map[string]any{"theme": p.Theme}
	}
	return map[string]any{"theme": p.Theme, "wallpaper": p.Wallpaper, "dim": p.Dim, "blur": p.Blur}
}

func (s *Server) setPrefs(v *visit) (any, error) {
	var p prefs
	if err := read(v.Request, &p); err != nil {
		return nil, err
	}
	if !slices.Contains(wallpapers, p.Wallpaper) || p.Dim < 0 || p.Dim > 0.7 || p.Blur < 0 || p.Blur > 30 || p.Size < 60 || p.Size > 112 ||
		!slices.Contains([]string{"cards", "icons"}, p.View) || !slices.Contains([]string{"", "light", "dark"}, p.Theme) || !p.Clock.valid() ||
		!slices.Contains([]string{"", "12", "24"}, p.Hours) || !slices.Contains([]string{"", "c", "f"}, p.Units) {
		return nil, bad("Those settings aren't valid.")
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return nil, s.db.SetPrefs(v.user.ID, b)
}

func (s *Server) setLayout(v *visit) (any, error) {
	var in struct {
		Layout []store.Slot `json:"layout"`
	}
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	for i := range in.Layout {
		p := &in.Layout[i]
		p.Folder = strings.TrimSpace(p.Folder)
		if !validPlaces(p.At) {
			return nil, bad("That layout isn't valid.")
		}
		if p.Widget != nil {
			if err := checkWidget(p.Widget); err != nil {
				return nil, err
			}
			if p.Folder != "" || len(p.Apps) > 0 {
				return nil, bad("That layout isn't valid.")
			}
			continue
		}
		if len(p.Apps) == 0 || (p.Folder == "" && len(p.Apps) > 1) {
			return nil, bad("That layout isn't valid.")
		}
		if utf8.RuneCountInString(p.Folder) > 40 {
			return nil, bad("Use a folder name of up to 40 characters.")
		}
	}
	return nil, s.db.SetLayout(v.user.ID, in.Layout)
}

var arrangementRE = regexp.MustCompile(`^(cards|icons)([1-9]|1[0-2])$`)

// validPlaces checks a slot's column and row in each arrangement. Overlaps are sorted out by the page.
func validPlaces(at map[string][2]int) bool {
	for k, p := range at {
		if !arrangementRE.MatchString(k) || p[0] < 0 || p[0] > 11 || p[1] < 0 || p[1] > 999 {
			return false
		}
	}
	return true
}

var zoneRE = regexp.MustCompile(`^[A-Za-z0-9_+/-]{0,64}$`)

var widgetColors = []string{"", "auto", "glass", "white", "black", "red", "orange", "yellow", "green", "blue", "purple"}

func isDate(d string) bool {
	_, err := time.Parse(time.DateOnly, d)
	return err == nil
}

var styleRE = regexp.MustCompile(`^[a-z]{0,12}$`)

func isLog(l map[string]int) bool {
	for d, n := range l {
		if !isDate(d) || n < 0 || n > 10000 {
			return false
		}
	}
	return len(l) <= 200
}

func checkWidget(w *store.Widget) error {
	switch {
	case !slices.Contains([]string{"clock", "calendar", "weather", "note", "countdown", "progress", "status", "app", "moon", "tracker", "timer"}, w.Kind) || !slices.Contains([]string{"small", "medium"}, w.Size),
		!zoneRE.MatchString(w.Zone), utf8.RuneCountInString(w.Place) > 100, w.Lat < -90 || w.Lat > 90 || w.Lon < -180 || w.Lon > 180,
		!slices.Contains([]string{"", "year", "month", "day"}, w.Span), !slices.Contains(widgetColors, w.Color), w.App < 0,
		!styleRE.MatchString(w.Style), !fieldRE.MatchString(w.Stat) && w.Stat != "", len(w.Zones) > 4, len(w.Names) > 4, slices.ContainsFunc(w.Names, func(n string) bool { return utf8.RuneCountInString(n) > 100 }), slices.ContainsFunc(w.Zones, func(z string) bool { return !zoneRE.MatchString(z) }),
		w.From != "" && !isDate(w.From), utf8.RuneCountInString(w.Unit) > 12, w.Goal < 0 || w.Goal > 1000, w.Minutes < 0 || w.Minutes > 1440, w.Ends < 0, w.Left < 0, !isLog(w.Log):
		return bad("That widget isn't valid.")
	case w.Kind == "weather" && w.Place == "":
		return bad("Choose a location.")
	case w.Kind == "countdown" && !isDate(w.Date):
		return bad("Choose a date.")
	case w.Kind != "countdown" && w.Date != "":
		return bad("That widget isn't valid.")
	case utf8.RuneCountInString(w.Text) > 2000:
		return bad("Use a note of up to 2,000 characters.")
	}
	return nil
}

func (s *Server) wallpaperPath(userID int64) string { return WallpaperPath(s.cfg.DataDir, userID) }

func WallpaperPath(data string, userID int64) string {
	return filepath.Join(data, "wallpapers", strconv.FormatInt(userID, 10))
}

func (s *Server) setWallpaper(v *visit) (any, error) {
	b, err := io.ReadAll(http.MaxBytesReader(v.w, v.Body, 10<<20))
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		return nil, bad("That image is too large. The limit is 10 MB.")
	} else if err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"image/jpeg", "image/png", "image/webp"}, http.DetectContentType(b)) {
		return nil, bad("Use a JPEG, PNG or WebP image.")
	}
	path := s.wallpaperPath(v.user.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// Write beside it, then swap, so a failed upload never leaves half an image.
	f, err := os.CreateTemp(filepath.Dir(path), "upload-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err := errors.Join(err, f.Close()); err != nil {
		return nil, err
	}
	return nil, os.Rename(f.Name(), path)
}

func (s *Server) wallpaper(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store") // so it isn't left on the computer after they sign out
	_, u, err := s.who(r)
	if err != nil {
		http.Error(w, "Sign in to continue.", http.StatusUnauthorized)
		return
	}
	b, err := os.ReadFile(s.wallpaperPath(u.ID))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(b))
	w.Write(b)
}
