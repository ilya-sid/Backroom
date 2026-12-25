package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func num(s string) int64      { v, _ := strconv.ParseInt(s, 10, 64); return v }
func real(s string) float64   { v, _ := strconv.ParseFloat(s, 64); return v }
func glob(s string) []string  { a, _ := filepath.Glob(s); return a }
func lines(p string) []string { return strings.Split(read(p), "\n") }
func fields(p string) map[string]string {
	v := map[string]string{}
	for _, l := range lines(p) {
		k, x, ok := strings.Cut(l, ":")
		if ok {
			v[strings.TrimSpace(k)] = strings.TrimSpace(x)
		}
	}
	return v
}
func first(s string) int64 {
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0
	}
	return num(f[0])
}
func percent(n, d int64) float64 {
	if d <= 0 {
		return 0
	}
	return float64(n) * 100 / float64(d)
}

type pair struct{ a, b int64 }
type counter struct {
	last pair
	t    time.Time
}

var counters = map[string]counter{}

func diff(k string, a, b int64) (int64, int64, float64) {
	old := counters[k]
	t := time.Now()
	counters[k] = counter{pair{a, b}, t}
	if old.t.IsZero() || a < old.last.a || b < old.last.b {
		return 0, 0, 1
	}
	return a - old.last.a, b - old.last.b, t.Sub(old.t).Seconds()
}

type Mount struct {
	Dev, Path         string
	Total, Used, Free int64
}
type Disk struct {
	Name, Model, Type string
	Size              int64
	Parts             []Mount
	Read, Write, Fill float64
	Temp              *int
	OK                *bool
}
type Link struct {
	Name, State   string
	IP            []string
	Speed, RX, TX int64
	Down, Up      float64
}
type System struct {
	OS, Kernel, Host, Model, Load           string
	Cores, Threads, Count                   int
	Uptime, Total, Used, Free, Swap, SwUsed int64
	CPU, Memory, MHz, Down, Up              float64
	Temp, Fan                               *int
	Core                                    []float64
	Disks                                   []Disk
	Links                                   []Link
	At                                      int64
	Warm                                    bool
}
type Smart struct {
	Temp *int
	OK   *bool
}

func devices() []string {
	var a []string
	for _, p := range glob("/sys/block/*") {
		if _, e := os.Stat(p + "/device"); e == nil && !strings.HasPrefix(filepath.Base(p), "sr") && num(read(p+"/size")) > 0 {
			a = append(a, p)
		}
	}
	return a
}
func disks() []Disk {
	mounts := map[string]string{}
	for _, l := range lines("/proc/self/mountinfo") {
		f := strings.Fields(l)
		if len(f) > 5 && f[3] == "/" {
			mounts[f[2]] = strings.NewReplacer("\\040", " ", "\\011", "\t", "\\134", "\\").Replace(f[4])
		}
	}
	sm, _ := get("smart").(map[string]Smart)
	var result []Disk
	for _, p := range devices() {
		name := filepath.Base(p)
		d := Disk{Name: name, Model: read(p + "/device/model"), Size: num(read(p+"/size")) * 512, Type: "SSD", Temp: sm[name].Temp, OK: sm[name].OK}
		if strings.HasPrefix(name, "nvme") {
			d.Type = "NVMe"
		} else if read(p+"/queue/rotational") == "1" {
			d.Type = "HDD"
		}
		f := strings.Fields(read(p + "/stat"))
		if len(f) > 6 {
			r, w, t := diff("disk"+name, num(f[2]), num(f[6]))
			d.Read = float64(r*512) / t
			d.Write = float64(w*512) / t
		}
		for _, part := range append(glob(p+"/"+name+"*"), p) {
			path := mounts[read(part+"/dev")]
			if path == "" {
				continue
			}
			var st syscall.Statfs_t
			if syscall.Statfs(path, &st) != nil {
				continue
			}
			b := int64(st.Bsize)
			m := Mount{filepath.Base(part), path, int64(st.Blocks) * b, int64(st.Blocks-st.Bfree) * b, int64(st.Bavail) * b}
			d.Parts = append(d.Parts, m)
			d.Fill = max(d.Fill, percent(m.Used, m.Used+m.Free))
		}
		sort.Slice(d.Parts, func(i, j int) bool { return d.Parts[i].Total > d.Parts[j].Total })
		result = append(result, d)
	}
	return result
}
func sensors() M {
	m := M{}
	for _, p := range glob("/sys/class/hwmon/hwmon*") {
		name := read(p + "/name")
		if name == "coretemp" || name == "k10temp" {
			if x := read(p + "/temp1_input"); x != "" {
				v := int(num(x) / 1000)
				m["T"] = &v
			}
		}
		if name == "nct6779" {
			if x := read(p + "/fan2_input"); x != "" {
				v := int(num(x))
				m["F"] = &v
			}
		}
	}
	return m
}
func uptime() int64 { return int64(real(strings.Split(read("/proc/uptime"), " ")[0])) }
func sample() System {
	m := fields("/proc/meminfo")
	cpu := fields("/proc/cpuinfo")
	host, _ := os.Hostname()
	s := System{Host: host, Kernel: read("/proc/sys/kernel/osrelease"), Model: cpu["model name"], MHz: real(cpu["cpu MHz"]), Threads: runtime.NumCPU(), Cores: int(num(cpu["cpu cores"])), Uptime: uptime(), At: now(), Total: first(m["MemTotal"]) * 1024, Free: first(m["MemAvailable"]) * 1024, Swap: first(m["SwapTotal"]) * 1024, Count: len(glob("/proc/[0-9]*"))}
	for _, l := range lines("/etc/os-release") {
		if strings.HasPrefix(l, "PRETTY_NAME=") {
			s.OS = strings.Trim(strings.TrimPrefix(l, "PRETTY_NAME="), "\"")
		}
	}
	if f := strings.Fields(read("/proc/loadavg")); len(f) >= 3 {
		s.Load = strings.Join(f[:3], " ")
	}
	sens, _ := get("sensors").(M)
	s.Temp, _ = sens["T"].(*int)
	s.Fan, _ = sens["F"].(*int)
	s.SwUsed = s.Swap - first(m["SwapFree"])*1024
	s.Used = s.Total - s.Free
	s.Memory = percent(s.Used, s.Total)
	for _, l := range lines("/proc/stat") {
		if !strings.HasPrefix(l, "cpu") {
			break
		}
		f := strings.Fields(l)
		if len(f) < 9 {
			continue
		}
		var total int64
		for _, x := range f[1:9] {
			total += num(x)
		}
		a, b, _ := diff(f[0], total, num(f[4])+num(f[5]))
		v := percent(a-b, a)
		if f[0] == "cpu" {
			s.CPU = v
			s.Warm = a > 0
		} else {
			s.Core = append(s.Core, v)
		}
	}
	for _, p := range glob("/sys/class/net/*") {
		if _, e := os.Stat(p + "/device"); e != nil {
			continue
		}
		name := filepath.Base(p)
		l := Link{Name: name, State: read(p + "/operstate"), Speed: num(read(p + "/speed")), RX: num(read(p + "/statistics/rx_bytes")), TX: num(read(p + "/statistics/tx_bytes"))}
		if n, e := net.InterfaceByName(name); e == nil {
			ips, _ := n.Addrs()
			for _, ip := range ips {
				l.IP = append(l.IP, ip.String())
			}
		}
		a, b, t := diff("net"+name, l.RX, l.TX)
		l.Down = float64(a) / t
		l.Up = float64(b) / t
		s.Down += l.Down
		s.Up += l.Up
		s.Links = append(s.Links, l)
	}
	s.Disks = disks()
	return s
}

type Task struct {
	Name, User, State, Group, ID string
	PID, UID, Age, RAM, Start    int64
	CPU                          float64
	Kill                         bool
}

var taskMu sync.Mutex
var tasks []Task
var procPrev = map[int64]pair{}
var procTime time.Time

var scanMu sync.Mutex

func getTasks() []Task {
	scanMu.Lock()
	defer scanMu.Unlock()
	if cfg.Load().Off["tasks"] {
		return nil
	}
	if time.Since(procTime) >= time.Duration(cfg.Load().Intervals["tasks"])*time.Second {
		processList()
	}
	return tasks
}
func process(pid int64) (a Task, ticks int64) {
	p := fmt.Sprintf("/proc/%d/", pid)
	line := read(p + "stat")
	end := strings.LastIndex(line, ")")
	begin := strings.Index(line, "(")
	if begin < 0 || end <= begin {
		return
	}
	f := strings.Fields(line[end+1:])
	if len(f) < 22 {
		return
	}
	a.PID = pid
	a.Name = line[begin+1 : end]
	a.State = f[0]
	a.Start = num(f[19])
	a.RAM = num(f[21]) * int64(os.Getpagesize())
	a.Group = filepath.Base(read(p + "cgroup"))
	if st, e := os.Stat(p); e == nil {
		a.UID = int64(st.Sys().(*syscall.Stat_t).Uid)
	}
	ticks = num(f[11]) + num(f[12])
	return
}
func killable(a Task) bool {
	return a.PID > 1 && a.UID >= 1000 && a.UID < 60000 && strings.HasPrefix(a.Group, "session-") && strings.HasSuffix(a.Group, ".scope") && allowedProcess[a.Name]
}

var allowedProcess = map[string]bool{"sleep": true, "ffmpeg": true, "rsync": true, "wget": true, "curl": true, "tar": true, "gzip": true, "xz": true, "zip": true, "unzip": true, "find": true, "cp": true, "du": true}

func processList() any {
	users := map[int64]string{}
	for _, l := range lines("/etc/passwd") {
		f := strings.Split(l, ":")
		if len(f) > 3 {
			users[num(f[2])] = f[0]
		}
	}
	up := uptime()
	next := map[int64]pair{}
	t := time.Now()
	elapsed := t.Sub(procTime).Seconds()
	groups := map[string]string{}
	apps, _ := get("apps").([]App)
	for _, app := range apps {
		groups[app.Group] = app.ID
	}
	var list []Task
	for _, p := range glob("/proc/[0-9]*") {
		pid := num(filepath.Base(p))
		a, ticks := process(pid)
		if a.PID == 0 {
			continue
		}
		a.ID = groups[a.Group]
		a.User = users[a.UID]
		if a.User == "" {
			a.User = fmt.Sprint(a.UID)
		}
		a.Age = max(0, up-a.Start/100)
		a.Kill = killable(a)
		if old, ok := procPrev[pid]; ok && old.a == a.Start {
			a.CPU = float64(max(0, ticks-old.b)) / elapsed
		}
		next[pid] = pair{a.Start, ticks}
		list = append(list, a)
	}
	procPrev = next
	procTime = t
	taskMu.Lock()
	tasks = list
	taskMu.Unlock()
	return len(list)
}
