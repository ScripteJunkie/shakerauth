package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// A database from before groups existed: whoever could open an app still can, and nobody else.
func TestMigrationKeepsAccess(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "shakerauth.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append(migrations[:4:4], `PRAGMA user_version=4`, `
INSERT INTO users(id,handle,username,name,is_admin,password_hash,created) VALUES
  (1,'a','ada','Ada',1,'x',1),(2,'b','bob','Bob',0,'x',1),(3,'c','cat','Cat',0,'x',1),(4,'d','dan','Dan',1,'x',1);
INSERT INTO apps(id,name,url,icon,restricted,created) VALUES (1,'Open','u','i',0,1),(2,'Bobs','u','i',1,1),(3,'Private','u','i',1,1);
INSERT INTO app_people VALUES (1,2),(2,2),(2,4);
INSERT INTO clients VALUES (2,'bobs','h','[]',1);
INSERT INTO sessions VALUES ('t',2,1,1,'','');`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// The old rule, asked of the old database.
	before := map[string]bool{}
	for u := 1; u <= 4; u++ {
		for a := 1; a <= 3; a++ {
			var ok bool
			if err := db.QueryRow(`SELECT (SELECT is_admin FROM users WHERE id=?1) OR EXISTS(SELECT 1 FROM apps WHERE id=?2 AND (restricted=0 OR EXISTS(SELECT 1 FROM app_people WHERE app_id=apps.id AND user_id=?1)))`, u, a).Scan(&ok); err != nil {
				t.Fatal(err)
			}
			before[fmt.Sprint(u, a)] = ok
		}
	}
	db.Close()

	for range 2 { // opening it again changes nothing
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		for id := int64(1); id <= 4; id++ {
			u, err := s.UserByID(id)
			if err != nil {
				t.Fatal(err)
			}
			if want := map[bool]string{true: Admin, false: Member}[id == 1 || id == 4]; u.Role != want {
				t.Errorf("%s: role %q, want %q", u.Name, u.Role, want)
			}
			for a := int64(1); a <= 3; a++ {
				if got, err := s.CanOpen(u, a); err != nil || got != before[fmt.Sprint(id, a)] {
					t.Errorf("%s and app %d: %v, was %v (%v)", u.Name, a, got, !got, err)
				}
			}
		}
		l, err := s.AllApps()
		if err != nil {
			t.Fatal(err)
		}
		// Bobs, Open, Private. The leftover row on an open app is gone.
		if got := fmt.Sprint(l[0].Groups, l[0].People, " "+l[0].SSO+" ", l[1].Groups, l[1].People, l[2].Groups, l[2].People); got != "[2] [2 4] oidc [1] [] [2] []" {
			t.Errorf("assignments: %s", got)
		}
		var sessions int
		if err := s.db.QueryRow(`SELECT count(*) FROM sessions`).Scan(&sessions); err != nil || sessions != 1 {
			t.Errorf("sessions: %d %v", sessions, err)
		}
		s.Close()
	}

	// One copy from before, still at the old version. Opening an up-to-date database made no more.
	copies, err := filepath.Glob(filepath.Join(dir, "backups", "database-v4-*.db"))
	if err != nil || len(copies) != 1 {
		t.Fatalf("backups: %v %v", copies, err)
	}
	if i, err := os.Stat(copies[0]); err != nil || i.Mode().Perm() != 0o600 {
		t.Errorf("backup mode: %v %v", i.Mode(), err)
	}
	old, err := sql.Open("sqlite", copies[0])
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var v, admins int
	if err := old.QueryRow(`SELECT (SELECT user_version FROM pragma_user_version), (SELECT count(*) FROM users WHERE is_admin=1)`).Scan(&v, &admins); err != nil || v != 4 || admins != 2 {
		t.Errorf("backup: version %d, %d admins, %v", v, admins, err)
	}
}

// An older build must not touch a database from a newer one, and a new database needs no backup.
func TestNewerDatabaseRefused(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "backups")); !os.IsNotExist(err) {
		t.Errorf("a new database was backed up: %v", err)
	}
	if _, err := s.db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, len(migrations)+1)); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err := Open(dir); err == nil {
		s.Close()
		t.Error("opened a database from a newer version")
	}
}

// Layouts from before tiles had places keep their order, and can be given places.
func TestMigrationKeepsLayout(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "shakerauth.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append(migrations[:8:8], `PRAGMA user_version=8`, `
INSERT INTO users(id,handle,username,name,role,password_hash,created) VALUES (1,'a','ada','Ada','admin','x',1);
INSERT INTO apps(id,name,url,icon,created) VALUES (1,'One','u','i',1),(2,'Two','u','i',1),(3,'Three','u','i',1);
INSERT INTO places(user_id,app_id,slot,spot,folder) VALUES (1,2,0,0,''),(1,3,2,0,'Lab'),(1,1,2,1,'Lab');
INSERT INTO widgets(user_id,slot,data) VALUES (1,1,'{"kind":"moon","size":"small"}');`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	l, err := s.Layout(&User{ID: 1})
	if err != nil || len(l) != 3 || l[0].Apps[0] != 2 || l[1].Widget == nil || l[2].Folder != "Lab" || len(l[2].Apps) != 2 || len(l[0].At)+len(l[1].At)+len(l[2].At) != 0 {
		t.Fatalf("layout: %+v %v", l, err)
	}
	l[1].At, l[2].At = map[string][2]int{"cards4": {1, 2}}, map[string][2]int{"icons7": {3, 4}}
	if err := s.SetLayout(1, l); err != nil {
		t.Fatal(err)
	}
	if l, err = s.Layout(&User{ID: 1}); err != nil || l[1].At["cards4"] != [2]int{1, 2} || l[2].At["icons7"] != [2]int{3, 4} {
		t.Fatalf("places: %+v %v", l, err)
	}
}

// Email and phone numbers start empty, and links handed out before the upgrade still work.
func TestMigrationAddsContact(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "shakerauth.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append(migrations[:8:8], `PRAGMA user_version=8`, `
INSERT INTO users(id,handle,username,name,role,password_hash,totp_secret,created) VALUES (1,'a','ada','Ada','admin','x','s',1),(2,'b','bob','Bob','member','','',1);
INSERT INTO recovery VALUES ('`+hashToken("t")+`',2,99999999999);`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	u, err := s.UserByID(1)
	if err != nil || !u.HasCode() || u.Email != (Contact{}) || u.Phone != (Contact{}) || u.Nickname != "" {
		t.Fatalf("got %+v %v", u, err)
	}
	if id, err := s.UseRecovery("t"); err != nil || id != 2 {
		t.Fatalf("got %d %v", id, err)
	}
}

// One name becomes two at the first space.
func TestMigrationSplitsNames(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "shakerauth.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append(migrations[:10:10], `PRAGMA user_version=10`, `
INSERT INTO users(id,handle,username,name,created) VALUES (1,'a','a','Ada',1),(2,'b','b','Ada Lovelace',1),(3,'c','c',' José  de la Cruz ',1),(4,'d','d','李 小龙',1);`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i, want := range []FullName{{"Ada", ""}, {"Ada", "Lovelace"}, {"José", "de la Cruz"}, {"李", "小龙"}} {
		if u, err := s.UserByID(int64(i + 1)); err != nil || u.FullName != want {
			t.Errorf("%d: got %+v %v", i+1, u, err)
		}
	}
}

// Only photos stay dimmed.
func TestMigrationClearsDim(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "shakerauth.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append(migrations[:11:11], `PRAGMA user_version=11`, `
INSERT INTO users(id,handle,username,name,created,prefs) VALUES (1,'a','a','A',1,'{"wallpaper":"dunes","dim":0.14,"size":80}'),(2,'b','b','B',1,'{"wallpaper":"lake","dim":0.2}'),(3,'c','c','C',1,'{}');`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i, want := range []string{`{"wallpaper":"dunes","dim":0,"size":80}`, `{"wallpaper":"lake","dim":0.2}`, `{}`} {
		if u, err := s.UserByID(int64(i + 1)); err != nil || string(u.Prefs) != want {
			t.Errorf("%d: got %s %v", i+1, u.Prefs, err)
		}
	}
}

// People who already had a second step start without backup codes, and nothing else about them changes.
func TestMigrationAddsLinksAndBackupCodes(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "shakerauth.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append(migrations[:12:12], `PRAGMA user_version=12`, `
INSERT INTO users(id,handle,username,name,first_name,created,password_hash,totp_secret,prefs) VALUES (1,'a','ada','Ada','Ada',1,'h','T','{"wallpaper":"lake"}');`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	u, err := s.UserByID(1)
	if err != nil || u.BackupCodes != 0 || !u.HasCode() || string(u.Prefs) != `{"wallpaper":"lake"}` {
		t.Fatalf("got %+v %v", u, err)
	}
	if err := s.SetBackupCodes(1, []string{"A", "B"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddLink(1, Google, "g", "ada@gmail.example"); err != nil {
		t.Fatal(err)
	}
	if u, err = s.UserByLink(Google, "g"); err != nil || u.ID != 1 || u.BackupCodes != 2 {
		t.Fatalf("got %+v %v", u, err)
	}
}

func TestMigrationRemovesPet(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "shakerauth.db"))
	if err != nil {
		t.Fatal(err)
	}
	n := len(migrations) - 1
	for _, q := range append(migrations[:n:n], fmt.Sprintf(`PRAGMA user_version=%d`, n), `INSERT INTO users(id,handle,username,name,first_name,created) VALUES (1,'a','ada','Ada','Ada',1);
INSERT INTO widgets(user_id,slot,data) VALUES (1,0,'{"kind":"pet","size":"medium","text":"Tom","color":"blue"}'),(1,1,'{"kind":"note","size":"small","text":"pet"}');`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	l, err := s.Layout(&User{ID: 1})
	if err != nil || len(l) != 1 || l[0].Widget.Text != "pet" {
		t.Fatalf("got %+v %v", l, err)
	}
}
