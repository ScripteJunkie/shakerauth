package store

import (
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	ErrGroupTaken = errors.New("that group name is taken")
	ErrReserved   = errors.New("that group name is reserved")
	ErrBuiltin    = errors.New("built-in groups can't be changed")
	ErrHasRole    = errors.New("only admins can change someone who has a role")
)

// The two built-in groups. Their members are worked out, never stored.
const (
	everyone = "everyone"
	admins   = "admins"
)

// Group is a set of people that apps can be assigned to. Key is what apps see: it never changes, even if the name does.
type Group struct {
	ID          int64   `json:"id"`
	Key         string  `json:"key"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Builtin     bool    `json:"builtin"`
	People      []int64 `json:"people"`
	Apps        []int64 `json:"apps"`
}

var notKey = regexp.MustCompile(`[^a-z0-9]+`)

func groupKey(name string) string {
	return strings.Trim(notKey.ReplaceAllString(strings.ToLower(name), "-"), "-")
}

// pairs reads two-column rows into lists of the second, grouped by the first.
func pairs(q querier, query string, args ...any) (map[int64][]int64, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]int64{}
	for rows.Next() {
		var a, b int64
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		out[a] = append(out[a], b)
	}
	return out, rows.Err()
}

// list keeps empty lists from becoming null in JSON.
func list(l []int64) []int64 {
	if l == nil {
		return []int64{}
	}
	return l
}

const groupMembers = `SELECT group_id,user_id FROM group_people
	UNION ALL SELECT g.id,u.id FROM groups g, users u WHERE g.key='` + everyone + `' OR (g.key='` + admins + `' AND u.role='admin')
	ORDER BY 1,2`

func (s *Store) Groups() ([]Group, error) {
	people, err := pairs(s.db, groupMembers)
	if err != nil {
		return nil, err
	}
	apps, err := pairs(s.db, `SELECT group_id,app_id FROM app_groups ORDER BY 1,2`)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT id,key,name,description,builtin FROM groups ORDER BY builtin DESC, CASE WHEN builtin THEN id END, name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Group{}
	for rows.Next() {
		var g Group
		if err := rows.Scan(&g.ID, &g.Key, &g.Name, &g.Description, &g.Builtin); err != nil {
			return nil, err
		}
		g.People, g.Apps = list(people[g.ID]), list(apps[g.ID])
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) group(match func(Group) bool) (*Group, error) {
	l, err := s.Groups()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(l, match)
	if i < 0 {
		return nil, ErrNotFound
	}
	return &l[i], nil
}

func (s *Store) Group(id int64) (*Group, error) {
	return s.group(func(g Group) bool { return g.ID == id })
}

func (s *Store) GroupByKey(key string) (*Group, error) {
	return s.group(func(g Group) bool { return g.Key == key })
}

// checkGroupName refuses a name in use, or one that could pass for a built-in group.
func checkGroupName(tx *sql.Tx, id int64, name string) error {
	if k := groupKey(name); k == everyone || k == admins {
		return ErrReserved
	}
	var taken bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM groups WHERE name=? COLLATE NOCASE AND id<>?)`, name, id).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return ErrGroupTaken
	}
	return nil
}

func (s *Store) AddGroup(name, description string) (*Group, error) {
	g := &Group{Name: name, Description: description, People: []int64{}, Apps: []int64{}}
	return g, s.tx(func(tx *sql.Tx) error {
		if err := checkGroupName(tx, 0, name); err != nil {
			return err
		}
		base := groupKey(name)
		if base == "" { // a name with no plain letters or digits
			base = "group"
		}
		// The key can be taken by a group that has since been renamed.
		for n := 1; ; n++ {
			g.Key = base
			if n > 1 {
				g.Key += "-" + strconv.Itoa(n)
			}
			var taken bool
			if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM groups WHERE key=?)`, g.Key).Scan(&taken); err != nil {
				return err
			}
			if !taken {
				break
			}
		}
		r, err := tx.Exec(`INSERT INTO groups(key,name,description,created) VALUES(?,?,?,?)`, g.Key, name, description, now())
		if err != nil {
			return err
		}
		g.ID, err = r.LastInsertId()
		return err
	})
}

// custom fails unless the group exists and isn't built in.
func custom(tx *sql.Tx, id int64) error {
	var builtin bool
	err := tx.QueryRow(`SELECT builtin FROM groups WHERE id=?`, id).Scan(&builtin)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err == nil && builtin {
		return ErrBuiltin
	}
	return err
}

func (s *Store) SaveGroup(id int64, name, description string) error {
	return s.tx(func(tx *sql.Tx) error {
		if err := custom(tx, id); err != nil {
			return err
		}
		if err := checkGroupName(tx, id, name); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE groups SET name=?,description=? WHERE id=?`, name, description, id)
		return err
	})
}

// groupPeople replaces a group's members. With membersOnly, it fails if that would add or remove anyone who has a role.
func groupPeople(tx *sql.Tx, id int64, people []int64, membersOnly bool) error {
	if err := custom(tx, id); err != nil {
		return err
	}
	old, err := pairs(tx, `SELECT group_id,user_id FROM group_people WHERE group_id=?`, id)
	if err != nil {
		return err
	}
	if membersOnly {
		for _, p := range slices.Concat(old[id], people) {
			if slices.Contains(old[id], p) == slices.Contains(people, p) {
				continue
			}
			var role string
			if err := tx.QueryRow(`SELECT role FROM users WHERE id=?`, p).Scan(&role); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if role != "" && role != Member {
				return ErrHasRole
			}
		}
	}
	if _, err := tx.Exec(`DELETE FROM group_people WHERE group_id=?`, id); err != nil {
		return err
	}
	for _, p := range people { // skips anyone deleted in the meantime
		if _, err := tx.Exec(`INSERT OR IGNORE INTO group_people SELECT ?,id FROM users WHERE id=?`, id, p); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SetGroupPeople(id int64, people []int64, membersOnly bool) error {
	return s.tx(func(tx *sql.Tx) error { return groupPeople(tx, id, people, membersOnly) })
}

func (s *Store) RemoveGroup(id int64, membersOnly bool) error {
	return s.tx(func(tx *sql.Tx) error {
		if err := groupPeople(tx, id, nil, membersOnly); err != nil {
			return err
		}
		return one(tx.Exec(`DELETE FROM groups WHERE id=?`, id))
	})
}

// SetGroupApps works for built-in groups too.
func (s *Store) SetGroupApps(id int64, apps []int64) error {
	return s.tx(func(tx *sql.Tx) error {
		var ok bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM groups WHERE id=?)`, id).Scan(&ok); err != nil {
			return err
		} else if !ok {
			return ErrNotFound
		}
		return replace(tx, `DELETE FROM app_groups WHERE group_id=?`, `INSERT OR IGNORE INTO app_groups SELECT id,? FROM apps WHERE id=? AND owner IS NULL`, id, apps)
	})
}

// replace swaps one side's links for a new list. The insert skips anything deleted in the meantime.
func replace(tx *sql.Tx, del, add string, id int64, others []int64) error {
	if _, err := tx.Exec(del, id); err != nil {
		return err
	}
	for _, o := range others {
		if _, err := tx.Exec(add, id, o); err != nil {
			return err
		}
	}
	return nil
}

func personGroups(tx *sql.Tx, userID int64, groups []int64) error {
	return replace(tx, `DELETE FROM group_people WHERE user_id=?`, `INSERT OR IGNORE INTO group_people SELECT id,?1 FROM groups WHERE id=?2 AND builtin=0`, userID, groups)
}

// SetPersonGroups chooses someone's custom groups.
func (s *Store) SetPersonGroups(userID int64, groups []int64) error {
	return s.tx(func(tx *sql.Tx) error { return personGroups(tx, userID, groups) })
}

// GroupKeys lists the custom groups someone is in, as apps see them, plus admins if they are one.
func (s *Store) GroupKeys(u *User) ([]string, error) {
	out := []string{}
	if u.Admin() {
		out = append(out, admins)
	}
	rows, err := s.db.Query(`SELECT key FROM groups JOIN group_people ON group_id=id WHERE user_id=? AND builtin=0 ORDER BY key`, u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}
