package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type testApp struct {
	*App
	h   http.Handler
	dir string
}

func newTestApp(t *testing.T) *testApp {
	t.Helper()
	dir := t.TempDir()
	cfg := defaultConfig()
	cfg.DataFile = filepath.Join(dir, "data.json")
	cfg.UsersFile = filepath.Join(dir, "users.json")
	cfg.AllowedOrigins = []string{"http://allowed.example"}
	cfg.Admins = []string{"Boss"}
	store, err := NewStore(cfg.DataFile, cfg.DefaultCity)
	if err != nil {
		t.Fatal(err)
	}
	users, err := NewUsers(cfg.UsersFile, cfg.Auth)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{cfg: cfg, store: store, users: users}
	return &testApp{App: app, h: newHandler(app), dir: dir}
}

func (a *testApp) do(method, path, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	return rec
}

func (a *testApp) login(t *testing.T, name, pin string) string {
	t.Helper()
	rec := a.do("POST", "/api/login", `{"name":"`+name+`","pin":"`+pin+`"}`, "")
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("login %s: %d %s", name, rec.Code, rec.Body)
	}
	var out struct{ Token string }
	json.Unmarshal(rec.Body.Bytes(), &out)
	return out.Token
}

// ---------- ratings ----------

func TestValidation(t *testing.T) {
	a := newTestApp(t)
	tok := a.login(t, "A", "1234")
	cases := map[string]string{
		"score too high": `{"pizzeria":"Uno","score":999}`,
		"score too low":  `{"pizzeria":"Uno","score":-5}`,
		"empty name":     `{"pizzeria":"   ","score":3}`,
		"long comment":   `{"pizzeria":"Uno","score":3,"comment":"` + strings.Repeat("x", 501) + `"}`,
		"bad json":       `{`,
		"reviewer field": `{"pizzeria":"Uno","reviewer":"Someone else","score":3}`,
	}
	for name, body := range cases {
		if rec := a.do("POST", "/api/rating", body, tok); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", name, rec.Code)
		}
	}
}

func TestRatingRequiresLogin(t *testing.T) {
	a := newTestApp(t)
	body := `{"pizzeria":"Uno","score":3}`
	if rec := a.do("POST", "/api/rating", body, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: got %d, want 401", rec.Code)
	}
	if rec := a.do("POST", "/api/rating", body, "made-up"); rec.Code != http.StatusUnauthorized {
		t.Errorf("bad token: got %d, want 401", rec.Code)
	}
	if rec := a.do("DELETE", "/api/rating?pizzeria=Uno", "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("delete without token: got %d, want 401", rec.Code)
	}
}

func TestMethodsAndPreflight(t *testing.T) {
	a := newTestApp(t)
	if rec := a.do("GET", "/api/rating", "", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /api/rating: got %d, want 405", rec.Code)
	}
	if rec := a.do("OPTIONS", "/api/rating", "", ""); rec.Code != http.StatusNoContent {
		t.Errorf("OPTIONS: got %d, want 204", rec.Code)
	}
}

func TestCORSOnlyForConfiguredOrigins(t *testing.T) {
	a := newTestApp(t)
	for origin, want := range map[string]string{
		"http://allowed.example": "http://allowed.example",
		"http://evil.example":    "",
	} {
		req := httptest.NewRequest("GET", "/api/pizzerias", nil)
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != want {
			t.Errorf("origin %s: Allow-Origin = %q, want %q", origin, got, want)
		}
	}
}

func TestAddMergeNamesAndUseSignedInName(t *testing.T) {
	a := newTestApp(t)
	ana, ben := a.login(t, "Ana", "1111"), a.login(t, "Ben", "2222")
	if rec := a.do("POST", "/api/rating", `{"pizzeria":"  pizza   d'oro ","score":4}`, ana); rec.Code != http.StatusCreated {
		t.Fatalf("create: got %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("POST", "/api/rating", `{"pizzeria":"PIZZA D'ORO","score":6}`, ben); rec.Code != http.StatusOK {
		t.Fatalf("add: got %d %s", rec.Code, rec.Body)
	}
	list := a.store.List("")
	if len(list) != 1 || list[0].Name != "Pizza D'oro" || list[0].Average != 5 {
		t.Fatalf("unexpected state: %+v", list)
	}
	if list[0].Ratings[0].Reviewer != "Ana" || list[0].Ratings[1].Reviewer != "Ben" {
		t.Fatalf("reviewers should come from the login: %+v", list[0].Ratings)
	}

	reloaded, err := NewStore(a.store.path, "Ulm")
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.List(""); len(got) != 1 || len(got[0].Ratings) != 2 {
		t.Fatalf("reload: %+v", got)
	}
}

func TestRatingAgainUpdatesInsteadOfDuplicating(t *testing.T) {
	a := newTestApp(t)
	tok := a.login(t, "Ana", "1111")
	a.do("POST", "/api/rating", `{"pizzeria":"Uno","score":2,"comment":"meh"}`, tok)
	rec := a.do("POST", "/api/rating", `{"pizzeria":"uno","score":6,"comment":"changed my mind"}`, tok)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "rating updated") {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	p := a.store.List("")[0]
	if len(p.Ratings) != 1 || p.Ratings[0].Score != 6 || p.Average != 6 {
		t.Fatalf("expected one updated rating: %+v", p)
	}
}

func TestDeleteOwnRating(t *testing.T) {
	a := newTestApp(t)
	ana, ben := a.login(t, "Ana", "1111"), a.login(t, "Ben", "2222")
	a.do("POST", "/api/rating", `{"pizzeria":"Uno","score":2}`, ana)
	a.do("POST", "/api/rating", `{"pizzeria":"Uno","score":4}`, ben)

	if rec := a.do("DELETE", "/api/rating?pizzeria=Due", "", ana); rec.Code != http.StatusNotFound {
		t.Errorf("unknown pizzeria: got %d, want 404", rec.Code)
	}
	if rec := a.do("DELETE", "/api/rating?pizzeria=uno", "", ana); rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	p := a.store.List("")[0]
	if len(p.Ratings) != 1 || p.Ratings[0].Reviewer != "Ben" || p.Average != 4 {
		t.Fatalf("only Ana's rating should be gone: %+v", p)
	}
	// last rating gone -> pizzeria gone
	a.do("DELETE", "/api/rating?pizzeria=Uno", "", ben)
	if n := len(a.store.List("")); n != 0 {
		t.Fatalf("empty pizzeria should be removed, have %d", n)
	}
}

func TestConcurrentWrites(t *testing.T) {
	a := newTestApp(t)
	tokens := make([]string, 50)
	for i := range tokens {
		tokens[i] = a.login(t, fmt.Sprintf("User %d", i), "1234")
	}
	var wg sync.WaitGroup
	for _, tok := range tokens {
		wg.Add(1)
		go func(tok string) {
			defer wg.Done()
			a.do("POST", "/api/rating", `{"pizzeria":"Uno","score":3}`, tok)
		}(tok)
	}
	wg.Wait()
	if got := len(a.store.List("")[0].Ratings); got != 50 {
		t.Fatalf("got %d ratings, want 50", got)
	}
}

func TestCorruptFileRefusesToLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, []byte("[{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(path, "Ulm"); err == nil {
		t.Fatal("expected an error for a corrupt data file")
	}
	if _, err := NewUsers(path, defaultConfig().Auth); err == nil {
		t.Fatal("expected an error for a corrupt users file")
	}
}

// ---------- login ----------

func TestLoginClaimsNameAndProtectsIt(t *testing.T) {
	a := newTestApp(t)
	rec := a.do("POST", "/api/login", `{"name":"  Mia ","pin":"1234"}`, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("claim: %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("POST", "/api/login", `{"name":"mia","pin":"9999"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong PIN: got %d, want 401", rec.Code)
	}
	tok := a.login(t, "MIA", "1234")
	rec = a.do("GET", "/api/me", "", tok)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Mia"`) {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
}

func TestPinRules(t *testing.T) {
	a := newTestApp(t)
	for _, pin := range []string{"123", "123456789", "12a4", ""} {
		if rec := a.do("POST", "/api/login", `{"name":"X","pin":"`+pin+`"}`, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("pin %q: got %d, want 400", pin, rec.Code)
		}
	}
}

func TestLockoutAfterWrongPins(t *testing.T) {
	a := newTestApp(t)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	a.users.now = func() time.Time { return now }
	a.login(t, "Ana", "1111")
	for i := 0; i < 5; i++ {
		a.do("POST", "/api/login", `{"name":"Ana","pin":"0000"}`, "")
	}
	if rec := a.do("POST", "/api/login", `{"name":"Ana","pin":"1111"}`, ""); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked: got %d, want 429", rec.Code)
	}
	now = now.Add(31 * time.Second)
	a.login(t, "Ana", "1111")
}

func TestSecretsAreOnlyStoredHashed(t *testing.T) {
	a := newTestApp(t)
	tok := a.login(t, "Ana", "246810")
	raw, err := os.ReadFile(a.cfg.UsersFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "246810") || strings.Contains(string(raw), tok) {
		t.Fatal("users file must not contain the PIN or the token in plain text")
	}
}

func TestLogoutInvalidatesOnlyThatToken(t *testing.T) {
	a := newTestApp(t)
	t1, t2 := a.login(t, "Ana", "1111"), a.login(t, "Ana", "1111")
	if rec := a.do("POST", "/api/logout", "", t1); rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", rec.Code)
	}
	if rec := a.do("GET", "/api/me", "", t1); rec.Code != http.StatusUnauthorized {
		t.Errorf("old token: got %d, want 401", rec.Code)
	}
	if rec := a.do("GET", "/api/me", "", t2); rec.Code != http.StatusOK {
		t.Errorf("other browser: got %d, want 200", rec.Code)
	}
}

// ---------- settings file ----------

func TestLoadConfig(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "nope.json")
	cfg, err := LoadConfig(missing)
	if err != nil || cfg.Addr != ":8080" || cfg.Auth.PinMinLength != 4 {
		t.Fatalf("defaults: %+v %v", cfg, err)
	}

	path := filepath.Join(dir, "config.json")
	os.WriteFile(path, []byte(`{"addr":":9000","auth":{"pinMinLength":6,"pinMaxLength":6,"maxFailedLogins":3,"lockoutSeconds":60}}`), 0o644)
	cfg, err = LoadConfig(path)
	if err != nil || cfg.Addr != ":9000" || cfg.Auth.PinMinLength != 6 || cfg.DataFile != "data/data.json" {
		t.Fatalf("file: %+v %v", cfg, err)
	}

	t.Setenv("ADDR", ":7000")
	if cfg, _ = LoadConfig(path); cfg.Addr != ":7000" {
		t.Fatalf("env override: %s", cfg.Addr)
	}

	os.WriteFile(path, []byte(`{"pinMinLenght":6}`), 0o644)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("typo in a key must be an error")
	}
	os.WriteFile(path, []byte(`{"auth":{"pinMinLength":2,"pinMaxLength":8,"maxFailedLogins":5,"lockoutSeconds":30}}`), 0o644)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("pinMinLength below 4 must be an error")
	}
}

func TestShippedConfigIsValid(t *testing.T) {
	if _, err := LoadConfig("config.json"); err != nil {
		t.Fatalf("backend/config.json: %v", err)
	}
}

func TestSettingsEndpoint(t *testing.T) {
	a := newTestApp(t)
	rec := a.do("GET", "/api/settings", "", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), a.dir) {
		t.Fatalf("settings must work and not leak paths: %d %s", rec.Code, rec.Body)
	}
}

// ---------- takeover of existing reviewers ----------

func loginBody(name, pin, newPin string) string {
	b, _ := json.Marshal(map[string]string{"name": name, "pin": pin, "newPin": newPin})
	return string(b)
}

func TestLegacyReviewersGetDefaultPinOnceAndMustChangeIt(t *testing.T) {
	dir := t.TempDir()
	dataFile := filepath.Join(dir, "data.json")
	os.WriteFile(dataFile, []byte(`[
	  {"name":"Uno","ratings":[{"reviewer":"Mia","score":4,"comment":""},{"reviewer":"JOE","score":2,"comment":""}]},
	  {"name":"Due","ratings":[{"reviewer":"mia","score":5,"comment":""}]}
	]`), 0o644)
	a := newTestApp(t)
	store, err := NewStore(dataFile, "Ulm")
	if err != nil {
		t.Fatal(err)
	}
	a.store = store

	n, err := a.users.ImportLegacy(store.ReviewerNames())
	if err != nil || n != 2 {
		t.Fatalf("import: n=%d err=%v (want Mia + JOE)", n, err)
	}

	// 0000 alone is not enough: no token, must choose a new PIN
	rec := a.do("POST", "/api/login", loginBody("Joe", "0000", ""), "")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "pinChangeRequired") || strings.Contains(rec.Body.String(), "token") {
		t.Fatalf("default PIN must force a change: %d %s", rec.Code, rec.Body)
	}
	// can't keep 0000
	if rec := a.do("POST", "/api/login", loginBody("Joe", "0000", "0000"), ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("new PIN 0000: got %d, want 400", rec.Code)
	}
	rec = a.do("POST", "/api/login", loginBody("Joe", "0000", "4711"), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"JOE"`) {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	var out struct{ Token string }
	json.Unmarshal(rec.Body.Bytes(), &out)

	// rating as JOE updates the existing rating
	a.do("POST", "/api/rating", `{"pizzeria":"uno","score":6}`, out.Token)
	for _, r := range a.store.List("")[0].Ratings {
		if r.Reviewer == "JOE" && r.Score != 6 {
			t.Fatalf("existing rating should be updated: %+v", r)
		}
	}
	if len(a.store.List("")[0].Ratings) != 2 {
		t.Fatal("no duplicate rating expected")
	}

	// 0000 no longer works, the new PIN does
	if rec := a.do("POST", "/api/login", loginBody("Joe", "0000", ""), ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old default PIN: got %d, want 401", rec.Code)
	}
	a.login(t, "Joe", "4711")

	// the import never runs again: reloading the users file keeps everything as is
	again, err := NewUsers(a.cfg.UsersFile, a.cfg.Auth)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := again.ImportLegacy(append(store.ReviewerNames(), "Somebody New")); n != 0 {
		t.Fatalf("second import created %d accounts, want 0", n)
	}
	again.mu.Lock()
	defer again.mu.Unlock()
	if idx := indexOfUser(again.file.Users, "Somebody New"); idx != -1 {
		t.Fatal("names after the takeover must not get the default PIN")
	}
	if u := again.file.Users[indexOfUser(again.file.Users, "JOE")]; u.MustChangePin {
		t.Fatal("JOE already changed the PIN")
	}
}

func TestNewNamesCannotUseDefaultPin(t *testing.T) {
	a := newTestApp(t)
	if rec := a.do("POST", "/api/login", loginBody("Neu", "0000", ""), ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", rec.Code)
	}
}

func TestVoluntaryPinChangeSignsOutOtherBrowsers(t *testing.T) {
	a := newTestApp(t)
	other := a.login(t, "Ana", "1111")
	if rec := a.do("POST", "/api/login", loginBody("Ana", "1111", "1111"), ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("same PIN: got %d, want 400", rec.Code)
	}
	if rec := a.do("POST", "/api/login", loginBody("Ana", "9999", "2222"), ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong current PIN: got %d, want 401", rec.Code)
	}
	rec := a.do("POST", "/api/login", loginBody("Ana", "1111", "2222"), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pinChanged":true`) {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("GET", "/api/me", "", other); rec.Code != http.StatusUnauthorized {
		t.Fatalf("other browser should be signed out, got %d", rec.Code)
	}
	a.login(t, "Ana", "2222")
}

// ---------- details, photos, want-to-try, export ----------

var tinyPNG = append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, make([]byte, 32)...)

func (a *testApp) doBytes(method, path string, body []byte, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	return rec
}

func TestRatingTimestamps(t *testing.T) {
	a := newTestApp(t)
	tok := a.login(t, "Ana", "1111")
	a.do("POST", "/api/rating", `{"pizzeria":"Uno","score":3}`, tok)
	r := a.store.List("")[0].Ratings[0]
	if r.CreatedAt == "" || r.UpdatedAt != "" {
		t.Fatalf("new rating: %+v", r)
	}
	a.do("POST", "/api/rating", `{"pizzeria":"Uno","score":5}`, tok)
	r2 := a.store.List("")[0].Ratings[0]
	if r2.CreatedAt != r.CreatedAt || r2.UpdatedAt == "" {
		t.Fatalf("updated rating keeps createdAt and gets updatedAt: %+v", r2)
	}
}

func TestDetails(t *testing.T) {
	a := newTestApp(t)
	tok := a.login(t, "Ana", "1111")
	a.do("POST", "/api/rating", `{"pizzeria":"Uno","score":3}`, tok)
	body := `{"address":" Hauptstr.  1 ","price":2,"hours":"Mo–Sa 12–22","tags":["Neapolitan","neapolitan"," vegan "]}`
	if rec := a.do("PATCH", "/api/pizzeria?name=uno", body, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("needs sign-in: %d", rec.Code)
	}
	if rec := a.do("PATCH", "/api/pizzeria?name=uno", body, tok); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	p := a.store.List("")[0]
	if p.Address != "Hauptstr. 1" || p.Price != 2 || len(p.Tags) != 2 || p.Tags[0] != "neapolitan" {
		t.Fatalf("details: %+v", p)
	}
	if rec := a.do("PATCH", "/api/pizzeria?name=uno", `{"price":7}`, tok); rec.Code != http.StatusBadRequest {
		t.Errorf("bad price: %d", rec.Code)
	}
	if rec := a.do("PATCH", "/api/pizzeria?name=nope", `{}`, tok); rec.Code != http.StatusNotFound {
		t.Errorf("unknown pizzeria: %d", rec.Code)
	}
}

func TestPhotos(t *testing.T) {
	a := newTestApp(t)
	ana, ben := a.login(t, "Ana", "1111"), a.login(t, "Ben", "2222")
	a.do("POST", "/api/rating", `{"pizzeria":"Uno","score":3}`, ana)

	if rec := a.doBytes("POST", "/api/photos?pizzeria=Uno", []byte("not an image"), ana); rec.Code != http.StatusBadRequest {
		t.Fatalf("non-image: %d", rec.Code)
	}
	rec := a.doBytes("POST", "/api/photos?pizzeria=uno", tinyPNG, ana)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	var ph Photo
	json.Unmarshal(rec.Body.Bytes(), &ph)
	if served := a.do("GET", "/api/photos/"+ph.File, "", ""); served.Code != http.StatusOK || served.Body.Len() != len(tinyPNG) {
		t.Fatalf("serve: %d", served.Code)
	}
	if bad := a.do("GET", "/api/photos/..%2Fdata.json", "", ""); bad.Code != http.StatusNotFound {
		t.Fatalf("traversal: %d", bad.Code)
	}
	if rec := a.do("DELETE", "/api/photos?pizzeria=Uno&id="+ph.ID, "", ben); rec.Code != http.StatusForbidden {
		t.Fatalf("other user deletes: %d", rec.Code)
	}
	if rec := a.do("DELETE", "/api/photos?pizzeria=Uno&id="+ph.ID, "", ana); rec.Code != http.StatusOK {
		t.Fatalf("delete: %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(a.store.photoDir, ph.File)); !os.IsNotExist(err) {
		t.Fatal("photo file should be gone")
	}
	// photos go away with the pizzeria
	rec = a.doBytes("POST", "/api/photos?pizzeria=Uno", tinyPNG, ana)
	json.Unmarshal(rec.Body.Bytes(), &ph)
	a.do("DELETE", "/api/rating?pizzeria=Uno", "", ana)
	if _, err := os.Stat(filepath.Join(a.store.photoDir, ph.File)); !os.IsNotExist(err) {
		t.Fatal("photos of a removed pizzeria should be deleted")
	}
}

func TestWishlist(t *testing.T) {
	a := newTestApp(t)
	ana, ben := a.login(t, "Ana", "1111"), a.login(t, "Ben", "2222")
	a.do("POST", "/api/rating", `{"pizzeria":"Pizza  Uno","score":3}`, ana)
	if rec := a.do("PUT", "/api/wishlist?pizzeria=nope", "", ben); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown pizzeria: %d", rec.Code)
	}
	rec := a.do("PUT", "/api/wishlist?pizzeria=PIZZA%20UNO", "", ben)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ulm|pizza uno"`) {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	if me := a.do("GET", "/api/me", "", ben); !strings.Contains(me.Body.String(), `"ulm|pizza uno"`) {
		t.Fatalf("me: %s", me.Body)
	}
	if me := a.do("GET", "/api/me", "", ana); strings.Contains(me.Body.String(), "pizza uno") {
		t.Fatal("lists are per user")
	}
	rec = a.do("DELETE", "/api/wishlist?pizzeria=Pizza%20Uno", "", ben)
	if !strings.Contains(rec.Body.String(), `"wishlist":[]`) {
		t.Fatalf("remove: %s", rec.Body)
	}
}

func TestCSVExport(t *testing.T) {
	a := newTestApp(t)
	tok := a.login(t, "Ana", "1111")
	a.do("POST", "/api/rating", `{"pizzeria":"=cmd","score":4,"comment":"crispy, \"great\""}`, tok)
	rec := a.do("GET", "/api/export/ratings.csv", "", "")
	body := rec.Body.String()
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") || !strings.Contains(body, `'=cmd`) || !strings.Contains(body, `"crispy, ""great"""`) {
		t.Fatalf("csv: %s", body)
	}
	if rec := a.do("GET", "/api/export/pizzerias.csv", "", ""); !strings.Contains(rec.Body.String(), "'=cmd,Ulm,4.00,1") {
		t.Fatalf("pizzerias csv: %s", rec.Body)
	}
}

// ---------- cities ----------

func TestCities(t *testing.T) {
	a := newTestApp(t)
	tok := a.login(t, "Ana", "1111")
	a.do("POST", "/api/rating", `{"pizzeria":"Dominos","score":3}`, tok) // no city: default (Ulm)
	a.do("POST", "/api/rating", `{"pizzeria":"Dominos","city":"münchen","score":5}`, tok)
	if n := len(a.store.List("")); n != 2 {
		t.Fatalf("same name in two cities = two pizzerias, got %d", n)
	}
	rec := a.do("GET", "/api/pizzerias?city=M%C3%BCnchen", "", "")
	if !strings.Contains(rec.Body.String(), `"city":"München"`) || strings.Contains(rec.Body.String(), `"Ulm"`) {
		t.Fatalf("list per city: %s", rec.Body)
	}
	if rec := a.do("GET", "/api/cities", "", ""); !strings.Contains(rec.Body.String(), `"defaultCity":"Ulm"`) || !strings.Contains(rec.Body.String(), `"München","count":1`) {
		t.Fatalf("cities: %s", rec.Body)
	}
	// wishlist + delete are per city
	a.do("PUT", "/api/wishlist?pizzeria=Dominos&city=M%C3%BCnchen", "", tok)
	if me := a.do("GET", "/api/me", "", tok); !strings.Contains(me.Body.String(), `"münchen|dominos"`) {
		t.Fatalf("wishlist key: %s", me.Body)
	}
	a.do("DELETE", "/api/rating?pizzeria=Dominos&city=M%C3%BCnchen", "", tok)
	if got := a.store.List(""); len(got) != 1 || got[0].City != "Ulm" {
		t.Fatalf("only the München one should be gone: %+v", got)
	}
}

func TestOldDataGetsDefaultCity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	os.WriteFile(path, []byte(`[{"name":"Uno","ratings":[{"reviewer":"A","score":4,"comment":""}],"average":4}]`), 0o644)
	s, err := NewStore(path, "ulm")
	if err != nil || s.List("")[0].City != "Ulm" {
		t.Fatalf("migration: %+v %v", s.List(""), err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"city": "Ulm"`) {
		t.Fatal("city should be saved to the file")
	}
}

func TestOldWishlistEntriesGetDefaultCity(t *testing.T) {
	a := newTestApp(t)
	a.login(t, "Ana", "1111")
	a.users.file.Users[0].Wishlist = []string{"pizza uno"}
	if err := a.users.MigrateWishKeys("Ulm"); err != nil {
		t.Fatal(err)
	}
	if got := a.users.Wishlist("Ana"); len(got) != 1 || got[0] != "ulm|pizza uno" {
		t.Fatalf("got %v", got)
	}
}

// ---------- admin ----------

func TestAdminOnly(t *testing.T) {
	a := newTestApp(t)
	ana := a.login(t, "Ana", "1111")
	a.do("POST", "/api/rating", `{"pizzeria":"Uno","score":3}`, ana)
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/admin/rename", `{"name":"Uno","newName":"Due"}`},
		{"POST", "/api/admin/merge", `{"from":"Uno","into":"Due"}`},
		{"DELETE", "/api/admin/pizzeria?name=Uno", ""},
		{"DELETE", "/api/rating?pizzeria=Uno&reviewer=Someone", ""},
	} {
		if rec := a.do(c.method, c.path, c.body, ana); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s by non-admin: got %d, want 403", c.method, c.path, rec.Code)
		}
	}
	if rec := a.do("GET", "/api/me", "", ana); !strings.Contains(rec.Body.String(), `"isAdmin":false`) {
		t.Errorf("me: %s", rec.Body)
	}
}

func TestAdminRenameMergeDelete(t *testing.T) {
	a := newTestApp(t)
	boss, ana, ben := a.login(t, "boss", "9999"), a.login(t, "Ana", "1111"), a.login(t, "Ben", "2222")
	if rec := a.do("GET", "/api/me", "", boss); !strings.Contains(rec.Body.String(), `"isAdmin":true`) {
		t.Fatalf("me: %s", rec.Body)
	}
	a.do("POST", "/api/rating", `{"pizzeria":"Dominos","score":3}`, ana)
	a.do("POST", "/api/rating", `{"pizzeria":"Domino's","score":5}`, ben)
	a.do("POST", "/api/rating", `{"pizzeria":"Domino's","score":1}`, ana) // Ana rated both, this one is newer
	a.do("PATCH", "/api/pizzeria?name=Domino's", `{"address":"Bahnhofstr. 1","tags":["chain"]}`, ben)
	a.doBytes("POST", "/api/photos?pizzeria=Domino's", tinyPNG, ben)
	a.do("PUT", "/api/wishlist?pizzeria=Domino's", "", ana)

	// rename: typo fix, collision is refused
	if rec := a.do("POST", "/api/admin/rename", `{"name":"Dominos","newName":"domino's"}`, boss); rec.Code != http.StatusBadRequest {
		t.Fatalf("rename onto existing: %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("POST", "/api/admin/rename", `{"name":"Dominos","newName":"dominos pizza"}`, boss); rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}

	// merge "Domino's" into "Dominos Pizza"
	rec := a.do("POST", "/api/admin/merge", `{"from":"Domino's","into":"Dominos Pizza"}`, boss)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"duplicateRatings":1`) {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body)
	}
	list := a.store.List("")
	if len(list) != 1 {
		t.Fatalf("one pizzeria left, got %d", len(list))
	}
	p := list[0]
	if p.Name != "Dominos Pizza" || len(p.Ratings) != 2 || p.Address != "Bahnhofstr. 1" || len(p.Photos) != 1 {
		t.Fatalf("merged: %+v", p)
	}
	for _, r := range p.Ratings {
		if r.Reviewer == "Ana" && r.Score != 1 {
			t.Fatalf("Ana's newer rating should win: %+v", r)
		}
	}
	if got := a.users.Wishlist("Ana"); len(got) != 1 || got[0] != "ulm|dominos pizza" {
		t.Fatalf("wishlist should follow the merge: %v", got)
	}

	// admin removes someone else's rating and photo, then the whole pizzeria
	if rec := a.do("DELETE", "/api/rating?pizzeria=Dominos%20Pizza&reviewer=Ben", "", boss); rec.Code != http.StatusOK {
		t.Fatalf("admin deletes rating: %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("DELETE", "/api/photos?pizzeria=Dominos%20Pizza&id="+p.Photos[0].ID, "", boss); rec.Code != http.StatusOK {
		t.Fatalf("admin deletes photo: %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("DELETE", "/api/admin/pizzeria?name=Dominos%20Pizza", "", boss); rec.Code != http.StatusOK {
		t.Fatalf("delete pizzeria: %d", rec.Code)
	}
	if len(a.store.List("")) != 0 || len(a.users.Wishlist("Ana")) != 0 {
		t.Fatal("pizzeria and wishlist entry should be gone")
	}
}
