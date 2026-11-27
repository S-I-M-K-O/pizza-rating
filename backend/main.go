package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	minScore        = 1
	maxScore        = 6
	maxNameLen      = 80
	maxCityLen      = 60
	maxReviewerLen  = 40
	maxCommentLen   = 500
	maxRequestBytes = 8 << 10
)

// Rating timestamps are optional: ratings from before they existed have none.
type Rating struct {
	Reviewer  string `json:"reviewer"`
	Score     int    `json:"score"`
	Comment   string `json:"comment"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// Pizzeria details (address, price, …) and photos are optional, so data files
// from before they existed load unchanged.
type Pizzeria struct {
	Name      string   `json:"name"`
	City      string   `json:"city"`
	Ratings   []Rating `json:"ratings"`
	Average   float64  `json:"average"`
	Address   string   `json:"address,omitempty"`
	Price     int      `json:"price,omitempty"` // 1–3 (€ to €€€), 0 = unknown
	Hours     string   `json:"hours,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	Photos    []Photo  `json:"photos,omitempty"`
	CreatedAt string   `json:"createdAt,omitempty"`
}

type Photo struct {
	ID        string `json:"id"`
	File      string `json:"file"`
	By        string `json:"by"`
	CreatedAt string `json:"createdAt"`
}

// timeLayout has a fixed width (microseconds), so timestamps sort correctly as text.
const timeLayout = "2006-01-02T15:04:05.000000Z07:00"

func nowString() string { return time.Now().UTC().Format(timeLayout) }

// ratingInput is what the client sends. The reviewer is not part of it: it is the
// signed-in user, so nobody can rate in someone else's name.
type ratingInput struct {
	Pizzeria string `json:"pizzeria"`
	City     string `json:"city"`
	Score    int    `json:"score"`
	Comment  string `json:"comment"`
}

type saveResult int

const (
	ratingAdded saveResult = iota
	ratingUpdated
	pizzeriaCreated
)

var errNotFound = errors.New("not found")

// Store holds all pizzerias in memory and persists them to a JSON file.
// All access goes through the mutex because net/http serves requests concurrently.
type Store struct {
	mu          sync.RWMutex
	path        string
	defaultCity string // pizzerias from before cities existed belong here
	photoDir    string // uploaded photos live next to the data file, in photos/
	pizzerias   []Pizzeria
}

// NewStore loads the data file. A missing file starts an empty store; an unreadable
// or malformed file is an error, so we never overwrite existing data with an empty list.
func NewStore(path, defaultCity string) (*Store, error) {
	s := &Store{path: path, defaultCity: formatName(defaultCity), photoDir: filepath.Join(filepath.Dir(path), "photos"), pizzerias: []Pizzeria{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(data, &s.pizzerias); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if s.pizzerias == nil {
		s.pizzerias = []Pizzeria{}
	}
	migrated := false
	for i := range s.pizzerias {
		s.pizzerias[i].Average = average(s.pizzerias[i].Ratings)
		if s.pizzerias[i].City == "" {
			s.pizzerias[i].City = s.defaultCity
			migrated = true
		}
	}
	if migrated {
		if err := writeJSONAtomic(path, s.pizzerias); err != nil {
			return nil, fmt.Errorf("save city for existing pizzerias: %w", err)
		}
	}
	return s, nil
}

// pizzeriaKey identifies a pizzeria: the same name can exist in different cities.
func pizzeriaKey(city, name string) string {
	return normalizeName(city) + "|" + normalizeName(name)
}

func (p Pizzeria) key() string { return pizzeriaKey(p.City, p.Name) }

// CityCount is one city with the number of pizzerias in it.
type CityCount struct {
	City  string `json:"city"`
	Count int    `json:"count"`
}

func (s *Store) Cities() []CityCount {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []CityCount
	idx := map[string]int{}
	for _, p := range s.pizzerias {
		k := normalizeName(p.City)
		if i, ok := idx[k]; ok {
			out[i].Count++
			continue
		}
		idx[k] = len(out)
		out = append(out, CityCount{City: p.City, Count: 1})
	}
	return out
}

// List returns a copy of the pizzerias in a city ("" = all cities), safe to use
// without holding the lock.
func (s *Store) List(city string) []Pizzeria {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Pizzeria, 0, len(s.pizzerias))
	for _, p := range s.pizzerias {
		if city != "" && normalizeName(p.City) != normalizeName(city) {
			continue
		}
		p.Ratings = append([]Rating(nil), p.Ratings...)
		p.Tags = append([]string(nil), p.Tags...)
		p.Photos = append([]Photo(nil), p.Photos...)
		out = append(out, p)
	}
	return out
}

// SaveRating stores the reviewer's rating, creating the pizzeria if needed. Each
// person has one rating per pizzeria: rating again replaces the old one in place.
// The in-memory state only changes after the file was written successfully.
func (s *Store) SaveRating(in ratingInput, reviewer string) (saveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := nowString()
	rating := Rating{Reviewer: reviewer, Score: in.Score, Comment: in.Comment, CreatedAt: now}
	result := ratingAdded
	next := make([]Pizzeria, len(s.pizzerias))
	copy(next, s.pizzerias)

	key := pizzeriaKey(in.City, in.Pizzeria)
	idx := -1
	for i := range next {
		if next[i].key() == key {
			idx = i
			break
		}
	}
	if idx == -1 {
		next = append(next, Pizzeria{Name: formatName(in.Pizzeria), City: formatName(in.City), CreatedAt: now})
		idx = len(next) - 1
		result = pizzeriaCreated
	}
	p := next[idx]
	ratings := append([]Rating(nil), p.Ratings...)
	replaced := false
	for i := range ratings {
		if strings.EqualFold(ratings[i].Reviewer, reviewer) {
			rating.CreatedAt, rating.UpdatedAt = ratings[i].CreatedAt, now
			ratings[i] = rating
			replaced = true
			result = ratingUpdated
			break
		}
	}
	if !replaced {
		ratings = append(ratings, rating)
	}
	p.Ratings = ratings
	p.Average = average(p.Ratings)
	next[idx] = p

	if err := writeJSONAtomic(s.path, next); err != nil {
		return 0, err
	}
	s.pizzerias = next
	return result, nil
}

// DeleteRating removes the reviewer's rating. A pizzeria without ratings left is
// removed too, so it doesn't sit on the leaderboard with an average of 0.
func (s *Store) DeleteRating(city, pizzeria, reviewer string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := pizzeriaKey(city, pizzeria)
	next := make([]Pizzeria, 0, len(s.pizzerias))
	found := false
	var removedPhotos []Photo
	for _, p := range s.pizzerias {
		if p.key() != key {
			next = append(next, p)
			continue
		}
		kept := make([]Rating, 0, len(p.Ratings))
		for _, r := range p.Ratings {
			if strings.EqualFold(r.Reviewer, reviewer) {
				found = true
				continue
			}
			kept = append(kept, r)
		}
		if len(kept) > 0 {
			p.Ratings = kept
			p.Average = average(kept)
			next = append(next, p)
		} else {
			removedPhotos = p.Photos
		}
	}
	if !found {
		return errNotFound
	}
	if err := writeJSONAtomic(s.path, next); err != nil {
		return err
	}
	s.pizzerias = next
	for _, ph := range removedPhotos {
		s.removePhotoFile(ph)
	}
	return nil
}

// ReviewerNames returns every distinct reviewer (case-insensitive, first spelling wins).
func (s *Store) ReviewerNames() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]bool{}
	var names []string
	for _, p := range s.pizzerias {
		for _, r := range p.Ratings {
			key := strings.ToLower(strings.Join(strings.Fields(r.Reviewer), " "))
			if key != "" && !seen[key] {
				seen[key] = true
				names = append(names, strings.Join(strings.Fields(r.Reviewer), " "))
			}
		}
	}
	return names
}

func average(rs []Rating) float64 {
	if len(rs) == 0 {
		return 0
	}
	sum := 0
	for _, r := range rs {
		sum += r.Score
	}
	return float64(sum) / float64(len(rs))
}

// writeJSONAtomic writes to a temp file in the same directory and renames it over
// the target, so a crash mid-write can never leave a truncated data file behind.
func writeJSONAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".data-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// normalizeName is the comparison key: case-insensitive, whitespace collapsed.
func normalizeName(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

// formatName collapses whitespace and capitalizes the first letter of each word,
// leaving the rest as typed (so "pizza d'oro" becomes "Pizza D'oro", "da GIGI" keeps "GIGI").
func formatName(name string) string {
	words := strings.Fields(name)
	for i, w := range words {
		r, size := utf8.DecodeRuneInString(w)
		words[i] = string(unicode.ToUpper(r)) + w[size:]
	}
	return strings.Join(words, " ")
}

func cleanText(s string) string {
	return strings.TrimSpace(s)
}

func validate(in *ratingInput) error {
	in.Pizzeria = strings.Join(strings.Fields(in.Pizzeria), " ")
	in.City = strings.Join(strings.Fields(in.City), " ")
	in.Comment = cleanText(in.Comment)

	switch {
	case in.Pizzeria == "":
		return errors.New("Pizzeria name is required")
	case in.City == "":
		return errors.New("City is required")
	case utf8.RuneCountInString(in.City) > maxCityLen:
		return fmt.Errorf("City must be at most %d characters", maxCityLen)
	case utf8.RuneCountInString(in.Pizzeria) > maxNameLen:
		return fmt.Errorf("Pizzeria name must be at most %d characters", maxNameLen)
	case in.Score < minScore || in.Score > maxScore:
		return fmt.Errorf("Score must be between %d and %d", minScore, maxScore)
	case utf8.RuneCountInString(in.Comment) > maxCommentLen:
		return fmt.Errorf("Comment must be at most %d characters", maxCommentLen)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("encode response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// App wires the stores and settings to the HTTP handlers.
type App struct {
	cfg   Config
	store *Store
	users *Users
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// requireUser returns the signed-in user's name, or writes a 401 and returns "".
func (a *App) requireUser(w http.ResponseWriter, r *http.Request) string {
	name := a.users.Authenticate(bearerToken(r))
	if name == "" {
		writeError(w, http.StatusUnauthorized, "Please sign in with your name and PIN")
	}
	return name
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body")
		return false
	}
	return true
}

// city returns the ?city= parameter, or the default city for older clients.
func (a *App) city(r *http.Request) string {
	if c := strings.Join(strings.Fields(r.URL.Query().Get("city")), " "); c != "" {
		return c
	}
	return a.store.defaultCity
}

func (a *App) isAdmin(name string) bool {
	for _, adm := range a.cfg.Admins {
		if strings.EqualFold(strings.TrimSpace(adm), name) {
			return true
		}
	}
	return false
}

// requireAdmin returns the signed-in admin's name, or writes 401/403 and returns "".
func (a *App) requireAdmin(w http.ResponseWriter, r *http.Request) string {
	name := a.requireUser(w, r)
	if name != "" && !a.isAdmin(name) {
		writeError(w, http.StatusForbidden, "Only admins can do that")
		return ""
	}
	return name
}

func (a *App) handleList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.store.List(a.city(r)))
}

func (a *App) handleCities(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"defaultCity": a.store.defaultCity, "cities": a.store.Cities()})
}

// handleSettings exposes the settings the frontend needs (never file paths).
func (a *App) handleSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"minScore":     minScore,
		"maxScore":     maxScore,
		"pinMinLength": a.cfg.Auth.PinMinLength,
		"pinMaxLength": a.cfg.Auth.PinMaxLength,
		"defaultCity":  a.store.defaultCity,
	})
}

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string `json:"name"`
		Pin    string `json:"pin"`
		NewPin string `json:"newPin"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	res, err := a.users.Login(in.Name, in.Pin, in.NewPin)
	var locked lockedError
	var bad inputError
	switch {
	case errors.Is(err, errPinChangeRequired):
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error":             "Welcome back! Your PIN is still the default 0000. Choose your own PIN to continue.",
			"pinChangeRequired": true,
		})
		return
	case errors.Is(err, errWrongPin):
		writeError(w, http.StatusUnauthorized, "That name is already taken and the PIN is wrong")
		return
	case errors.As(err, &locked):
		writeError(w, http.StatusTooManyRequests, locked.Error())
		return
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, bad.Error())
		return
	case err != nil:
		log.Printf("login: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not sign in")
		return
	}
	status := http.StatusOK
	if res.Created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"name": res.Name, "token": res.Token, "created": res.Created, "pinChanged": res.PinChanged})
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	if err := a.users.Logout(bearerToken(r)); err != nil {
		log.Printf("logout: %v", err)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) handleMe(w http.ResponseWriter, r *http.Request) {
	if name := a.requireUser(w, r); name != "" {
		writeJSON(w, http.StatusOK, map[string]any{"name": name, "wishlist": a.users.Wishlist(name), "isAdmin": a.isAdmin(name)})
	}
}

func (a *App) handleRate(w http.ResponseWriter, r *http.Request) {
	reviewer := a.requireUser(w, r)
	if reviewer == "" {
		return
	}
	var in ratingInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.City) == "" {
		in.City = a.store.defaultCity
	}
	if err := validate(&in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	result, err := a.store.SaveRating(in, reviewer)
	if err != nil {
		log.Printf("save rating: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not save the rating")
		return
	}
	switch result {
	case pizzeriaCreated:
		writeJSON(w, http.StatusCreated, map[string]string{"status": "pizzeria created"})
	case ratingUpdated:
		writeJSON(w, http.StatusOK, map[string]string{"status": "rating updated"})
	default:
		writeJSON(w, http.StatusOK, map[string]string{"status": "rating added"})
	}
}

func (a *App) handleDeleteRating(w http.ResponseWriter, r *http.Request) {
	reviewer := a.requireUser(w, r)
	if reviewer == "" {
		return
	}
	pizzeria := strings.TrimSpace(r.URL.Query().Get("pizzeria"))
	if pizzeria == "" {
		writeError(w, http.StatusBadRequest, "Pizzeria name is required")
		return
	}
	// Admins may remove someone else's rating (junk, duplicates) with ?reviewer=.
	if other := strings.TrimSpace(r.URL.Query().Get("reviewer")); other != "" && !strings.EqualFold(other, reviewer) {
		if !a.isAdmin(reviewer) {
			writeError(w, http.StatusForbidden, "You can only delete your own rating")
			return
		}
		reviewer = other
	}
	switch err := a.store.DeleteRating(a.city(r), pizzeria, reviewer); {
	case errors.Is(err, errNotFound):
		writeError(w, http.StatusNotFound, "You have no rating for this pizzeria")
	case err != nil:
		log.Printf("delete rating: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not delete the rating")
	default:
		writeJSON(w, http.StatusOK, map[string]string{"status": "rating deleted"})
	}
}

// withCORS only answers cross-origin requests from origins listed in the settings.
// Same-origin requests (the bundled frontend via nginx) don't need any CORS headers.
func withCORS(allowed []string, next http.Handler) http.Handler {
	ok := map[string]bool{}
	for _, o := range allowed {
		ok[strings.TrimRight(o, "/")] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && ok[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			w.Header().Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func newHandler(a *App) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/pizzerias", a.handleList)
	mux.HandleFunc("GET /api/cities", a.handleCities)
	mux.HandleFunc("POST /api/admin/rename", a.handleAdminRename)
	mux.HandleFunc("POST /api/admin/merge", a.handleAdminMerge)
	mux.HandleFunc("DELETE /api/admin/pizzeria", a.handleAdminDelete)
	mux.HandleFunc("GET /api/settings", a.handleSettings)
	mux.HandleFunc("POST /api/login", a.handleLogin)
	mux.HandleFunc("POST /api/logout", a.handleLogout)
	mux.HandleFunc("GET /api/me", a.handleMe)
	mux.HandleFunc("POST /api/rating", a.handleRate)
	mux.HandleFunc("DELETE /api/rating", a.handleDeleteRating)
	mux.HandleFunc("PATCH /api/pizzeria", a.handleUpdateDetails)
	mux.HandleFunc("POST /api/photos", a.handleAddPhoto)
	mux.HandleFunc("DELETE /api/photos", a.handleDeletePhoto)
	mux.HandleFunc("GET /api/photos/{file}", a.handleServePhoto)
	mux.HandleFunc("PUT /api/wishlist", a.handleWish(true))
	mux.HandleFunc("DELETE /api/wishlist", a.handleWish(false))
	mux.HandleFunc("GET /api/export/pizzerias.csv", a.handleExportPizzerias)
	mux.HandleFunc("GET /api/export/ratings.csv", a.handleExportRatings)
	return withCORS(a.cfg.AllowedOrigins, mux)
}

func main() {
	configPath := os.Getenv("CONFIG_FILE")
	if configPath == "" {
		configPath = "config.json"
	}
	cfg, err := LoadConfig(configPath)
	if err != nil {
		log.Fatalf("refusing to start, settings are invalid: %v", err)
	}

	store, err := NewStore(cfg.DataFile, cfg.DefaultCity)
	if err != nil {
		log.Fatalf("refusing to start, data file is unusable (fix or move it): %v", err)
	}
	users, err := NewUsers(cfg.UsersFile, cfg.Auth)
	if err != nil {
		log.Fatalf("refusing to start, users file is unusable (fix or move it): %v", err)
	}

	// One-time takeover of everyone who rated before sign-in existed (PIN 0000, must change).
	imported, err := users.ImportLegacy(store.ReviewerNames())
	if err != nil {
		log.Fatalf("refusing to start, could not create accounts for existing reviewers: %v", err)
	}
	if imported > 0 {
		log.Printf("Created %d accounts for existing reviewers (PIN 0000, must be changed on first sign-in)", imported)
	}

	if err := users.MigrateWishKeys(store.defaultCity); err != nil {
		log.Fatalf("refusing to start, could not update want-to-try lists: %v", err)
	}

	app := &App{cfg: cfg, store: store, users: users}
	log.Printf("Backend running on %s (settings: %s, data: %s, users: %s)", cfg.Addr, configPath, cfg.DataFile, cfg.UsersFile)
	log.Fatal(http.ListenAndServe(cfg.Addr, newHandler(app)))
}
