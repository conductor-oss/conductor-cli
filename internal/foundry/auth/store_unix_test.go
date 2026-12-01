//go:build !windows

package auth

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreRejectsSharedPermissionsAndSymlinks(t *testing.T) {
	for _, scenario := range []string{"shared file", "file symlink", "directory symlink"} {
		t.Run(scenario, func(t *testing.T) {
			s := &store{dir: filepath.Join(t.TempDir(), "sessions")}
			path, err := s.write(record{Version: recordVersion, Issuer: issuer, KeyID: "id", Token: "token"})
			if err != nil {
				t.Fatal(err)
			}
			s = unsafeStore(t, s, path, scenario)
			entries, err := s.list()
			if scenario == "directory symlink" {
				if err == nil {
					t.Fatal("listed sessions through a symlinked directory")
				}
			} else if err != nil || len(entries) != 1 || entries[0].Problem == nil || entries[0].Token != "" {
				t.Fatalf("unsafe file usable: %v %#v", err, entries)
			}
			if e := s.lookup(issuer, "id"); e.Problem == nil {
				t.Fatal("looked up unsafe session")
			}
			if _, err = s.write(record{Version: recordVersion, Issuer: issuer, KeyID: "id", Token: "token"}); err == nil {
				t.Fatal("wrote unsafe session")
			}
		})
	}
}

func unsafeStore(t *testing.T, s *store, path, scenario string) *store {
	t.Helper()
	switch scenario {
	case "shared file":
		if err := os.Chmod(path, 0o644); err != nil { //nolint:gosec // Deliberately unsafe permissions to exercise rejection.
			t.Fatal(err)
		}
	case "file symlink":
		target := filepath.Join(s.dir, "other.data")
		if err := os.Rename(path, target); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	case "directory symlink":
		link := filepath.Join(filepath.Dir(s.dir), "link")
		if err := os.Symlink(s.dir, link); err != nil {
			t.Fatal(err)
		}
		s = &store{dir: link}
	}
	return s
}

func TestStoreRepairsOwnSharedDirectory(t *testing.T) {
	s := &store{dir: filepath.Join(t.TempDir(), "sessions")}
	if err := os.MkdirAll(s.dir, 0o755); err != nil { //nolint:gosec // Deliberately shared, as another tool might create it.
		t.Fatal(err)
	}
	if _, err := s.list(); err == nil {
		t.Fatal("read a shared directory")
	}
	if _, err := s.write(record{Version: recordVersion, Issuer: issuer, KeyID: "id", Token: "token"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(s.dir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("directory not repaired: %v", err)
	}
	if entries, err := s.list(); err != nil || len(entries) != 1 || entries[0].Problem != nil {
		t.Fatalf("session unreadable after repair: %v %#v", err, entries)
	}
}

func TestStoreVerifiesFileNames(t *testing.T) {
	s := &store{dir: filepath.Join(t.TempDir(), "sessions")}
	path, err := s.write(record{Version: recordVersion, Issuer: issuer, KeyID: "id", Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	renamed := filepath.Join(s.dir, sessionFile(issuer, "other"))
	if err = os.Rename(path, renamed); err != nil {
		t.Fatal(err)
	}
	e := s.lookup(issuer, "other")
	if e.Problem == nil || e.Token != "" || e.KeyID != "id" {
		t.Fatalf("renamed session accepted: %#v", e)
	}
	for _, data := range []string{"version = 1\nissuer = 'x'\nkey_id = 'y'\ntoken = 'z'\n", "version = 2\nissuer = 'x'\nkey_id = 'y'\ntoken = 'bad token'\n"} {
		if err = os.WriteFile(renamed, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if e = s.read(renamed); e.Problem == nil || e.Token != "" {
			t.Fatalf("accepted %q", data)
		}
	}
}
