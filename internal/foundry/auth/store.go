package auth

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/conductoroauthderiv"
	"github.com/conductor-oss/conductor-cli/internal/foundry/config"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"gopkg.in/yaml.v3"
)

const (
	recordVersion = 2
	// hashDomain separates session file names from any other use of the inputs.
	hashDomain    = "conductor-deployments-session-v2\x00"
	maxRecordSize = 64 << 10
)

// record is the on-disk form of a saved session. Explicit login stores the copied bearer credential in a private file.
type record struct {
	Version     int                  `yaml:"version"`
	Issuer      string               `yaml:"issuer"`
	KeyID       string               `yaml:"key_id"`
	Token       string               `yaml:"token"`
	FoundryURLs map[string]time.Time `yaml:"foundry_urls,omitempty"`
}

func (r record) String() string   { return "session record [REDACTED]" }
func (r record) GoString() string { return r.String() }

// Entry is one file in the sessions directory, usable or not.
type Entry struct {
	File          string
	Issuer, KeyID string
	Token         string
	Expiry        time.Time
	FoundryURLs   map[string]time.Time
	// Problem explains why the file cannot be used. It never quotes file contents.
	Problem error
}

func (e Entry) String() string   { return "session entry [REDACTED]" }
func (e Entry) GoString() string { return e.String() }

type store struct{ dir string }

func newStore(dirs config.Directories) (*store, error) {
	dir, err := dirs.StateDir()
	if err != nil {
		return nil, err
	}
	return &store{dir: filepath.Join(dir, "sessions")}, nil
}

// sessionFile names the file for one issuer and key ID. The hash keeps names
// valid on every filesystem; the contents remain plain YAML.
func sessionFile(issuer, keyID string) string {
	sum := sha256.Sum256([]byte(hashDomain + issuer + "\x00" + keyID))
	return hex.EncodeToString(sum[:]) + ".yaml"
}

func (s *store) path(issuer, keyID string) string {
	return filepath.Join(s.dir, sessionFile(issuer, keyID))
}

// list reads every session file. A missing directory is an empty list.
func (s *store) list() ([]Entry, error) {
	if err := privatePath(s.dir, true); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, stateError("read", err)
	}
	names, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, stateError("read", err)
	}
	var entries []Entry
	for _, name := range names {
		if name.IsDir() || !strings.HasSuffix(name.Name(), ".yaml") {
			continue
		}
		entries = append(entries, s.read(filepath.Join(s.dir, name.Name())))
	}
	slices.SortFunc(entries, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(a.Issuer, b.Issuer), cmp.Compare(a.KeyID, b.KeyID), cmp.Compare(a.File, b.File))
	})
	return entries, nil
}

// lookup reads the one file for an issuer and key ID. A missing file reports
// fs.ErrNotExist as its problem.
func (s *store) lookup(issuer, keyID string) Entry {
	path := s.path(issuer, keyID)
	if err := privatePath(s.dir, true); err != nil {
		return Entry{File: path, Problem: err}
	}
	return s.read(path)
}

func (s *store) read(path string) Entry {
	e := Entry{File: path}
	if err := privatePath(path, false); err != nil {
		e.Problem = err
		return e
	}
	f, err := os.Open(path) //nolint:gosec // The path is inside the user's own sessions directory.
	if err != nil {
		e.Problem = err
		return e
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxRecordSize+1))
	if err != nil {
		e.Problem = err
		return e
	}
	var r record
	// Parser errors can quote the token, so they are not reported.
	if len(data) > maxRecordSize || yaml.Unmarshal(data, &r) != nil || r.Version != recordVersion {
		e.Problem = errors.New("not a session file")
		return e
	}
	e.Issuer, e.KeyID = r.Issuer, r.KeyID
	if filepath.Base(path) != sessionFile(r.Issuer, r.KeyID) {
		e.Problem = errors.New("file name does not match its issuer and key ID")
		return e
	}
	if err = conductoroauthderiv.ValidateToken(r.Token); err != nil {
		e.Problem = err
		return e
	}
	e.Token, e.Expiry, e.FoundryURLs = r.Token, conductoroauthderiv.Expiry(r.Token), r.FoundryURLs
	return e
}

// write replaces the session file for the record's issuer and key ID atomically.
func (s *store) write(r record) (string, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", stateError("create directory for", err)
	}
	if err := secureDir(s.dir); err != nil {
		return "", stateError("secure", err)
	}
	path := s.path(r.Issuer, r.KeyID)
	if err := privatePath(path, false); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", stateError("write", err)
	}
	data, err := yaml.Marshal(r)
	if err != nil {
		return "", fault.New(1, "cannot encode session")
	}
	f, err := os.CreateTemp(s.dir, ".session-*.tmp")
	if err != nil {
		return "", stateError("write", err)
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}()
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err == nil {
		err = f.Close()
	}
	if err == nil {
		err = replaceFile(f.Name(), path)
	}
	if err != nil {
		return "", stateError("write", err)
	}
	return path, nil
}

func (s *store) remove(e Entry) error {
	if err := os.Remove(e.File); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return stateError("remove", err)
	}
	return nil
}

// removeToken deletes a saved session only while it still holds the rejected token.
func (s *store) removeToken(issuer, keyID, token string) {
	if e := s.lookup(issuer, keyID); e.Problem == nil && e.Token == token {
		_ = s.remove(e)
	}
}

func stateError(action string, err error) error {
	return fault.New(5, "cannot "+action+" session state: "+err.Error())
}
