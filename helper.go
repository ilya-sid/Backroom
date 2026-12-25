package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type App struct {
	ID, Name, Kind, State, Group, Version, Project, Local, Remote, Category, Key string
	Port                                                                         int
	PID                                                                          int64
	User                                                                         string
	RAM, Age                                                                     int64
	CPU                                                                          float64
	Control, Remove, Purge                                                       bool
	Paths                                                                        []string
}
type Request struct {
	Op, ID, Key, Name, Ticket string
	PID, Start                int64
	Full                      bool
}
type Container struct {
	Id, Image, State, Status string
	Names                    []string
	Labels                   map[string]string
	Ports                    []struct {
		PublicPort int
		Type, IP   string
	}
	Mounts []struct{ Type, Name, Source, Destination string }
}

var validID = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,100}$")
var allowed = map[string]string{
	"jellyfin": "docker", "seerr": "docker", "prowlarr": "docker", "qbittorrent": "docker", "sonarr": "docker", "radarr": "docker", "open-webui": "docker", "searxng": "docker", "soulsync-webui": "docker", "slskd": "docker", "opengym-web-1": "docker", "uptime-kuma": "docker", "flaresolverr": "docker",
	"navidrome": "systemd", "torrserver": "systemd", "newsfeed": "systemd", "iphones-delivery": "systemd", "iphones-home": "systemd", "kinora": "user", "filebrowser": "user",
}
var helperLock sync.Mutex
var docker = &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", "/var/run/docker.sock")
}}}

func engine(method, path string) ([]byte, bool) {
	r, e := http.NewRequest(method, "http://docker/v1.45/containers/"+path, nil)
	if e != nil {
		return nil, false
	}
	res, e := docker.Do(r)
	if e != nil {
		return nil, false
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return b, e == nil && res.StatusCode >= 200 && res.StatusCode < 300
}

type limited struct{ bytes.Buffer }

func (b *limited) Write(x []byte) (int, error) {
	if b.Len() > 1024*1024 {
		return 0, io.ErrShortBuffer
	}
	return b.Buffer.Write(x)
}
func cmd(bin string, args ...string) (string, bool) {
	limit := 25 * time.Second
	if bin == "/usr/bin/speedtest-cli" {
		limit = 85 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	c := exec.CommandContext(ctx, bin, args...)
	c.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C.UTF-8", "SYSTEMD_PAGER=cat"}
	var b limited
	c.Stdout = &b
	if bin == "/usr/bin/docker" {
		c.Stderr = &b
	}
	e := c.Run()
	return b.String(), e == nil
}
func units(user bool, args ...string) (string, bool) {
	if user {
		return cmd("/usr/sbin/runuser", append([]string{"-u", env("USER_NAME", "backroom"), "--", "/usr/bin/env", "XDG_RUNTIME_DIR=" + env("USER_RUNTIME", "/run/user/0"), "/usr/bin/systemctl", "--user"}, args...)...)
	}
	return cmd("/usr/bin/systemctl", args...)
}
func services(user bool) []App {
	dir, kind := "/etc/systemd/system", "systemd"
	names := []string{"torrserver.service", "smbd.service", "cockpit.socket", "caddy.service", "ssh.service"}
	if user {
		dir = env("USER_HOME", "/nonexistent") + "/.config/systemd/user"
		kind = "user"
		names = nil
	}
	paths := glob(dir + "/*.service")
	if user {
		paths = append(paths, glob(env("USER_HOME", "/nonexistent")+"/.local/share/systemd/user/*.service")...)
	}
	for _, p := range paths {
		if f, e := os.Lstat(p); e == nil && f.Mode().IsRegular() && validID.MatchString(f.Name()) {
			names = append(names, f.Name())
		}
	}
	if len(names) == 0 {
		return nil
	}
	data, _ := units(user, append([]string{"show", "--property=Id,ActiveState,ControlGroup,ActiveEnterTimestampMonotonic,Type,FragmentPath,MainPID", "--"}, names...)...)
	var apps []App
	up := uptime()
	for _, part := range strings.Split(data, "\n\n") {
		m := map[string]string{}
		for _, line := range strings.Split(part, "\n") {
			k, v, _ := strings.Cut(line, "=")
			m[k] = v
		}
		id := strings.TrimSuffix(strings.TrimSuffix(m["Id"], ".service"), ".socket")
		if !validID.MatchString(id) || m["Type"] == "oneshot" || m["FragmentPath"] == "" || strings.HasPrefix(id, "backroom") {
			continue
		}
		a := App{ID: id, Name: id, Key: m["Id"], Kind: kind, Group: filepath.Base(m["ControlGroup"]), State: m["ActiveState"], Control: allowed[id] == kind, Paths: []string{m["FragmentPath"]}}
		if strings.HasPrefix(m["FragmentPath"], "/usr/lib/") {
			a.Kind = "Debian · systemd"
			a.Control = false
		}
		a.PID = num(m["MainPID"])
		if a.State == "active" {
			a.Age = max(0, up-num(m["ActiveEnterTimestampMonotonic"])/1e6)
		}
		apps = append(apps, a)
	}
	return apps
}
func containers() []App {
	b, ok := engine("GET", "json?all=1")
	var list []Container
	if !ok || json.Unmarshal(b, &list) != nil {
		return nil
	}
	used := map[string]int{}
	for _, c := range list {
		for _, m := range c.Mounts {
			used[m.Name]++
		}
	}
	var apps []App
	for _, c := range list {
		if len(c.Names) == 0 || len(c.Id) != 64 || !validID.MatchString(c.Id) {
			continue
		}
		id := strings.TrimPrefix(c.Names[0], "/")
		if !validID.MatchString(id) {
			continue
		}
		a := App{ID: id, Name: id, Key: c.Id, Kind: "docker", State: c.State, Version: c.Image, Group: "docker-" + c.Id + ".scope", Project: c.Labels["com.docker.compose.project"], Control: allowed[id] == "docker"}
		if a.Project != "" {
			a.Kind = "Docker Compose"
		}
		if strings.Contains(c.Status, "(unhealthy)") {
			a.State = "unhealthy"
		}
		for _, p := range c.Ports {
			if p.Type == "tcp" && p.PublicPort > 0 && (a.Port == 0 || p.PublicPort < a.Port) && p.IP != "127.0.0.1" {
				a.Port = p.PublicPort
			}
		}
		// Deletion requires prior opt-in at provisioning and an explicit policy entry.
		a.Remove = (strings.HasPrefix(id, "br-app-") || strings.HasPrefix(id, "br-test-")) && a.Project == "" && c.Labels["backroom.disposable"] == "true" && a.Control
		a.Purge = a.Remove
		for _, m := range c.Mounts {
			a.Paths = append(a.Paths, m.Source+" → "+m.Destination)
			if m.Type != "volume" || len(m.Name) != 64 || used[m.Name] != 1 {
				a.Purge = false
			}
		}
		apps = append(apps, a)
	}
	return apps
}
func inventory() []App {
	a := append(containers(), services(false)...)
	a = append(a, services(true)...)
	sort.SliceStable(a, func(i, j int) bool { return a[i].ID < a[j].ID })
	for i := range a {
		if i > 0 && a[i-1].ID == a[i].ID || i+1 < len(a) && a[i+1].ID == a[i].ID {
			a[i].Control = false
			a[i].Remove = false
			a[i].Purge = false
		}
	}
	return a
}
func perform(q Request) (any, bool) {
	switch q.Op {
	case "apps":
		return inventory(), true
	case "library":
		b, ok := cmd("/usr/sbin/runuser", "-u", "navidrome", "--", "/usr/bin/python3", "-I", "-c", `import sqlite3,json
db=sqlite3.connect("file:/var/lib/navidrome/navidrome.db?mode=ro",uri=True,timeout=3)
db.execute("pragma query_only=ON")
n,s=db.execute("select count(*),coalesce(sum(size),0) from media_file where missing=0").fetchone()
print(json.dumps(dict(Tracks=n,Size=s)))`)
		var totals struct{ Tracks, Size int64 }
		if !ok || json.Unmarshal([]byte(b), &totals) != nil {
			return nil, false
		}
		return totals, true
	case "smart":
		m := map[string]Smart{}
		for _, p := range devices() {
			id := filepath.Base(p)
			b, _ := cmd("/usr/sbin/smartctl", "-n", "standby", "-j", "-HA", "/dev/"+id)
			var v struct {
				SmartStatus struct{ Passed *bool } `json:"smart_status"`
				Temperature struct{ Current *int }
			}
			if json.Unmarshal([]byte(b), &v) == nil {
				m[id] = Smart{v.Temperature.Current, v.SmartStatus.Passed}
			}
		}
		return m, true
	case "samba":
		return samba()
	case "kill":
		fd, err := unix.PidfdOpen(int(q.PID), 0)
		if err != nil {
			return nil, false
		}
		defer unix.Close(fd)
		a, _ := process(q.PID)
		if !killable(a) || a.Start != q.Start || a.Name != q.Name {
			return nil, false
		}
		return true, unix.PidfdSendSignal(fd, syscall.SIGTERM, nil, 0) == nil
	case "reboot", "poweroff", "restart-panel":
		if env("POWER", "no") != "yes" {
			return nil, false
		}
		args := []string{"--no-block", q.Op}
		if q.Op == "restart-panel" {
			args = []string{"--no-block", "restart", "backroom.service"}
		}
		_, ok := units(false, args...)
		return ok, ok
	case "logs", "plan", "start", "stop", "restart", "remove":
	default:
		return nil, false
	}
	if !validID.MatchString(q.ID) {
		return nil, false
	}
	if q.ID == "journal" && q.Op == "logs" {
		return journal("")
	}
	for _, a := range inventory() {
		if a.ID != q.ID || q.Key != "" && q.Key != a.Key {
			continue
		}
		isDocker := len(a.Key) == 64 && strings.HasPrefix(a.Group, "docker-")
		if q.Op == "logs" {
			if isDocker {
				return logLines(cmd("/usr/bin/docker", "logs", "--tail", "120", "--timestamps", a.Key))
			}
			if a.Kind == "user" {
				return logLines(cmd("/usr/bin/journalctl", "--no-pager", "-o", "short-iso", "-n", "120", "_SYSTEMD_USER_UNIT="+a.Key, "_UID=1000"))
			}
			return journal(a.Key)
		}
		if q.Op == "plan" {
			return a, true
		}
		if !a.Control || a.Key != q.Key {
			return nil, false
		}
		if q.Op == "remove" {
			if !isDocker || !a.Remove || q.Full && (!a.Purge || q.Name != a.ID) {
				return nil, false
			}
			if a.State == "running" || a.State == "unhealthy" {
				if _, ok := engine("POST", a.Key+"/stop?t=10"); !ok {
					return nil, false
				}
			}
			_, ok := engine("DELETE", a.Key+"?v="+strconv.FormatBool(q.Full))
			return ok, ok
		}
		if isDocker {
			_, ok := engine("POST", a.Key+"/"+q.Op)
			return ok, ok
		}
		_, ok := units(a.Kind == "user", q.Op, "--", a.Key)
		return ok, ok
	}
	return nil, false
}
func journal(unit string) (any, bool) {
	a := []string{"--no-pager", "-n", "120", "-o", "short-iso", "--priority=0..6"}
	if unit != "" {
		a = append(a, "-u", unit)
	}
	return logLines(cmd("/usr/bin/journalctl", a...))
}

var sensitive = regexp.MustCompile("(?i)(passw|authorization|cookie|secret|key[=: ]|token|apikey|bearer|auth=|https?://[^ ]*[?@]|[a-z0-9_-]{32,})")

func logLines(data string, ok bool) (any, bool) {
	var list []string
	for _, line := range strings.Split(data, "\n") {
		if line != "" && !sensitive.MatchString(line) {
			list = append(list, string([]rune(line)[:min(600, len([]rune(line)))]))
		}
	}
	return list, ok
}
func helper() {
	var ids []string
	if load(env("POLICY", "/etc/backroom/disposable.json"), &ids) == nil {
		for _, id := range ids {
			if strings.HasPrefix(id, "br-test-") || strings.HasPrefix(id, "br-app-") {
				allowed[id] = "docker"
			}
		}
	}
	os.Remove(sock)
	l, e := net.Listen("unix", sock)
	must(e)
	must(os.Chmod(sock, 0660))
	for {
		c, e := l.Accept()
		if e != nil {
			return
		}
		c.SetDeadline(time.Now().Add(40 * time.Second))
		var q Request
		if json.NewDecoder(io.LimitReader(c, 2048)).Decode(&q) == nil {
			result, ok := perform(q)
			if q.Op != "apps" && q.Op != "smart" && q.Op != "samba" {
				audit("helper", q.Op, q.ID, ok)
			}
			if ok {
				json.NewEncoder(c).Encode(result)
			}
		}
		c.Close()
	}
}
func rpc(q Request, dst any) bool {
	helperLock.Lock()
	defer helperLock.Unlock()
	c, e := net.DialTimeout("unix", sock, time.Second)
	if e != nil {
		return false
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(35 * time.Second))
	if json.NewEncoder(c).Encode(q) != nil {
		return false
	}
	return json.NewDecoder(io.LimitReader(c, 4<<20)).Decode(dst) == nil
}

var pending = map[string]struct {
	Q     Request
	Until int64
}{}
var actionLock sync.Mutex

func action(w http.ResponseWriter, r *http.Request, s Session, id string) {
	var q Request
	if json.NewDecoder(r.Body).Decode(&q) != nil {
		fail(w, 400)
		return
	}
	actionLock.Lock()
	defer actionLock.Unlock()
	if r.URL.Path == "/api/plan" {
		var a App
		switch q.Op {
		case "reboot", "poweroff", "restart-panel":
		case "kill":
			t, _ := process(q.PID)
			if !killable(t) || q.Start != t.Start {
				fail(w, 403)
				return
			}
			q.Name = t.Name
		case "start", "stop", "restart", "remove":
			if !rpc(Request{Op: "plan", ID: q.ID}, &a) || !a.Control || q.Op == "remove" && (!a.Remove || q.Full && !a.Purge) {
				fail(w, 403)
				return
			}
			q.Key = a.Key
		default:
			fail(w, 400)
			return
		}
		q.Ticket = token()
		for k, b := range pending {
			if now() > b.Until {
				delete(pending, k)
			}
		}
		pending[id] = struct {
			Q     Request
			Until int64
		}{q, now() + 60}
		out(w, M{"Ticket": q.Ticket, "App": a, "Name": q.Name})
		return
	}
	b, ok := pending[id]
	delete(pending, id)
	if !ok || b.Until < now() || q.Ticket != b.Q.Ticket || b.Q.Full && q.Name != b.Q.ID {
		fail(w, 403)
		return
	}
	if b.Q.Full {
		b.Q.Name = q.Name
	}
	var result bool
	ok = rpc(b.Q, &result) && result
	audit(s.Role, b.Q.Op, fmt.Sprint(b.Q.ID, b.Q.PID), ok)
	if !ok {
		fail(w, 409)
		return
	}
	select {
	case refresh <- "apps":
	default:
	}
	out(w, true)
}
func logs(w http.ResponseWriter, r *http.Request) {
	var a []string
	if !rpc(Request{Op: "logs", ID: r.URL.Query().Get("id")}, &a) {
		fail(w, 503)
		return
	}
	out(w, a)
}
