package main

import (
	"crypto/md5"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var lan = env("LAN", "127.0.0.1")
var local = "http://" + lan + ":"
var client = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func fetch(cl *http.Client, addr string, auth Credential, body string, dst any) bool {
	method := "GET"
	if body != "" {
		method = "POST"
	}
	r, e := http.NewRequest(method, addr, strings.NewReader(body))
	if e != nil {
		return false
	}
	if auth.User != "" || auth.Password != "" {
		r.SetBasicAuth(auth.User, auth.Password)
	}
	if strings.HasPrefix(addr, local+"8096/") {
		r.Header.Set("Authorization", `MediaBrowser Client="Backroom", Device="homeserver", DeviceId="backroom-local", Version="1.0", Token="`+secret.Jelly+`"`)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Referer", local+"8082/")
		if body[0] == '{' {
			r.Header.Set("Content-Type", "application/json")
		}
	}
	res, e := cl.Do(r)
	if e != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode == 204 && strings.HasSuffix(addr, "/api/v2/auth/login") {
		return true
	}
	if res.StatusCode != 200 {
		return false
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if e != nil {
		return false
	}
	if v, ok := dst.(*string); ok {
		*v = string(b)
		return true
	}
	return json.Unmarshal(b, dst) == nil
}

type Monitor struct {
	ID, Name    string
	Status      int
	Ping, Ratio *float64
	Since       int64
}

var labels = regexp.MustCompile(`(monitor_id|monitor_type|monitor_name|window)=("(?:[^"\\]|\\.)*")`)

func parseKuma(s string) []Monitor {
	items := map[string]*Monitor{}
	for _, line := range strings.Split(s, "\n") {
		k, tail, ok := strings.Cut(line, "{")
		if !ok || (k != "monitor_response_time" && k != "monitor_status" && k != "monitor_uptime_ratio") {
			continue
		}
		idx := strings.LastIndex(tail, "}")
		if idx < 0 {
			continue
		}
		v, e := strconv.ParseFloat(strings.TrimSpace(tail[idx+1:]), 64)
		if e != nil || !(v >= 0 && v < 1e10) {
			continue
		}
		m := map[string]string{}
		for _, p := range labels.FindAllStringSubmatch(tail[:idx], -1) {
			m[p[1]], _ = strconv.Unquote(p[2])
		}
		id := m["monitor_id"]
		if m["monitor_type"] == "group" || id == "" {
			continue
		}
		a := items[id]
		if a == nil {
			a = &Monitor{ID: id, Name: m["monitor_name"], Status: -1}
			items[id] = a
		}
		switch k {
		case "monitor_status":
			a.Status = int(v)
		case "monitor_response_time":
			a.Ping = &v
		case "monitor_uptime_ratio":
			if m["window"] == "1d" {
				a.Ratio = &v
			}
		}
	}
	var list []Monitor
	for _, a := range items {
		if a.Status >= 0 {
			list = append(list, *a)
		}
	}
	sort.Slice(list, func(i, j int) bool { return num(list[i].ID) < num(list[j].ID) })
	return list
}
func kuma() any {
	var s string
	if !fetch(client, local+"3001/metrics", secret.Kuma, "", &s) {
		return nil
	}
	a := parseKuma(s)
	if len(a) == 0 {
		return nil
	}
	old, _ := get("kuma").([]Monitor)
	for i := range a {
		m := &a[i]
		if m.Status == 0 {
			m.Since = now()
			for _, o := range old {
				if m.ID == o.ID && o.Status == 0 {
					m.Since = o.Since
				}
			}
		}
	}
	return a
}

var titles = map[string]string{"jellyfin": "Jellyfin", "torrserver": "TorrServer", "seerr": "Seerr", "qbittorrent": "qBittorrent", "smbd": "Samba", "navidrome": "Navidrome", "filebrowser": "File Browser", "cockpit": "Cockpit", "open-webui": "Open WebUI", "uptime-kuma": "Uptime Kuma", "kinora": "Kinora", "opengym-web-1": "OpenGym", "netwatch": "NetWatch", "ssh": "SSH", "searxng": "SearXNG", "soulsync-webui": "SoulSync", "sonarr": "Sonarr", "prowlarr": "Prowlarr", "radarr": "Radarr", "caddy": "Caddy"}
var ports = map[string]int{"filebrowser": 8081, "kinora": 8765, "navidrome": 4533, "torrserver": 8090, "cockpit": 9090, "uptime-kuma": 3001, "netwatch": 8769, "open-webui": 3000, "ssh": 22, "smbd": 445}
var groups = []string{"jellyfin torrserver seerr radarr sonarr prowlarr kinora", "navidrome slskd soulsync-webui", "smbd filebrowser qbittorrent", "netwatch searxng caddy media-dns flaresolverr", "open-webui ollama", "homeassistant zigbee2mqtt", "uptime-kuma cockpit", "ssh newsfeed iphones-home"}
var previousCPU = map[string]counter{}

func applications() any {
	var apps []App
	if !rpc(Request{Op: "apps"}, &apps) {
		return nil
	}
	accounts := map[int64]string{}
	for _, l := range lines("/etc/passwd") {
		f := strings.Split(l, ":")
		if len(f) > 3 {
			accounts[num(f[2])] = f[0]
		}
	}
	var addr map[string]string
	load(env("LINKS", "/etc/backroom/links.json"), &addr)
	for i := range apps {
		a := &apps[i]
		id := a.ID
		if n := titles[id]; n != "" {
			a.Name = n
		}
		a.Category = "cat8"
		for j, s := range groups {
			if strings.Contains(" "+s+" ", " "+id+" ") {
				a.Category = fmt.Sprintf("cat%d", j)
				break
			}
		}
		if a.Port == 0 {
			a.Port = ports[id]
		}
		if a.Port > 0 && id != "kinora" && id != "netwatch" && id != "smbd" && id != "ssh" {
			a.Local = local + strconv.Itoa(a.Port)
			if id == "cockpit" {
				a.Local = strings.Replace(a.Local, "http:", "https:", 1)
			}
		}
		a.Remote = addr[strconv.Itoa(a.Port)]
		if a.Group == "" || a.Group == "." || !validID.MatchString(a.Group) {
			continue
		}
		dir := "/sys/fs/cgroup/system.slice/" + a.Group
		if a.Kind == "user" {
			dir = "/sys/fs/cgroup/user.slice/user-1000.slice/user@1000.service/app.slice/" + a.Group
		}
		a.RAM = num(read(dir + "/memory.current"))
		cpu := first(strings.TrimPrefix(read(dir+"/cpu.stat"), "usage_usec "))
		prev := previousCPU[id]
		t := time.Now()
		if !prev.t.IsZero() && prev.last.a <= cpu {
			a.CPU = float64(cpu-prev.last.a) / 1e4 / t.Sub(prev.t).Seconds()
		}
		previousCPU[id] = counter{pair{cpu, 0}, t}
		if strings.HasPrefix(a.Group, "docker-") {
			pid := first(strings.Split(read(dir+"/cgroup.procs"), "\n")[0])
			if pid > 0 {
				p, _ := process(pid)
				a.PID = pid
				if p.Start > 0 {
					a.Age = uptime() - p.Start/100
				}
			}
		}
		if a.PID > 0 {
			p, _ := process(a.PID)
			a.User = accounts[p.UID]
		}
	}
	return apps
}

type Torrent struct {
	Name, State string
	Size        int64
	Progress    float64
	Completed   int64 `json:"completion_on"`
	Down        int64 `json:"dlspeed"`
	Up          int64 `json:"upspeed"`
}

var qb = &http.Client{Timeout: 6 * time.Second, CheckRedirect: client.CheckRedirect}

func qbit() any {
	if qb.Jar == nil {
		qb.Jar, _ = cookiejar.New(nil)
	}
	base := local + "8082/api/v2/"
	var speeds struct {
		Down int64 `json:"dl_info_speed"`
		Up   int64 `json:"up_info_speed"`
	}
	var list []Torrent
	auth := Credential{}
	if !fetch(qb, base+"transfer/info", auth, "", &speeds) {
		if secret.Qbit.User == "" {
			return nil
		}
		var r string
		ok := fetch(qb, base+"auth/login", auth, url.Values{"username": {secret.Qbit.User}, "password": {secret.Qbit.Password}}.Encode(), &r)
		if !ok || (strings.TrimSpace(r) != "Ok." && r != "") || !fetch(qb, base+"transfer/info", auth, "", &speeds) {
			return nil
		}
	}
	if !fetch(qb, base+"torrents/info", auth, "", &list) {
		return nil
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Completed > list[j].Completed })
	var done, active []Torrent
	seed := 0
	for _, a := range list {
		if a.Completed > 0 && len(done) < 3 {
			done = append(done, a)
		}
		if a.Up > 0 || a.State == "uploading" || a.State == "forcedUP" {
			seed++
		}
		if a.Progress < 1 && (a.Down > 0 || a.State == "downloading" || a.State == "forcedDL" || a.State == "metaDL") {
			active = append(active, a)
		}
	}
	return M{"Down": speeds.Down, "Up": speeds.Up, "Done": done, "Active": active, "Seeds": seed}
}

type Connection struct {
	Source, User, Title, Client, IP, Mode string
	Age, Speed                            int64
}

var watching = map[string]int64{}

func jellyfin() any {
	if secret.Jelly == "" {
		return nil
	}
	var counts struct{ MovieCount, SeriesCount int }
	var list []struct {
		Id, UserName, DeviceName, Client, RemoteEndPoint string
		NowPlayingItem                                   *struct{ Id, Name, SeriesName string }
		PlayState                                        struct {
			PlayMethod    string
			PositionTicks int64
		}
		TranscodingInfo *struct{ IsVideoDirect, IsAudioDirect bool }
	}
	if !fetch(client, local+"8096/Sessions", Credential{}, "", &list) {
		return nil
	}
	var con []Connection
	trans := 0
	active := map[string]int64{}
	for _, v := range list {
		if v.NowPlayingItem == nil {
			continue
		}
		mode := v.PlayState.PlayMethod
		if i := v.TranscodingInfo; i != nil && (!i.IsVideoDirect || !i.IsAudioDirect) {
			mode = "Transcode"
			trans++
		}
		ip := v.RemoteEndPoint
		if h, _, e := net.SplitHostPort(ip); e == nil {
			ip = h
		}
		key := v.Id + "/" + v.NowPlayingItem.Id
		start := watching[key]
		if start == 0 {
			start = now()
		}
		active[key] = start
		con = append(con, Connection{"Jellyfin", v.UserName, strings.TrimSpace(v.NowPlayingItem.SeriesName + " " + v.NowPlayingItem.Name), v.DeviceName + " · " + v.Client, ip, mode, now() - start, 0})
	}
	watching = active
	m := M{"Sessions": con, "Trans": trans}
	if fetch(client, local+"8096/Items/Counts", Credential{}, "", &counts) {
		m["Films"] = counts.MovieCount
		m["Series"] = counts.SeriesCount
	}
	return m
}
func torrserver() any {
	var a []struct {
		Title, Name string
		Speed       float64 `json:"download_speed"`
		Hash        string
		Readers     int `json:"active_streams"`
		Stat        int `json:"stat"`
		Timestamp   int64
	}
	if !fetch(client, "http://127.0.0.1:8090/torrents", secret.Torr, `{"action":"list"}`, &a) {
		return nil
	}
	sort.SliceStable(a, func(i, j int) bool { return a[i].Timestamp > a[j].Timestamp })
	var latest []string
	var con []Connection
	var speed int64
	for _, v := range a {
		title := v.Title
		if title == "" {
			title = v.Name
		}
		if len(latest) < 3 {
			latest = append(latest, title)
		}
		speed += int64(v.Speed)
		if v.Stat > 0 && v.Readers == 0 && len(v.Hash) == 40 {
			var cache struct{ Readers []struct{} }
			body, _ := json.Marshal(M{"action": "get", "hash": v.Hash})
			if fetch(client, "http://127.0.0.1:8090/cache", secret.Torr, string(body), &cache) {
				v.Readers = len(cache.Readers)
			}
		}
		if v.Readers > 0 {
			con = append(con, Connection{Source: "TorrServer", Title: title, Speed: int64(v.Speed)})
		}
	}
	return M{"Latest": latest, "Sessions": con, "Speed": speed}
}

type navResponse struct {
	Status     string
	Artists    struct{ Index []struct{ Artist []struct{} } }
	AlbumList2 struct{ Album []struct{ SongCount int } }
	NowPlaying struct {
		Entry []struct{ Username, Title, Artist, PlayerName string }
	}
}

func navi(method string, offset int) *navResponse {
	if secret.Navi.User == "" {
		return nil
	}
	salt := token()[:18]
	q := url.Values{"u": {secret.Navi.User}, "s": {salt}, "t": {fmt.Sprintf("%x", md5.Sum([]byte(secret.Navi.Password+salt)))}, "c": {"backroom"}, "f": {"json"}, "v": {"1.16.1"}}
	if offset >= 0 {
		q.Set("type", "alphabeticalByName")
		q.Set("size", "500")
		q.Set("offset", strconv.Itoa(offset))
	}
	var data struct {
		V navResponse `json:"subsonic-response"`
	}
	if !fetch(client, "http://127.0.0.1:4533/rest/"+method+"?"+q.Encode(), Credential{}, "", &data) || data.V.Status != "ok" {
		return nil
	}
	return &data.V
}
func navidrome() any {
	d := navi("getArtists", -1)
	if d == nil {
		return nil
	}
	artists, albums, tracks := 0, 0, 0
	for _, a := range d.Artists.Index {
		artists += len(a.Artist)
	}
	for off := 0; off < 100000; off += 500 {
		r := navi("getAlbumList2", off)
		if r == nil {
			return nil
		}
		for _, a := range r.AlbumList2.Album {
			tracks += a.SongCount
			albums++
		}
		if len(r.AlbumList2.Album) < 500 {
			break
		}
	}
	var extra struct {
		Size   int64
		Tracks int
	}
	rpc(Request{Op: "library"}, &extra)
	if extra.Tracks > 0 {
		tracks = extra.Tracks
	}
	return M{"Tracks": tracks, "Albums": albums, "Artists": artists, "Size": extra.Size, "At": now()}
}

var shareConfig string
var shareTime int64

func samba() (any, bool) {
	b, ok := cmd("/usr/bin/smbstatus", "--json")
	var d struct {
		Sessions map[string]struct {
			Username string
			Machine  string
			Hostname string
		}
		Tcons map[string]struct {
			Service string
			SID     json.Number `json:"session_id"`
		}
	}
	if !ok || json.Unmarshal([]byte(b), &d) != nil {
		return nil, false
	}
	var con []Connection
	for _, t := range d.Tcons {
		if t.Service == "IPC$" {
			continue
		}
		s := d.Sessions[string(t.SID)]
		con = append(con, Connection{Source: "Samba", User: s.Username, IP: s.Hostname, Client: s.Machine, Title: t.Service})
	}
	shares := map[string]int64{}
	name := ""
	if now()-shareTime > 600 {
		shareConfig, _ = cmd("/usr/bin/testparm", "-s")
		shareTime = now()
	}
	conf := shareConfig
	for _, line := range strings.Split(conf, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "[") {
			name = strings.Trim(l, "[]")
		}
		if strings.HasPrefix(l, "path = ") && name != "printers" && name != "print$" {
			var st syscall.Statfs_t
			if syscall.Statfs(strings.TrimPrefix(l, "path = "), &st) == nil {
				shares[name] = int64(st.Bavail) * int64(st.Bsize)
			}
		}
	}
	return M{"Shares": shares, "Sessions": con}, true
}
func connections() any {
	var con, other []Connection
	if !cfg.Load().Off["navidrome"] {
		if d := navi("getNowPlaying", -1); d != nil {
			for _, v := range d.NowPlaying.Entry {
				con = append(con, Connection{Source: "Navidrome", User: v.Username, Title: v.Artist + " — " + v.Title, Client: v.PlayerName})
			}
		}
	}
	b, _ := cmd("/usr/bin/who", "-u")
	for _, line := range strings.Split(b, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		ip := strings.Trim(f[len(f)-1], "()")
		if net.ParseIP(ip) == nil {
			continue
		}
		t, _ := time.ParseInLocation("2006-01-02 15:04", f[2]+" "+f[3], time.Local)
		con = append(con, Connection{Source: "SSH", User: f[0], IP: ip, Age: now() - t.Unix()})
	}
	b, _ = cmd("/usr/bin/ss", "-ntH", "state", "established")
	for _, l := range strings.Split(b, "\n") {
		f := strings.Fields(l)
		if len(f) < 4 {
			continue
		}
		_, port, _ := net.SplitHostPort(f[2])
		ip, _, _ := net.SplitHostPort(f[3])
		addr := net.ParseIP(strings.TrimPrefix(ip, "::ffff:"))
		if addr == nil || addr.IsLoopback() || ip == lan || !strings.Contains(" 22 443 80 8090 4533 445 9090 8787 ", " "+port+" ") {
			continue
		}
		other = append(other, Connection{Source: "TCP " + port, IP: ip})
	}
	return M{"Sessions": con, "TCP": other}
}
func updates() any {
	b, ok := cmd("/usr/bin/apt", "list", "--upgradable")
	if !ok {
		return nil
	}
	count, security := 0, 0
	for _, l := range strings.Split(b, "\n") {
		if strings.Contains(l, "upgradable from:") {
			count++
			if strings.Contains(l, "security") {
				security++
			}
		}
	}
	_, e := os.Stat("/run/reboot-required")
	return M{"Count": count, "Security": security, "Reboot": e == nil}
}
func smartData() any {
	var m map[string]Smart
	if rpc(Request{Op: "smart"}, &m) {
		return m
	}
	return nil
}
func sambaData() any {
	var m M
	if rpc(Request{Op: "samba"}, &m) {
		return m
	}
	return nil
}
