package main

import (
	"bufio"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

//go:embed web/*
var files embed.FS

type M = map[string]any
type Credential struct{ User, Password string }
type Secrets struct {
	Kuma, Qbit, Navi, Torr Credential
	Jelly, Library         string
}
type Identity struct{ Salt, Hash string }
type Session struct {
	Role, CSRF string
	Until      time.Time
}
type Config struct {
	Lang, Zone, Theme     string
	Layout, Mobile        []Tile
	Apps                  map[string]Entry
	Categories, Favorites []string
	Intervals, Thresholds map[string]int
	Days, MB              int
	Off                   map[string]bool
}
type Tile struct {
	ID           string
	W, H         int
	Hide, Simple bool
}
type Entry struct {
	Name, Icon, Category, Local, Remote, Monitor string
	PreferRemote, Hidden                         bool
}

func defaults() Config {
	return Config{Lang: "ru", Zone: "Europe/Moscow", Theme: "Classic Blue", Days: 30, MB: 4,
		Favorites:  []string{"jellyfin", "navidrome", "qbittorrent", "torrserver", "seerr", "filebrowser", "cockpit", "kinora"},
		Intervals:  map[string]int{"system": 3, "sensors": 6, "apps": 30, "kuma": 30, "sessions": 30, "navidrome": 1800, "qbittorrent": 15, "jellyfin": 30, "torrserver": 30, "samba": 30, "updates": 21600, "smart": 2700, "tasks": 6, "logs": 15},
		Thresholds: map[string]int{"cpu": 95, "memory": 92, "disk": 90, "temperature": 80, "driveTemp": 55}}
}
func validLink(v string) bool {
	if v == "" {
		return true
	}
	u, e := url.Parse(v)
	return e == nil && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "http" || u.Scheme == "https") && !strings.Contains(v, "\\")
}
func (c Config) valid() bool {
	if strings.ContainsAny(c.Zone, ".\\") || strings.HasPrefix(c.Zone, "/") {
		return false
	}
	if _, err := time.LoadLocation(c.Zone); err != nil || c.Zone == "" || c.Days < 0 || c.Days > 30 || c.MB < 1 || c.MB > 64 || (c.Lang != "ru" && c.Lang != "en") || strings.ContainsAny(c.Lang, "/\\.") {
		return false
	}
	for _, a := range c.Apps {
		if !validLink(a.Local) || !validLink(a.Remote) || len(a.Icon) > 64 || len(a.Name) > 300 {
			return false
		}
	}
	for _, tiles := range [][]Tile{c.Layout, c.Mobile} {
		seen := map[string]bool{}
		for _, t := range tiles {
			if seen[t.ID] || t.W < 1 || t.W > 12 || t.H < 1 || t.H > 8 {
				return false
			}
			seen[t.ID] = true
		}
	}
	for k, min := range map[string]int{"system": 2, "sensors": 5, "tasks": 3, "smart": 1800, "apps": 10, "updates": 3600, "navidrome": 900, "logs": 5, "kuma": 15, "sessions": 10, "qbittorrent": 5, "jellyfin": 10, "torrserver": 10, "samba": 10} {
		if c.Intervals[k] < min || c.Intervals[k] > 86400 {
			return false
		}
	}
	for k := range defaults().Thresholds {
		if c.Thresholds[k] < 1 || c.Thresholds[k] > 120 {
			return false
		}
	}
	return true
}

var cfg atomic.Pointer[Config]
var secret Secrets
var db, authPath, sock, origin string
var users map[string]Identity
var authMu, configMu sync.Mutex
var sessions = map[string]Session{}

const sessionLifetime = 10 * 365 * 24 * time.Hour

func sessionKey(id string) string {
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:])
}

type attempts struct {
	N   int
	End time.Time
}

var attemptsByIP = map[string]attempts{}
var loginSlot = make(chan bool, 1)

func env(k, v string) string {
	if a := os.Getenv("BR_" + k); a != "" {
		return a
	}
	return v
}
func now() int64           { return time.Now().Unix() }
func read(p string) string { b, _ := os.ReadFile(p); return strings.TrimSpace(string(b)) }
func load(p string, v any) error {
	b, e := os.ReadFile(p)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func save(p string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return store(p, b)
}
func store(p string, b []byte) error {
	f, e := os.CreateTemp(filepath.Dir(p), ".write-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	ec := f.Close()
	if e != nil {
		return e
	}
	if ec != nil {
		return ec
	}
	return os.Rename(f.Name(), p)
}
func must(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
func token() string {
	a := make([]byte, 32)
	_, e := rand.Read(a)
	must(e)
	return hex.EncodeToString(a)
}
func hash(p, s string) string {
	b, e := pbkdf2.Key(sha256.New, p, []byte(s), 600000, 32)
	must(e)
	return hex.EncodeToString(b)
}
func audit(role, action, target string, ok bool) {
	log.Printf("audit role=%q action=%q target=%q ok=%t", role, action, target, ok)
}
func out(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, n int) { w.WriteHeader(n); out(w, M{"error": n}) }
func session(r *http.Request) (Session, string) {
	authMu.Lock()
	defer authMu.Unlock()
	c, e := r.Cookie("br")
	if e == nil {
		id := sessionKey(c.Value)
		if s, ok := sessions[id]; ok && time.Now().Before(s.Until) {
			return s, id
		}
	}
	return Session{}, ""
}
func login(w http.ResponseWriter, r *http.Request) {
	var a Credential
	if json.NewDecoder(r.Body).Decode(&a) != nil || len(a.Password) > 1024 {
		fail(w, 400)
		return
	}
	ip := clientIP(r)
	select {
	case loginSlot <- true:
		defer func() { <-loginSlot }()
	default:
		fail(w, 429)
		return
	}
	t := time.Now()
	for k, b := range attemptsByIP {
		if t.After(b.End) {
			delete(attemptsByIP, k)
		}
	}
	x := attemptsByIP[ip]
	if x.N >= 6 {
		fail(w, 429)
		return
	}
	if x.N == 0 {
		x.End = t.Add(5 * time.Minute)
	}
	u, ok := users[a.User]
	if a.User != "admin" {
		ok = false
	}
	h := hash(a.Password, u.Salt)
	if !ok || subtle.ConstantTimeCompare([]byte(h), []byte(u.Hash)) != 1 {
		x.N++
		attemptsByIP[ip] = x
		audit("-", "login", ip, false)
		fail(w, 401)
		return
	}
	delete(attemptsByIP, ip)
	createSession(w, a.User, ip)
}
func clientIP(r *http.Request) string {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if net.ParseIP(ip).IsLoopback() {
		if v := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); net.ParseIP(v) != nil {
			return v
		}
	}
	return ip
}
func createSession(w http.ResponseWriter, role, ip string) {
	authMu.Lock()
	defer authMu.Unlock()
	t := time.Now()
	for k, b := range sessions {
		if t.After(b.Until) {
			delete(sessions, k)
		}
	}
	if len(sessions) >= 64 {
		fail(w, 429)
		return
	}
	sid := token()
	s := Session{role, token(), t.Add(sessionLifetime)}
	id := sessionKey(sid)
	sessions[id] = s
	if save(db+"/sessions.json", sessions) != nil {
		delete(sessions, id)
		fail(w, 500)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "br", Value: sid, Path: "/", HttpOnly: true, Secure: strings.HasPrefix(origin, "https://"), SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLifetime.Seconds()), Expires: s.Until})
	audit(s.Role, "login", ip, true)
	out(w, s)
}

var static http.Handler

func handle(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	remote, _, _ := net.SplitHostPort(r.RemoteAddr)
	remoteIP := net.ParseIP(remote)
	_, trusted, _ := net.ParseCIDR(env("SUBNET", "192.168.1.0/24"))
	if !remoteIP.IsLoopback() && (trusted == nil || !trusted.Contains(remoteIP)) {
		fail(w, 403)
		return
	}
	h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'; connect-src 'self'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	if !strings.HasSuffix(origin, "://"+r.Host) {
		fail(w, 403)
		return
	}
	p := r.URL.Path
	if !strings.HasPrefix(p, "/api/") {
		static.ServeHTTP(w, r)
		return
	}
	post := r.Method == "POST"
	if post {
		if r.Header.Get("Origin") != origin || r.Header.Get("Content-Type") != "application/json" {
			fail(w, 403)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 131072)
		if p == "/api/login" {
			login(w, r)
			return
		}
		if strings.HasPrefix(p, "/api/passkeys/") {
			passkeyHandler(w, r, p)
			return
		}
	} else if r.Method != "GET" {
		fail(w, 405)
		return
	}
	s, id := session(r)
	if id == "" {
		fail(w, 401)
		return
	}
	if post && r.Header.Get("X-CSRF") != s.CSRF {
		fail(w, 403)
		return
	}
	if post && p == "/api/logout" {
		authMu.Lock()
		delete(sessions, id)
		err := save(db+"/sessions.json", sessions)
		authMu.Unlock()
		if err != nil {
			fail(w, 500)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "br", Path: "/", MaxAge: -1, HttpOnly: true, Secure: strings.HasPrefix(origin, "https://"), SameSite: http.SameSiteStrictMode})
		out(w, true)
		return
	}
	if post && p == "/api/password" {
		select {
		case loginSlot <- true:
			defer func() { <-loginSlot }()
		default:
			fail(w, 429)
			return
		}
		var q struct{ Current, New string }
		if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Current) > 1024 || len(q.New) > 1024 || utf8.RuneCountInString(q.New) < 12 {
			fail(w, 400)
			return
		}
		u := users["admin"]
		if subtle.ConstantTimeCompare([]byte(hash(q.Current, u.Salt)), []byte(u.Hash)) != 1 {
			fail(w, 403)
			return
		}
		salt := token()
		next := Identity{salt, hash(q.New, salt)}
		if save(db+"/admin.json", next) != nil {
			fail(w, 500)
			return
		}
		users["admin"] = next
		authMu.Lock()
		for key := range sessions {
			if key != id {
				delete(sessions, key)
			}
		}
		err := save(db+"/sessions.json", sessions)
		authMu.Unlock()
		if err != nil {
			fail(w, 500)
			return
		}
		audit("admin", "password-change", "", true)
		out(w, true)
		return
	}
	if !post {
		switch p {
		case "/api/passkeys":
			passkeyList(w, s.Role)
			return
		case "/api/session":
			out(w, s)
			return
		case "/api/state":
			m := snapshot()
			cacheMu.RLock()
			m["recent"] = append([]Recent{}, recent...)
			cacheMu.RUnlock()
			out(w, m)
			return
		case "/api/events":
			stream(w, r)
			return
		case "/api/tasks":
			out(w, getTasks())
			return
		case "/api/history":
			out(w, series(r.URL.Query().Get("period")))
			return
		}
	}
	if s.Role != "admin" {
		fail(w, 403)
		return
	}
	if !post {
		if p == "/api/logs" {
			logs(w, r)
			return
		}
		fail(w, 404)
		return
	}
	switch p {
	case "/api/config", "/api/reset", "/api/restore":
		configMu.Lock()
		defer configMu.Unlock()
		c := defaults()
		var e error
		if p == "/api/config" {
			e = json.NewDecoder(r.Body).Decode(&c)
		} else if p == "/api/restore" {
			e = load(db+"/backup.json", &c)
		}
		if e != nil || !c.valid() {
			fail(w, 400)
			return
		}
		if c.Theme == "Copper" {
			c.Theme = "Forest"
		}
		if save(db+"/backup.json", cfg.Load()) != nil || save(db+"/config.json", c) != nil {
			fail(w, 500)
			return
		}
		cfg.Store(&c)
		trimHistory()
		audit(s.Role, p, "", true)
		out(w, c)
	case "/api/clear":
		clearNotices()
		out(w, true)
	case "/api/refresh":
		if k := r.URL.Query().Get("id"); (k != "navidrome" && k != "updates") || cfg.Load().Off[k] {
			fail(w, 403)
			return
		}
		select {
		case refresh <- r.URL.Query().Get("id"):
		default:
		}
		out(w, true)
	case "/api/speed":
		if !speedTest() {
			fail(w, 409)
			return
		}
		audit(s.Role, p, "", true)
		out(w, true)
	case "/api/plan", "/api/action":
		action(w, r, s, id)
	default:
		fail(w, 404)
	}
}
func main() {
	db = env("DATA", "/var/lib/backroom")
	authPath = env("AUTH", "/etc/backroom/users.json")
	sock = env("SOCKET", "/run/backroom/control.sock")
	if len(os.Args) > 1 && os.Args[1] == "helper" {
		helper()
		return
	}
	users = map[string]Identity{}
	err := load(authPath, &users)
	if len(os.Args) == 3 && os.Args[1] == "password" {
		role := os.Args[2]
		if role != "admin" {
			log.Fatal("admin")
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Fatal(err)
		}
		b, e := bufio.NewReader(io.LimitReader(os.Stdin, 1026)).ReadString('\n')
		must(e)
		p := strings.TrimRight(b, "\r\n")
		if utf8.RuneCountInString(p) < 12 || len(p) > 1024 {
			log.Fatal("12–1024")
		}
		salt := token()
		users[role] = Identity{salt, hash(p, salt)}
		must(save(authPath, users))
		return
	}
	if os.Geteuid() == 0 {
		log.Fatal("Запуск от root запрещён / root forbidden")
	}
	must(err)
	must(os.MkdirAll(db, 0700))
	if e := load(db+"/sessions.json", &sessions); e != nil && !errors.Is(e, os.ErrNotExist) {
		must(e)
	}
	if sessions == nil {
		sessions = map[string]Session{}
	}
	var override Identity
	if e := load(db+"/admin.json", &override); e == nil {
		users["admin"] = override
	} else if !errors.Is(e, os.ErrNotExist) {
		must(e)
	}
	delete(users, "viewer")
	c := defaults()
	if e := load(db+"/config.json", &c); e != nil && !errors.Is(e, os.ErrNotExist) {
		log.Fatal(e)
	}
	if !c.valid() {
		log.Fatal("config.json")
	}
	if c.Theme == "Copper" {
		c.Theme = "Forest"
		must(save(db+"/config.json", c))
	}
	cfg.Store(&c)
	if e := load(env("SECRETS", "/etc/backroom/services.json"), &secret); e != nil && !errors.Is(e, os.ErrNotExist) {
		log.Fatal(e)
	}
	addr := env("LISTEN", "127.0.0.1:8787")
	host, _, e := net.SplitHostPort(addr)
	must(e)
	ip := net.ParseIP(host)
	if !ip.IsLoopback() && !ip.IsPrivate() {
		log.Fatal("LAN only")
	}
	scheme := "http://"
	if !ip.IsLoopback() {
		if env("TLS", "no") != "yes" {
			log.Fatal("LAN requires TLS")
		}
		scheme = "https://"
	}
	origin = env("ORIGIN", scheme+addr)
	must(initPasskeys())
	sub, e := fs.Sub(files, "web")
	must(e)
	static = http.FileServer(http.FS(sub))
	startCollectors()
	server := &http.Server{Addr: addr, Handler: http.HandlerFunc(handle), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 12 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	fmt.Println("Backroom", addr)
	if !ip.IsLoopback() {
		dir := os.Getenv("CREDENTIALS_DIRECTORY")
		must(server.ListenAndServeTLS(dir+"/tls.crt", dir+"/tls.key"))
		return
	}
	must(server.ListenAndServe())
}
