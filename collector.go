package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var cache = M{}
var cacheMu sync.RWMutex
var refresh = make(chan string, 16)
var tick = make(chan struct{})

type Recent struct {
	At                    int64
	CPU, Memory, Up, Down float64
}

var recent []Recent

func put(k string, v any) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	cache[k] = v
	if k == "system" {
		s := v.(System)
		if s.Warm {
			recent = append(recent, Recent{s.At, s.CPU, s.Memory, s.Up, s.Down})
			if len(recent) > 70 {
				recent = recent[1:]
			}
		}
		close(tick)
		tick = make(chan struct{})
	}
}
func get(k string) any { cacheMu.RLock(); defer cacheMu.RUnlock(); return cache[k] }
func snapshot() M {
	cacheMu.RLock()
	m := M{}
	for k, v := range cache {
		if k != "sensors" && k != "smart" {
			m[k] = v
		}
	}
	cacheMu.RUnlock()
	m["config"] = cfg.Load()
	noticeMu.Lock()
	m["notices"] = append([]Notice{}, notices...)
	noticeMu.Unlock()
	return m
}

var viewers atomic.Int32

func stream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	if viewers.Add(1) == 1 {
		for _, k := range []string{"apps", "sessions", "jellyfin", "samba", "torrserver", "qbittorrent"} {
			select {
			case refresh <- k:
			default:
			}
		}
	}
	defer viewers.Add(-1)
	for {
		cacheMu.RLock()
		ch := tick
		cacheMu.RUnlock()
		if s, _ := session(r); s.Role == "" {
			return
		}
		rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		b, e := json.Marshal(snapshot())
		if e != nil {
			return
		}
		if _, e = w.Write(append(append([]byte("data: "), b...), '\n', '\n')); e != nil || rc.Flush() != nil {
			return
		}
		rc.SetWriteDeadline(time.Time{})
		select {
		case <-r.Context().Done():
			return
		case <-ch:
		case <-time.After(25 * time.Second):
		}
	}
}
func enabled(c *Config, k string) bool {
	switch k {
	case "system", "sensors", "kuma", "apps", "smart":
		return true
	}
	if c.Off[k] {
		return false
	}
	for _, tiles := range [][]Tile{c.Layout, c.Mobile} {
		if len(tiles) == 0 && strings.Contains(" tasks navidrome qbittorrent sessions jellyfin torrserver samba ", " "+k+" ") {
			return true
		}
		for _, t := range tiles {
			if !t.Hide && (t.ID == k || t.ID == "sessions" && (k == "samba" || k == "jellyfin" || k == "torrserver")) {
				return true
			}
		}
	}
	return k == "updates" && !c.Off["alerts"]
}
func startCollectors() {
	loadHistory()
	load(db+"/notices.json", &notices)
	jobs := map[string]func() any{"sensors": func() any { return sensors() }, "smart": smartData, "apps": applications, "kuma": kuma, "navidrome": navidrome, "qbittorrent": qbit, "jellyfin": jellyfin, "torrserver": torrserver, "samba": sambaData, "sessions": connections, "updates": updates}
	in := map[string]chan bool{}
	for k, fn := range jobs {
		ch := make(chan bool, 1)
		in[k] = ch
		go func() {
			var last int64
			for {
				manual := false
				if last > 0 {
					select {
					case <-ch:
						manual = true
					case <-time.After(time.Second):
					}
				}
				c := cfg.Load()
				if !enabled(c, k) && (!manual || c.Off[k] || (k != "navidrome" && k != "updates")) {
					put(k, nil)
					last = 1
					continue
				}
				interval := int64(c.Intervals[k])
				if viewers.Load() == 0 && last > 1 {
					switch k {
					case "apps", "sessions", "jellyfin", "torrserver", "samba", "qbittorrent":
						interval = max(120, interval)
					}
				}
				if now()-last < interval && (!manual || now()-last < 5 && k != "apps") {
					continue
				}
				val := fn()
				put(k, val)
				if k == "kuma" && val != nil {
					put("kumaAt", now())
				}
				last = now()
				if val == nil && k == "smart" {
					last -= int64(c.Intervals[k]) - 10
				}
			}
		}()
	}
	go func() {
		for id := range refresh {
			if ch := in[id]; ch != nil {
				select {
				case ch <- true:
				default:
				}
			}
		}
	}()
	go func() {
		for {
			s := sample()
			record(s)
			notify(s)
			put("system", s)
			time.Sleep(time.Second * time.Duration(cfg.Load().Intervals["system"]))
		}
	}()
}

var speedMu sync.Mutex
var speedAt int64

func speedTest() bool {
	speedMu.Lock()
	defer speedMu.Unlock()
	if now()-speedAt < 120 {
		return false
	}
	speedAt = now()
	put("speed", "busy")
	go func() {
		b, ok := cmd("/usr/bin/speedtest-cli", "--secure", "--json", "--timeout", "6")
		var a struct{ Download, Upload, Ping float64 }
		if !ok || json.Unmarshal([]byte(b), &a) != nil {
			put("speed", "error")
			return
		}
		put("speed", a)
	}()
	return true
}

type Notice struct {
	At         int64
	Code, Name string
	Clear      bool
}

var notices []Notice
var noticeMu sync.Mutex
var problems = map[string]Notice{}

func clearNotices() {
	noticeMu.Lock()
	defer noticeMu.Unlock()
	notices = nil
	save(db+"/notices.json", notices)
}
func notify(s System) {
	c := cfg.Load()
	if c.Off["alerts"] {
		return
	}
	noticeMu.Lock()
	defer noticeMu.Unlock()
	active := map[string]Notice{}
	dirty := false
	test := func(k, n string, b bool) {
		if b {
			key := k + "/" + n
			v := Notice{now(), k, n, false}
			active[key] = v
			if _, ok := problems[key]; !ok {
				notices = append([]Notice{v}, notices...)
				dirty = true
			}
		}
	}
	t := c.Thresholds
	test("cpu", "", s.CPU >= float64(t["cpu"]))
	test("memory", "", s.Memory >= float64(t["memory"]))
	test("temperature", "", s.Temp != nil && *s.Temp >= t["temperature"])
	for _, d := range s.Disks {
		test("smart", d.Name, d.OK != nil && !*d.OK)
		test("driveTemp", d.Name, d.Temp != nil && *d.Temp >= t["driveTemp"])
		test("disk", d.Name, d.Fill >= float64(t["disk"]))
	}
	if m, ok := get("updates").(M); ok {
		test("updates", "", m["Count"].(int) > 0)
		test("reboot", "", m["Reboot"].(bool))
	}
	monitors, _ := get("kuma").([]Monitor)
	for _, v := range monitors {
		test("down", v.Name, v.Status == 0)
	}
	for k, v := range problems {
		if _, ok := active[k]; !ok {
			if v.Code == "down" && len(monitors) == 0 {
				active[k] = v
				continue
			}
			v.Clear = true
			v.At = now()
			notices = append([]Notice{v}, notices...)
			dirty = true
		}
	}
	problems = active
	if dirty {
		notices = notices[:min(120, len(notices))]
		save(db+"/notices.json", notices)
	}
}

// Minute averages for 24 hours, then hourly averages. Durations use real timestamps.
type Point struct {
	At     int64
	Values [12]float32
	N      uint32
}

var history []Point
var bucket Point
var historyMu sync.Mutex
var le = binary.LittleEndian

func combine(p *Point, q Point) {
	if p.N == 0 {
		*p = q
		return
	}
	for i, v := range q.Values {
		p.Values[i] += (v - p.Values[i]) * float32(q.N) / float32(q.N+p.N)
	}
	p.N += q.N
}
func loadHistory() {
	f, e := os.Open(db + "/history.bin")
	if e != nil {
		return
	}
	defer f.Close()
	var v Point
	for len(history) < 50000 && binary.Read(f, le, &v) == nil {
		history = append(history, v)
	}
	trimHistory()
}
func trimHistory() { historyMu.Lock(); defer historyMu.Unlock(); compact() }
func compact() {
	c := cfg.Load()
	keep := now() - int64(c.Days)*86400
	var h []Point
	if c.Days > 0 {
		for _, p := range history {
			if p.At < keep {
				continue
			}
			if p.At < now()-86400 && len(h) > 0 && p.At/3600 == h[len(h)-1].At/3600 {
				combine(&h[len(h)-1], p)
			} else {
				h = append(h, p)
			}
		}
	} else {
		bucket = Point{}
	}
	limit := c.MB * 1048576 / binary.Size(Point{})
	history = h[max(0, len(h)-limit):]
	var b bytes.Buffer
	binary.Write(&b, le, history)
	store(db+"/history.bin", b.Bytes())
}
func record(s System) {
	if cfg.Load().Days == 0 || !s.Warm {
		return
	}
	p := Point{At: s.At, N: 1}
	p.Values[0] = float32(s.CPU)
	p.Values[1] = float32(s.Memory)
	if s.Temp != nil {
		p.Values[2] = float32(*s.Temp)
	}
	p.Values[3] = float32(s.Down)
	p.Values[4] = float32(s.Up)
	for i, d := range s.Disks {
		if i < 3 {
			p.Values[5+i] = float32(d.Fill)
			if d.Temp != nil {
				p.Values[8+i] = float32(*d.Temp)
			}
		}
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	if bucket.N > 0 && bucket.At/60 != s.At/60 {
		history = append(history, bucket)
		bucket = Point{}
		if len(history)%60 == 0 || len(history)*binary.Size(p) >= cfg.Load().MB*1048576 || history[0].At < now()-int64(cfg.Load().Days)*86400 {
			compact()
		} else if f, e := os.OpenFile(db+"/history.bin", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600); e == nil {
			binary.Write(f, le, history[len(history)-1])
			f.Close()
		}
	}
	combine(&bucket, p)
}
func series(period string) []Point {
	historyMu.Lock()
	defer historyMu.Unlock()
	secs := map[string]int64{"1h": 3600, "1d": 86400, "7d": 604800, "30d": 2592000}[period]
	if secs == 0 {
		secs = 3600
	}
	start := now() - secs
	step := max(60, secs/360)
	h := []Point{}
	for _, p := range append(history, bucket) {
		if p.At < start {
			continue
		}
		if len(h) > 0 && h[len(h)-1].At/step == p.At/step {
			combine(&h[len(h)-1], p)
		} else {
			h = append(h, p)
		}
	}
	return h
}
