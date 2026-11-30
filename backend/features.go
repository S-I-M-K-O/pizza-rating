package main

// Pizzeria details, photos, the want-to-try list and CSV export.

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxPhotoBytes        = 8 << 20
	maxPhotosPerPizzeria = 20
	maxTags              = 8
	maxTagLen            = 24
	maxAddressLen        = 120
	maxHoursLen          = 120
)

var (
	errForbidden    = errors.New("forbidden")
	errTooManyPhoto = inputError(fmt.Sprintf("A pizzeria can have at most %d photos", maxPhotosPerPizzeria))
	photoFileRe     = regexp.MustCompile(`^[0-9a-f]{32}\.(jpg|png|webp)$`)
)

// ---------- store ----------

type detailsInput struct {
	Address string   `json:"address"`
	Price   int      `json:"price"`
	Hours   string   `json:"hours"`
	Tags    []string `json:"tags"`
}

func (in *detailsInput) clean() error {
	in.Address = strings.Join(strings.Fields(in.Address), " ")
	in.Hours = strings.Join(strings.Fields(in.Hours), " ")
	switch {
	case utf8.RuneCountInString(in.Address) > maxAddressLen:
		return inputError(fmt.Sprintf("The address must be at most %d characters", maxAddressLen))
	case utf8.RuneCountInString(in.Hours) > maxHoursLen:
		return inputError(fmt.Sprintf("Opening hours must be at most %d characters", maxHoursLen))
	case in.Price < 0 || in.Price > 3:
		return inputError("Price must be 0 (unknown) to 3")
	}
	var tags []string
	seen := map[string]bool{}
	for _, t := range in.Tags {
		t = strings.ToLower(strings.Join(strings.Fields(t), " "))
		if t == "" || seen[t] {
			continue
		}
		if utf8.RuneCountInString(t) > maxTagLen {
			return inputError(fmt.Sprintf("Tags must be at most %d characters", maxTagLen))
		}
		seen[t] = true
		tags = append(tags, t)
	}
	if len(tags) > maxTags {
		return inputError(fmt.Sprintf("At most %d tags", maxTags))
	}
	in.Tags = tags
	return nil
}

// update runs fn on a copy of the named pizzeria and saves the result; the
// in-memory state only changes after the file was written.
func (s *Store) update(city, name string, fn func(p *Pizzeria) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := pizzeriaKey(city, name)
	next := make([]Pizzeria, len(s.pizzerias))
	copy(next, s.pizzerias)
	for i := range next {
		if next[i].key() != key {
			continue
		}
		p := next[i]
		p.Tags = append([]string(nil), p.Tags...)
		p.Photos = append([]Photo(nil), p.Photos...)
		if err := fn(&p); err != nil {
			return err
		}
		next[i] = p
		if err := writeJSONAtomic(s.path, next); err != nil {
			return err
		}
		s.pizzerias = next
		return nil
	}
	return errNotFound
}

func (s *Store) Exists(city, name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key := pizzeriaKey(city, name)
	for _, p := range s.pizzerias {
		if p.key() == key {
			return true
		}
	}
	return false
}

func (s *Store) UpdateDetails(city, name string, in detailsInput) error {
	return s.update(city, name, func(p *Pizzeria) error {
		p.Address, p.Price, p.Hours, p.Tags = in.Address, in.Price, in.Hours, in.Tags
		return nil
	})
}

func imageExt(b []byte) string {
	switch {
	case len(b) > 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff:
		return "jpg"
	case len(b) > 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}):
		return "png"
	case len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "webp"
	}
	return ""
}

func (s *Store) AddPhoto(city, name, by string, data []byte) (Photo, error) {
	ext := imageExt(data)
	if ext == "" {
		return Photo{}, inputError("Only JPEG, PNG or WebP images are allowed")
	}
	id := randomHex(16)
	photo := Photo{ID: id, File: id + "." + ext, By: by, CreatedAt: nowString()}
	if err := os.MkdirAll(s.photoDir, 0o755); err != nil {
		return Photo{}, err
	}
	path := filepath.Join(s.photoDir, photo.File)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return Photo{}, err
	}
	err := s.update(city, name, func(p *Pizzeria) error {
		if len(p.Photos) >= maxPhotosPerPizzeria {
			return errTooManyPhoto
		}
		p.Photos = append(p.Photos, photo)
		return nil
	})
	if err != nil {
		os.Remove(path)
		return Photo{}, err
	}
	return photo, nil
}

// DeletePhoto removes a photo; only the person who uploaded it (or an admin) may do that.
func (s *Store) DeletePhoto(city, name, id, user string, admin bool) error {
	var removed Photo
	err := s.update(city, name, func(p *Pizzeria) error {
		for i, ph := range p.Photos {
			if ph.ID != id {
				continue
			}
			if !admin && !strings.EqualFold(ph.By, user) {
				return errForbidden
			}
			removed = ph
			p.Photos = append(p.Photos[:i:i], p.Photos[i+1:]...)
			return nil
		}
		return errNotFound
	})
	if err == nil {
		s.removePhotoFile(removed)
	}
	return err
}

func (s *Store) removePhotoFile(ph Photo) {
	if photoFileRe.MatchString(ph.File) {
		if err := os.Remove(filepath.Join(s.photoDir, ph.File)); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("remove photo %s: %v", ph.File, err)
		}
	}
}

// ---------- want-to-try list (stored per user) ----------

func (u *Users) Wishlist(name string) []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if i := indexOfUser(u.file.Users, name); i != -1 {
		return append([]string{}, u.file.Users[i].Wishlist...)
	}
	return []string{}
}

// SetWish adds or removes a pizzeria (by its pizzeriaKey, "city|name") from the user's list.
func (u *Users) SetWish(name, key string, on bool) ([]string, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	i := indexOfUser(u.file.Users, name)
	if i == -1 {
		return nil, errNotFound
	}
	list := make([]string, 0, len(u.file.Users[i].Wishlist)+1)
	for _, w := range u.file.Users[i].Wishlist {
		if w != key {
			list = append(list, w)
		}
	}
	if on {
		list = append(list, key)
	}
	next := usersFile{LegacyImportDone: u.file.LegacyImportDone, Users: append([]User(nil), u.file.Users...)}
	next.Users[i].Wishlist = list
	if err := writeJSONAtomic(u.path, next); err != nil {
		return nil, err
	}
	u.file = next
	return append([]string{}, list...), nil
}

// RenameWishKey updates every list after a rename or merge; newKey "" removes the entry.
func (u *Users) RenameWishKey(oldKey, newKey string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	next := usersFile{LegacyImportDone: u.file.LegacyImportDone, Users: append([]User(nil), u.file.Users...)}
	changed := false
	for i, user := range next.Users {
		var list []string
		for _, w := range user.Wishlist {
			if w == oldKey {
				changed = true
				if newKey == "" || contains(list, newKey) || contains(user.Wishlist, newKey) {
					continue
				}
				w = newKey
			}
			list = append(list, w)
		}
		next.Users[i].Wishlist = list
	}
	if !changed {
		return nil
	}
	if err := writeJSONAtomic(u.path, next); err != nil {
		return err
	}
	u.file = next
	return nil
}

// MigrateWishKeys turns entries from before cities existed ("name") into "city|name".
func (u *Users) MigrateWishKeys(defaultCity string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	next := usersFile{LegacyImportDone: u.file.LegacyImportDone, Users: append([]User(nil), u.file.Users...)}
	changed := false
	for i, user := range next.Users {
		list := make([]string, 0, len(user.Wishlist))
		for _, w := range user.Wishlist {
			if !strings.Contains(w, "|") {
				w = pizzeriaKey(defaultCity, w)
				changed = true
			}
			list = append(list, w)
		}
		next.Users[i].Wishlist = list
	}
	if !changed {
		return nil
	}
	if err := writeJSONAtomic(u.path, next); err != nil {
		return err
	}
	u.file = next
	return nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ---------- admin: rename, merge, delete ----------

// Rename gives a pizzeria a new name (e.g. to fix a typo) in the same city.
func (s *Store) Rename(city, name, newName string) (oldKey, newKey string, err error) {
	newName = formatName(strings.Join(strings.Fields(newName), " "))
	switch {
	case newName == "":
		return "", "", inputError("The new name is required")
	case utf8.RuneCountInString(newName) > maxNameLen:
		return "", "", inputError(fmt.Sprintf("The name must be at most %d characters", maxNameLen))
	}
	if pizzeriaKey(city, name) != pizzeriaKey(city, newName) && s.Exists(city, newName) {
		return "", "", inputError(fmt.Sprintf("%s already exists in %s. Merge the two instead.", newName, formatName(city)))
	}
	err = s.update(city, name, func(p *Pizzeria) error {
		oldKey = p.key()
		p.Name = newName
		newKey = p.key()
		return nil
	})
	return oldKey, newKey, err
}

func ratingTime(r Rating) string {
	if r.UpdatedAt != "" {
		return r.UpdatedAt
	}
	return r.CreatedAt
}

// Merge moves everything from one pizzeria into another (duplicates like "Dominos"
// and "Domino's"). If someone rated both, their more recent rating wins. Details
// missing on the target are taken from the source.
func (s *Store) Merge(city, from, into string) (fromKey, intoKey string, dropped int, err error) {
	if pizzeriaKey(city, from) == pizzeriaKey(city, into) {
		return "", "", 0, inputError("Pick two different pizzerias")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fi, ii := -1, -1
	for i, p := range s.pizzerias {
		switch p.key() {
		case pizzeriaKey(city, from):
			fi = i
		case pizzeriaKey(city, into):
			ii = i
		}
	}
	if fi == -1 || ii == -1 {
		return "", "", 0, errNotFound
	}
	src, dst := s.pizzerias[fi], s.pizzerias[ii]
	ratings := append([]Rating(nil), dst.Ratings...)
	for _, r := range src.Ratings {
		found := false
		for j := range ratings {
			if strings.EqualFold(ratings[j].Reviewer, r.Reviewer) {
				found = true
				dropped++
				if ratingTime(r) > ratingTime(ratings[j]) {
					ratings[j] = r
				}
			}
		}
		if !found {
			ratings = append(ratings, r)
		}
	}
	dst.Ratings = ratings
	dst.Average = average(ratings)
	dst.Photos = append(append([]Photo(nil), dst.Photos...), src.Photos...)
	if dst.Address == "" {
		dst.Address = src.Address
	}
	if dst.Price == 0 {
		dst.Price = src.Price
	}
	if dst.Hours == "" {
		dst.Hours = src.Hours
	}
	for _, t := range src.Tags {
		if !contains(dst.Tags, t) && len(dst.Tags) < maxTags {
			dst.Tags = append(dst.Tags, t)
		}
	}
	if src.CreatedAt != "" && (dst.CreatedAt == "" || src.CreatedAt < dst.CreatedAt) {
		dst.CreatedAt = src.CreatedAt
	}

	next := make([]Pizzeria, 0, len(s.pizzerias)-1)
	for i, p := range s.pizzerias {
		switch i {
		case fi:
			continue
		case ii:
			next = append(next, dst)
		default:
			next = append(next, p)
		}
	}
	if err := writeJSONAtomic(s.path, next); err != nil {
		return "", "", 0, err
	}
	s.pizzerias = next
	return src.key(), dst.key(), dropped, nil
}

// DeletePizzeria removes a pizzeria with all its ratings and photos.
func (s *Store) DeletePizzeria(city, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := pizzeriaKey(city, name)
	next := make([]Pizzeria, 0, len(s.pizzerias))
	var removed *Pizzeria
	for _, p := range s.pizzerias {
		if p.key() == key {
			p := p
			removed = &p
			continue
		}
		next = append(next, p)
	}
	if removed == nil {
		return "", errNotFound
	}
	if err := writeJSONAtomic(s.path, next); err != nil {
		return "", err
	}
	s.pizzerias = next
	for _, ph := range removed.Photos {
		s.removePhotoFile(ph)
	}
	return key, nil
}

// ---------- handlers ----------

func (a *App) writeStoreError(w http.ResponseWriter, err error, what string) {
	var bad inputError
	switch {
	case errors.Is(err, errNotFound):
		writeError(w, http.StatusNotFound, "Pizzeria or photo not found")
	case errors.Is(err, errForbidden):
		writeError(w, http.StatusForbidden, "You can only delete photos you added")
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, bad.Error())
	default:
		log.Printf("%s: %v", what, err)
		writeError(w, http.StatusInternalServerError, "Could not save that")
	}
}

func (a *App) handleUpdateDetails(w http.ResponseWriter, r *http.Request) {
	if a.requireUser(w, r) == "" {
		return
	}
	var in detailsInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		a.writeStoreError(w, err, "details")
		return
	}
	if err := a.store.UpdateDetails(a.city(r), r.URL.Query().Get("name"), in); err != nil {
		a.writeStoreError(w, err, "details")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "details saved"})
}

func (a *App) handleAddPhoto(w http.ResponseWriter, r *http.Request) {
	user := a.requireUser(w, r)
	if user == "" {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPhotoBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "The photo is too large (max 8 MB)")
		return
	}
	photo, err := a.store.AddPhoto(a.city(r), r.URL.Query().Get("pizzeria"), user, data)
	if err != nil {
		a.writeStoreError(w, err, "add photo")
		return
	}
	writeJSON(w, http.StatusCreated, photo)
}

func (a *App) handleDeletePhoto(w http.ResponseWriter, r *http.Request) {
	user := a.requireUser(w, r)
	if user == "" {
		return
	}
	q := r.URL.Query()
	if err := a.store.DeletePhoto(a.city(r), q.Get("pizzeria"), q.Get("id"), user, a.isAdmin(user)); err != nil {
		a.writeStoreError(w, err, "delete photo")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "photo deleted"})
}

func (a *App) handleServePhoto(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	if !photoFileRe.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, filepath.Join(a.store.photoDir, file))
}

func (a *App) handleAdminRename(w http.ResponseWriter, r *http.Request) {
	if a.requireAdmin(w, r) == "" {
		return
	}
	var in struct{ City, Name, NewName string }
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.City == "" {
		in.City = a.store.defaultCity
	}
	oldKey, newKey, err := a.store.Rename(in.City, in.Name, in.NewName)
	if err == nil {
		err = a.users.RenameWishKey(oldKey, newKey)
	}
	if err != nil {
		a.writeStoreError(w, err, "rename")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "renamed"})
}

func (a *App) handleAdminMerge(w http.ResponseWriter, r *http.Request) {
	if a.requireAdmin(w, r) == "" {
		return
	}
	var in struct{ City, From, Into string }
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.City == "" {
		in.City = a.store.defaultCity
	}
	fromKey, intoKey, dropped, err := a.store.Merge(in.City, in.From, in.Into)
	if err == nil {
		err = a.users.RenameWishKey(fromKey, intoKey)
	}
	if err != nil {
		a.writeStoreError(w, err, "merge")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "merged", "duplicateRatings": dropped})
}

func (a *App) handleAdminDelete(w http.ResponseWriter, r *http.Request) {
	if a.requireAdmin(w, r) == "" {
		return
	}
	key, err := a.store.DeletePizzeria(a.city(r), r.URL.Query().Get("name"))
	if err == nil {
		err = a.users.RenameWishKey(key, "")
	}
	if err != nil {
		a.writeStoreError(w, err, "delete pizzeria")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (a *App) handleWish(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := a.requireUser(w, r)
		if user == "" {
			return
		}
		city, pizzeria := a.city(r), r.URL.Query().Get("pizzeria")
		if on && !a.store.Exists(city, pizzeria) {
			writeError(w, http.StatusNotFound, "Pizzeria not found")
			return
		}
		list, err := a.users.SetWish(user, pizzeriaKey(city, pizzeria), on)
		if err != nil {
			a.writeStoreError(w, err, "wishlist")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"wishlist": list})
	}
}

// ---------- CSV export ----------

// csvSafe stops spreadsheet apps from running text that starts like a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func writeCSV(w http.ResponseWriter, filename string, rows [][]string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Write([]byte("\xef\xbb\xbf")) // BOM so Excel reads umlauts correctly
	cw := csv.NewWriter(w)
	cw.WriteAll(rows)
}

func fmtAvg(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

func (a *App) handleExportPizzerias(w http.ResponseWriter, r *http.Request) {
	rows := [][]string{{"pizzeria", "city", "average", "ratings", "address", "price", "hours", "tags", "photos"}}
	for _, p := range a.store.List(r.URL.Query().Get("city")) {
		price := ""
		if p.Price > 0 {
			price = strings.Repeat("€", p.Price)
		}
		rows = append(rows, []string{csvSafe(p.Name), csvSafe(p.City), fmtAvg(p.Average), strconv.Itoa(len(p.Ratings)),
			csvSafe(p.Address), price, csvSafe(p.Hours), csvSafe(strings.Join(p.Tags, " | ")), strconv.Itoa(len(p.Photos))})
	}
	writeCSV(w, "cheesy-critics-pizzerias.csv", rows)
}

func (a *App) handleExportRatings(w http.ResponseWriter, r *http.Request) {
	rows := [][]string{{"pizzeria", "city", "reviewer", "score", "comment", "created_at", "updated_at"}}
	for _, p := range a.store.List(r.URL.Query().Get("city")) {
		for _, rt := range p.Ratings {
			rows = append(rows, []string{csvSafe(p.Name), csvSafe(p.City), csvSafe(rt.Reviewer), strconv.Itoa(rt.Score), csvSafe(rt.Comment), rt.CreatedAt, rt.UpdatedAt})
		}
	}
	writeCSV(w, "cheesy-critics-ratings.csv", rows)
}
