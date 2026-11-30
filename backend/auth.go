package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	pinIterations    = 100_000
	maxTokensPerUser = 10 // signed in on up to 10 browsers at once
	// legacyPin is given once to everyone who already had ratings before sign-in
	// existed. It only works until they choose their own PIN, which is forced.
	legacyPin = "0000"
)

// User is one person who can rate. The PIN and the login tokens are only stored as
// hashes, so the users file never contains anything that lets you sign in directly.
type User struct {
	Name          string    `json:"name"`
	Salt          string    `json:"salt"`
	PinHash       string    `json:"pinHash"`
	MustChangePin bool      `json:"mustChangePin,omitempty"`
	Wishlist      []string  `json:"wishlist,omitempty"` // normalized pizzeria names
	TokenHashes   []string  `json:"tokenHashes"`
	CreatedAt     time.Time `json:"createdAt"`
}

// usersFile is the on-disk shape. LegacyImportDone makes the one-time import of
// existing reviewers idempotent: it never runs again once it has run.
type usersFile struct {
	LegacyImportDone bool   `json:"legacyImportDone"`
	Users            []User `json:"users"`
}

var (
	errWrongPin           = errors.New("wrong PIN")
	errPinChangeRequired  = errors.New("pin change required")
	errNewPinSameAsOldPin = inputError("Pick a new PIN that is different from the old one")
)

// inputError is a problem with what the user typed (shown to them as a 400).
type inputError string

func (e inputError) Error() string { return string(e) }

type lockedError struct{ retry time.Duration }

func (e lockedError) Error() string {
	return fmt.Sprintf("Too many wrong PINs. Try again in %ds.", int(e.retry.Seconds()+0.999))
}

type failState struct {
	count int
	until time.Time
}

// Users keeps all accounts in memory and persists them to their own JSON file,
// separate from the ratings, so the ratings file format stays unchanged.
type Users struct {
	mu    sync.Mutex
	path  string
	cfg   AuthConfig
	file  usersFile
	fails map[string]*failState
	now   func() time.Time
}

func NewUsers(path string, cfg AuthConfig) (*Users, error) {
	u := &Users{path: path, cfg: cfg, file: usersFile{Users: []User{}}, fails: map[string]*failState{}, now: time.Now}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return u, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return u, nil
	}
	if err := json.Unmarshal(data, &u.file); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if u.file.Users == nil {
		u.file.Users = []User{}
	}
	return u, nil
}

// ImportLegacy gives every reviewer who already has ratings an account with the
// PIN 0000 that must be changed on first sign-in. It runs once per users file:
// afterwards, names that show up are new people who choose their own PIN.
func (u *Users) ImportLegacy(reviewers []string) (imported int, err error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.file.LegacyImportDone {
		return 0, nil
	}
	next := usersFile{LegacyImportDone: true, Users: append([]User(nil), u.file.Users...)}
	for _, name := range reviewers {
		if name == "" || indexOfUser(next.Users, name) != -1 {
			continue
		}
		user, err := newUser(name, legacyPin, u.now())
		if err != nil {
			return 0, err
		}
		user.MustChangePin = true
		user.TokenHashes = []string{}
		next.Users = append(next.Users, user)
		imported++
	}
	if err := writeJSONAtomic(u.path, next); err != nil {
		return 0, err
	}
	u.file = next
	return imported, nil
}

func indexOfUser(users []User, name string) int {
	for i := range users {
		if strings.EqualFold(users[i].Name, name) {
			return i
		}
	}
	return -1
}

func newUser(name, pin string, now time.Time) (User, error) {
	salt := randomHex(16)
	h, err := hashPin(pin, []byte(salt))
	if err != nil {
		return User{}, err
	}
	return User{Name: name, Salt: salt, PinHash: h, CreatedAt: now.UTC()}, nil
}

func hashPin(pin string, salt []byte) (string, error) {
	key, err := pbkdf2.Key(sha256.New, pin, salt, pinIterations, 32)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(key), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return hex.EncodeToString(b)
}

func (u *Users) validatePin(pin string) error {
	if len(pin) < u.cfg.PinMinLength || len(pin) > u.cfg.PinMaxLength || strings.Trim(pin, "0123456789") != "" {
		return inputError(fmt.Sprintf("The PIN must be %d to %d digits", u.cfg.PinMinLength, u.cfg.PinMaxLength))
	}
	return nil
}

func (u *Users) validateName(name string) error {
	switch {
	case name == "":
		return inputError("Your name is required")
	case utf8.RuneCountInString(name) > maxReviewerLen:
		return inputError(fmt.Sprintf("Your name must be at most %d characters", maxReviewerLen))
	}
	return nil
}

// LoginResult is what a successful sign-in returns.
type LoginResult struct {
	Name       string
	Token      string
	Created    bool
	PinChanged bool
}

// Login signs in an existing user or claims a new name, and returns a fresh token
// (only its hash is stored).
//
// newPin is optional: when given, the user's PIN is changed after the current one
// was verified, and all other tokens are revoked (signed out everywhere else).
// Users who still have the legacy PIN must send a newPin; without one, Login
// returns errPinChangeRequired and no token.
func (u *Users) Login(name, pin, newPin string) (LoginResult, error) {
	name = strings.Join(strings.Fields(name), " ")
	if err := u.validateName(name); err != nil {
		return LoginResult{}, err
	}
	if err := u.validatePin(pin); err != nil {
		return LoginResult{}, err
	}
	if newPin != "" {
		if err := u.validatePin(newPin); err != nil {
			return LoginResult{}, err
		}
		if newPin == legacyPin {
			return LoginResult{}, inputError("0000 can't be your new PIN, pick another one")
		}
	}

	u.mu.Lock()
	defer u.mu.Unlock()

	key := strings.ToLower(name)
	now := u.now()
	if f := u.fails[key]; f != nil && now.Before(f.until) {
		return LoginResult{}, lockedError{retry: f.until.Sub(now)}
	}

	next := usersFile{LegacyImportDone: u.file.LegacyImportDone, Users: append([]User(nil), u.file.Users...)}
	token := randomHex(24)
	res := LoginResult{Token: token}
	idx := indexOfUser(next.Users, name)

	if idx == -1 {
		// A new name: whoever claims it first picks the PIN (newPin wins if both are sent).
		chosen := pin
		if newPin != "" {
			chosen = newPin
		}
		if chosen == legacyPin {
			return LoginResult{}, inputError("0000 is reserved, pick another PIN")
		}
		user, err := newUser(name, chosen, now)
		if err != nil {
			return LoginResult{}, err
		}
		user.TokenHashes = []string{hashToken(token)}
		next.Users = append(next.Users, user)
		idx = len(next.Users) - 1
		res.Created = true
	} else {
		user := next.Users[idx]
		h, err := hashPin(pin, []byte(user.Salt))
		if err != nil {
			return LoginResult{}, err
		}
		if subtle.ConstantTimeCompare([]byte(h), []byte(user.PinHash)) != 1 {
			u.recordFailure(key, now)
			return LoginResult{}, errWrongPin
		}
		delete(u.fails, key)
		if user.MustChangePin && newPin == "" {
			return LoginResult{}, errPinChangeRequired
		}

		if newPin != "" {
			if newPin == pin {
				return LoginResult{}, errNewPinSameAsOldPin
			}
			changed, err := newUser(user.Name, newPin, now)
			if err != nil {
				return LoginResult{}, err
			}
			user.Salt, user.PinHash = changed.Salt, changed.PinHash
			user.MustChangePin = false
			user.TokenHashes = []string{hashToken(token)} // sign out everywhere else
			res.PinChanged = true
		} else {
			tokens := append(append([]string(nil), user.TokenHashes...), hashToken(token))
			if len(tokens) > maxTokensPerUser {
				tokens = tokens[len(tokens)-maxTokensPerUser:]
			}
			user.TokenHashes = tokens
		}
		next.Users[idx] = user
	}

	if err := writeJSONAtomic(u.path, next); err != nil {
		return LoginResult{}, err
	}
	u.file = next
	res.Name = next.Users[idx].Name
	return res, nil
}

func (u *Users) recordFailure(key string, now time.Time) {
	f := u.fails[key]
	if f == nil {
		f = &failState{}
		u.fails[key] = f
	}
	f.count++
	if f.count >= u.cfg.MaxFailedLogins {
		f.count = 0
		f.until = now.Add(time.Duration(u.cfg.LockoutSeconds) * time.Second)
	}
}

// Authenticate returns the user name for a token, or "" if the token is unknown.
// Users who still must change their PIN never hold a token, so no extra check is needed.
func (u *Users) Authenticate(token string) string {
	if token == "" {
		return ""
	}
	h := hashToken(token)
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, user := range u.file.Users {
		for _, t := range user.TokenHashes {
			if subtle.ConstantTimeCompare([]byte(t), []byte(h)) == 1 {
				return user.Name
			}
		}
	}
	return ""
}

// Logout forgets one token (signing out on this browser only).
func (u *Users) Logout(token string) error {
	h := hashToken(token)
	u.mu.Lock()
	defer u.mu.Unlock()
	next := usersFile{LegacyImportDone: u.file.LegacyImportDone, Users: append([]User(nil), u.file.Users...)}
	for i, user := range next.Users {
		kept := make([]string, 0, len(user.TokenHashes))
		for _, t := range user.TokenHashes {
			if t != h {
				kept = append(kept, t)
			}
		}
		if len(kept) != len(user.TokenHashes) {
			user.TokenHashes = kept
			next.Users[i] = user
			if err := writeJSONAtomic(u.path, next); err != nil {
				return err
			}
			u.file = next
			return nil
		}
	}
	return nil
}
