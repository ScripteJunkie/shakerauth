package store

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"slices"
)

// Slot is one place on someone's launcher: an app, a folder when it has a name, or a widget.
type Slot struct {
	Folder string  `json:"folder"`
	Apps   []int64 `json:"apps"`
	Widget *Widget `json:"widget,omitempty"`
	// Its column and row, for each way of showing the launcher it was arranged in: "cards4" is cards, four across.
	At map[string][2]int `json:"at,omitempty"`
}

// Widget has the settings its kind uses. The kinds are in checkWidget.
type Widget struct {
	Kind  string  `json:"kind"`
	Size  string  `json:"size"`
	Zone  string  `json:"zone,omitempty"` // clock: a time zone, or empty for the browser's own
	Text  string  `json:"text,omitempty"` // note, or what a countdown is to
	Place string  `json:"place,omitempty"`
	Lat   float64 `json:"lat,omitempty"`
	Lon   float64 `json:"lon,omitempty"`
	Here  bool    `json:"here,omitempty"`  // weather: wherever the browser is, or lat and lon when it won't say
	Date  string  `json:"date,omitempty"`  // countdown
	Span  string  `json:"span,omitempty"`  // progress: year, month or day
	App   int64   `json:"app,omitempty"`   // app
	Color string  `json:"color,omitempty"` // empty for its own
	Stat  string  `json:"stat,omitempty"`  // app: which of its values, or empty for an overview
	Style string  `json:"style,omitempty"` // which of its kind's faces, or empty for the first

	Zones   []string       `json:"zones,omitempty"`   // clock: the time zones of a world clock
	Names   []string       `json:"names,omitempty"`   // clock: what each of them is called
	From    string         `json:"from,omitempty"`    // countdown: when it was started
	Unit    string         `json:"unit,omitempty"`    // tracker: what's counted
	Goal    int            `json:"goal,omitempty"`    // tracker: how many a day
	Log     map[string]int `json:"log,omitempty"`     // tracker: how many on each date
	Minutes int            `json:"minutes,omitempty"` // timer: how long it runs
	Ends    int64          `json:"ends,omitempty"`    // timer: when it's done, in milliseconds, while it runs
	Left    int64          `json:"left,omitempty"`    // timer: milliseconds to go, while it's paused
}

// Layout is how someone arranged their launcher. Apps they haven't placed aren't in it.
// Neither are widgets that show what they can't see: values of apps they can't open, and status unless they manage apps.
func (s *Store) Layout(u *User) ([]Slot, error) {
	userID := u.ID
	open, err := s.AppsFor(u)
	if err != nil {
		return nil, err
	}
	type placed struct {
		Slot
		at int
	}
	var all []placed
	apps, err := s.db.Query(`SELECT slot,folder,app_id,at FROM places WHERE user_id=? ORDER BY slot,spot`, userID)
	if err != nil {
		return nil, err
	}
	defer apps.Close()
	for apps.Next() {
		var p placed
		var app int64
		var at string
		if err := apps.Scan(&p.at, &p.Folder, &app, &at); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(at), &p.At); err != nil {
			return nil, err
		}
		if len(all) == 0 || all[len(all)-1].at != p.at {
			all = append(all, p)
		}
		last := &all[len(all)-1]
		last.Apps = append(last.Apps, app)
	}
	if err := apps.Err(); err != nil {
		return nil, err
	}
	widgets, err := s.db.Query(`SELECT slot,data,at FROM widgets WHERE user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	defer widgets.Close()
	for widgets.Next() {
		p := placed{Slot: Slot{Apps: []int64{}, Widget: &Widget{}}}
		var data, at string
		if err := widgets.Scan(&p.at, &data, &at); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(at), &p.At); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), p.Widget); err != nil {
			return nil, err
		}
		if p.Widget.Kind == "status" && !u.CanApps() ||
			p.Widget.Kind == "app" && !slices.ContainsFunc(open, func(a App) bool { return a.ID == p.Widget.App }) {
			continue
		}
		all = append(all, p)
	}
	slices.SortStableFunc(all, func(a, b placed) int { return cmp.Compare(a.at, b.at) })
	out := make([]Slot, len(all))
	for i, p := range all {
		out[i] = p.Slot
	}
	return out, widgets.Err()
}

// SetLayout replaces the whole arrangement. Apps that no longer exist, or are listed twice, are skipped.
func (s *Store) SetLayout(userID int64, layout []Slot) error {
	return s.tx(func(tx *sql.Tx) error {
		for _, q := range []string{`DELETE FROM places WHERE user_id=?`, `DELETE FROM widgets WHERE user_id=?`} {
			if _, err := tx.Exec(q, userID); err != nil {
				return err
			}
		}
		for slot, p := range layout {
			at := "{}"
			if len(p.At) > 0 {
				b, err := json.Marshal(p.At)
				if err != nil {
					return err
				}
				at = string(b)
			}
			if p.Widget != nil {
				data, err := json.Marshal(p.Widget)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(`INSERT INTO widgets(user_id,slot,data,at) VALUES(?,?,?,?)`, userID, slot, string(data), at); err != nil {
					return err
				}
			}
			for spot, app := range p.Apps {
				if _, err := tx.Exec(`INSERT OR IGNORE INTO places(user_id,app_id,slot,spot,folder,at) SELECT ?,id,?,?,?,? FROM apps WHERE id=? AND (owner IS NULL OR owner=?)`, userID, slot, spot, p.Folder, at, app, userID); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
