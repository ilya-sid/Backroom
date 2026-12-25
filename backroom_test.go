package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestKuma(t *testing.T) {
	raw := `monitor_status{monitor_id="1",monitor_type="group"} 1
monitor_status{monitor_id="3",monitor_name="Дома · Файлы",monitor_type="http",monitor_url="http://test/?token=SECRET"} 0
monitor_response_time{monitor_id="3"} 45
monitor_uptime_ratio{monitor_id="3",window="1d"} 0.99
monitor_status{monitor_id="4",monitor_name="Тест"} 3`
	a := parseKuma(raw)
	b, _ := json.Marshal(a)
	if len(a) != 2 || *a[0].Ratio != .99 || a[1].Status != 3 || a[0].Name != "Дома · Файлы" || *a[0].Ping != 45 || strings.Contains(string(b), "SECRET") {
		t.Fatal(string(b))
	}
	if len(parseKuma("")) != 0 {
		t.Fatal()
	}
}
func TestMetrics(t *testing.T) {
	a := sample()
	time.Sleep(200 * time.Millisecond)
	b := sample()
	if a.Used != a.Total-a.Free || a.Total == 0 || !b.Warm || b.CPU < 0 || b.CPU > 100 || first("123\nuser_usec 4") != 123 {
		t.Fatal(a, b)
	}
	for _, d := range b.Disks {
		if d.Fill > 100 {
			t.Fatal(d)
		}
	}
}
func TestConfig(t *testing.T) {
	if !defaults().valid() {
		t.Fatal()
	}
	for _, raw := range []string{"javascript:alert(1)", "https://user:password@host/", "http://x/?password=secret", "/tmp/x", "data:text/plain,foo"} {
		if validLink(raw) {
			t.Fatal(raw)
		}
	}
	c := defaults()
	c.Intervals["system"] = 0
	if c.valid() {
		t.Fatal()
	}
	c = defaults()
	c.Mobile = []Tile{{"cpu", 2, 4, false, false}, {"cpu", 1, 2, true, true}}
	if c.valid() {
		t.Fatal()
	}
	c = defaults()
	c.Apps = map[string]Entry{"custom-1": {Name: "Моя коллекция — Ёжик", Local: "https://пример.рф/Файлы"}}
	if !c.valid() {
		t.Fatal()
	}
}
func TestHistory(t *testing.T) {
	db = t.TempDir()
	c := defaults()
	cfg.Store(&c)
	history = nil
	for i := 0; i < 60*24*32; i++ {
		history = append(history, Point{At: now() - int64((60*24*32-i)*60), N: 1})
	}
	trimHistory()
	if len(history) > 2200 || len(history) < 2000 || len(series("30d")) > 362 {
		t.Fatal(len(history))
	}
	history = nil
	loadHistory()
	if len(history) == 0 {
		t.Fatal()
	}
	c.Days = 0
	trimHistory()
	st, err := os.Stat(db + "/history.bin")
	if err != nil || st.Size() != 0 {
		t.Fatal()
	}
}
func TestBoundary(t *testing.T) {
	origin = "http://localhost:8787"
	sessions = map[string]Session{"a": {"admin", "x", time.Now().Add(time.Hour)}, "v": {"viewer", "y", time.Now().Add(time.Hour)}}
	for _, tc := range []struct {
		id, token, op, url string
		code               int
	}{{"", "x", "stop", "", 401}, {"a", "", "stop", "", 403}, {"v", "y", "remove", "", 403}, {"a", "x", "raw", "", 400}, {"a", "x", "kill", "", 403}, {"a", "x", "stop", "https://elsewhere", 403}} {
		r := httptest.NewRequest("POST", origin+"/api/plan", strings.NewReader(fmt.Sprintf(`{"Op":"%s","PID":1}`, tc.op)))
		r.RemoteAddr = "127.0.0.1:99"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cookie", "br="+tc.id)
		r.Header.Set("X-CSRF", tc.token)
		if tc.url == "" {
			tc.url = origin
		}
		r.Header.Set("Origin", tc.url)
		w := httptest.NewRecorder()
		handle(w, r)
		if w.Code != tc.code {
			t.Fatal(tc, w.Code)
		}
	}
	for _, q := range []Request{{Op: "shell"}, {Op: "stop", ID: "ssh;id"}, {Op: "kill", PID: 1}} {
		if _, ok := perform(q); ok {
			t.Fatal(q)
		}
	}
	for _, id := range []string{"ssh", "systemd", "caddy", "networking", "docker", "backroom"} {
		if allowed[id] != "" {
			t.Fatal(id)
		}
	}
}
func TestSecrets(t *testing.T) {
	v, _ := logLines("Authorization: Bearer SECRET\nplain\npassword=SECRET\nhttp://test/?key=SECRET\n", true)
	if strings.Join(v.([]string), "") != "plain" {
		t.Fatal(v)
	}
}
func TestAlerts(t *testing.T) {
	db = t.TempDir()
	c := defaults()
	cfg.Store(&c)
	notices = nil
	notify(System{CPU: 99})
	notify(System{CPU: 99})
	notify(System{CPU: 10})
	if len(notices) != 2 || !notices[0].Clear {
		t.Fatal(notices)
	}
}
func TestLimit(t *testing.T) {
	for i := 0; i < 7; i++ {
		r := httptest.NewRequest("POST", "http://localhost", strings.NewReader(`{"User":"bad","Password":"bad"}`))
		w := httptest.NewRecorder()
		login(w, r)
		if i == 6 && w.Code != 429 {
			t.Fatal(w.Code)
		}
	}
}
