package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type TelemetrySnapshot struct {
	Timestamp   int64          `json:"timestamp"`
	Hostname    string         `json:"hostname"`
	UptimeSec   float64        `json:"uptime_sec"`
	CPU         CPUTelemetry   `json:"cpu"`
	Memory      MemTelemetry   `json:"memory"`
	Network     NetTelemetry   `json:"network"`
	Drives      []DriveInfo    `json:"drives"`
	Tailscale   TailscaleInfo  `json:"tailscale"`
	VPN         VPNInfo        `json:"vpn"`
}

type CPUTelemetry struct {
	Percent     float64 `json:"percent"`
	Load1       float64 `json:"load1"`
	Load5       float64 `json:"load5"`
	Load15      float64 `json:"load15"`
	TempC       float64 `json:"temp_c"`
	NVMeTempC   float64 `json:"nvme_temp_c"`
	PowerWatts  float64 `json:"power_watts"`
	PowerAvail  bool    `json:"power_avail"`
}

type MemTelemetry struct {
	TotalMB        float64 `json:"total_mb"`
	UsedMB         float64 `json:"used_mb"`
	AvailMB        float64 `json:"avail_mb"`
	UsedPercent    float64 `json:"used_percent"`
	SwapTotalMB    float64 `json:"swap_total_mb"`
	SwapUsedMB     float64 `json:"swap_used_mb"`
	ZswapPoolMB    float64 `json:"zswap_pool_mb"`
	ZswapStoredMB  float64 `json:"zswap_stored_mb"`
	ZswapRatio     float64 `json:"zswap_ratio"`
}

type NetTelemetry struct {
	Iface      string  `json:"iface"`
	SpeedMbps  int     `json:"speed_mbps"`
	RxMbps     float64 `json:"rx_mbps"`
	TxMbps     float64 `json:"tx_mbps"`
	WoL        string  `json:"wol"`
}

type DriveInfo struct {
	Name       string  `json:"name"`
	Mount      string  `json:"mount"`
	Kind       string  `json:"kind"` // nvme, usb-nvme, hdd
	TotalGB    float64 `json:"total_gb"`
	UsedGB     float64 `json:"used_gb"`
	FreeGB     float64 `json:"free_gb"`
	UsedPct    float64 `json:"used_pct"`
	State      string  `json:"state"` // ACTIVE, STANDBY
	TempC      *int    `json:"temp_c,omitempty"`
	TempIsLast bool    `json:"temp_is_last,omitempty"`
	LoadCycles *int64  `json:"load_cycles,omitempty"`
}

type TailscalePeer struct {
	Name   string `json:"name"`
	IP     string `json:"ip"`
	Online bool   `json:"online"`
}

type TailscaleInfo struct {
	SelfName    string          `json:"self_name"`
	SelfIP      string          `json:"self_ip"`
	OnlinePeers int             `json:"online_peers"`
	KeyPeers    []TailscalePeer `json:"key_peers"`
}

type VPNInfo struct {
	Running       bool   `json:"running"`
	PublicIP      string `json:"public_ip"`
	ForwardedPort string `json:"forwarded_port"`
}

type driveSpec struct {
	Name             string
	Mount            string
	Kind             string
	SmartByID        string
	NoCheckPowerMode bool          // True for USB bridges (e.g. Realtek RTL9201DP) where smartctl -n standby ignores -n and wakes sleeping HDDs
	StandbyAfter     time.Duration // Expected ATA standby timeout (matches OMV standby,241 = 30m)
}

var trackedDrives = []driveSpec{
	{
		Name:  "OS NVMe (Samsung 512G)",
		Mount: "/",
		Kind:  "nvme",
	},
	{
		Name:      "proxshare-ssd (WD 512G)",
		Mount:     "/srv/dev-disk-by-uuid-11111111-1111-4111-8111-111111111111",
		Kind:      "usb-nvme",
		SmartByID: "/dev/disk/by-id/usb-Realtek_RTL9210_NVME_012345679989-0:0",
	},
	{
		Name:      "prox-share (Seagate 2TB)",
		Mount:     "/srv/dev-disk-by-uuid-22222222-2222-4222-8222-222222222222",
		Kind:      "hdd",
		SmartByID: "/dev/disk/by-id/ata-ST2000LM007-1R8174_WDZM4TZS",
	},
	{
		Name:             "prox-share-2 (DAS 1TB)",
		Mount:            "/srv/dev-disk-by-uuid-33333333-3333-4333-8333-333333333333",
		Kind:             "hdd",
		SmartByID:        "/dev/disk/by-id/ata-ST1000DM010-2EP102_W9ATJ95F",
		NoCheckPowerMode: true,
		StandbyAfter:     30 * time.Minute,
	},
	{
		Name:             "prox-share-3 (DAS 1TB)",
		Mount:            "/srv/dev-disk-by-uuid-44444444-4444-4444-8444-444444444444",
		Kind:             "hdd",
		SmartByID:        "/dev/disk/by-id/ata-WDC_WD10EZEX-08WN4A0_WD-WCC6Y5HXYJEF",
		NoCheckPowerMode: true,
		StandbyAfter:     30 * time.Minute,
	},
}

type smartCacheEntry struct {
	at         time.Time
	state      string
	tempC      *int
	tempIsLast bool
	loadCycles *int64
}

type driveIOState struct {
	DevName        string `json:"dev_name"`
	IOCount        uint64 `json:"io_count"`
	LastIOUnix     int64  `json:"last_io_unix"`
	LastSampleUnix int64  `json:"last_sample_unix,omitempty"`
}

type TelemetryCollector struct {
	mu           sync.Mutex
	docker       *DockerClient
	lastSnap     *TelemetrySnapshot
	lastSnapAt   time.Time

	prevNetRx    uint64
	prevNetTx    uint64
	prevNetAt    time.Time

	wolCached    string
	wolCachedAt  time.Time

	smartCache    map[string]smartCacheEntry
	lastTemps     map[string]int
	lastTempsPath string
	ioStates      map[string]driveIOState
	ioStatesPath  string
	diskstatsPath string
	smartRunner   func(ctx context.Context, devPath string, checkStandby bool) smartCacheEntry

	prevCPUIdle  uint64
	prevCPUTotal uint64
	prevRAPLUJ   uint64
	prevRAPLOk   bool
	prevSampleAt time.Time

	tsCache    TailscaleInfo
	tsCachedAt time.Time
	tsSockPath string
	tsHTTP     *http.Client

	gluetunPID            int
	gluetunProcRootPrefix string
	vpnCache              VPNInfo
	vpnCachedAt           time.Time
}

func NewTelemetryCollector(docker *DockerClient) *TelemetryCollector {
	tsSock := "/var/run/tailscale/tailscaled.sock"
	tsTr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", tsSock)
		},
		MaxIdleConns:        4,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
	}
	tc := &TelemetryCollector{
		docker:                docker,
		smartCache:            make(map[string]smartCacheEntry),
		lastTemps:             make(map[string]int),
		lastTempsPath:         "/var/lib/casavault-home/last-drive-temps.json",
		ioStates:              make(map[string]driveIOState),
		ioStatesPath:          "/var/lib/casavault-home/drive-io-state.json",
		diskstatsPath:         "/proc/diskstats",
		tsSockPath:            tsSock,
		tsHTTP:                &http.Client{Transport: tsTr, Timeout: 3 * time.Second},
		gluetunProcRootPrefix: "/proc",
	}
	if b, err := os.ReadFile(tc.lastTempsPath); err == nil {
		_ = json.Unmarshal(b, &tc.lastTemps)
	}
	if b, err := os.ReadFile(tc.ioStatesPath); err == nil {
		_ = json.Unmarshal(b, &tc.ioStates)
	}
	return tc
}

func computeCPUAndRAPL(idle1, total1, e1 uint64, okE1 bool, idle2, total2, e2 uint64, okE2 bool, dt float64) (cpuPct, watts float64, powerAvail bool) {
	if total2 > total1 {
		dTotal := float64(total2 - total1)
		dIdle := float64(idle2 - idle1)
		cpuPct = (1.0 - dIdle/dTotal) * 100.0
		if cpuPct < 0 {
			cpuPct = 0
		}
		if cpuPct > 100 {
			cpuPct = 100
		}
	}
	if okE1 && okE2 && dt > 0 {
		var diff uint64
		if e2 >= e1 {
			diff = e2 - e1
		} else if maxE, okM := readRAPLMaxUJ(); okM && maxE > e1 {
			diff = (maxE - e1) + e2
		}
		w := (float64(diff) / 1e6) / dt
		if w >= 0 && w < 250 {
			watts = round1(w)
			powerAvail = true
		}
	}
	return cpuPct, watts, powerAvail
}

// Collect is strictly pull-only: zero background timers, called only when an active Admin tab queries it.
func (tc *TelemetryCollector) Collect(ctx context.Context) TelemetrySnapshot {
	tc.mu.Lock()
	defer tc.mu.Unlock()

	if tc.lastSnap != nil && time.Since(tc.lastSnapAt) < 1500*time.Millisecond {
		return *tc.lastSnap
	}

	now := time.Now()
	host, _ := os.Hostname()
	snap := TelemetrySnapshot{
		Timestamp: now.Unix(),
		Hostname:  host,
		UptimeSec: readUptimeSec(),
	}

	idleNow, totalNow := readCPUStat()
	eNow, okENow := readRAPLEnergyUJ()

	var cpuPct, watts float64
	var powerAvail bool
	dt := now.Sub(tc.prevSampleAt).Seconds()
	if !tc.prevSampleAt.IsZero() && dt >= 0.5 && dt <= 60.0 {
		// Fast zero-sleep delta against previous recent pull sample
		cpuPct, watts, powerAvail = computeCPUAndRAPL(
			tc.prevCPUIdle, tc.prevCPUTotal, tc.prevRAPLUJ, tc.prevRAPLOk,
			idleNow, totalNow, eNow, okENow, dt,
		)
		tc.prevCPUIdle = idleNow
		tc.prevCPUTotal = totalNow
		tc.prevRAPLUJ = eNow
		tc.prevRAPLOk = okENow
		tc.prevSampleAt = now
	} else {
		// Initial call or after >60s idle gap: take a short 150ms baseline sample
		select {
		case <-time.After(150 * time.Millisecond):
		case <-ctx.Done():
		}
		idle2, total2 := readCPUStat()
		e2, okE2 := readRAPLEnergyUJ()
		sampleNow := time.Now()
		cpuPct, watts, powerAvail = computeCPUAndRAPL(
			idleNow, totalNow, eNow, okENow,
			idle2, total2, e2, okE2, sampleNow.Sub(now).Seconds(),
		)
		tc.prevCPUIdle = idle2
		tc.prevCPUTotal = total2
		tc.prevRAPLUJ = e2
		tc.prevRAPLOk = okE2
		tc.prevSampleAt = sampleNow
	}

	l1, l5, l15 := readLoadAvg()
	cpuTemp, nvmeTemp := readHwmonTemps()

	snap.CPU = CPUTelemetry{
		Percent:    round1(cpuPct),
		Load1:      l1,
		Load5:      l5,
		Load15:     l15,
		TempC:      cpuTemp,
		NVMeTempC:  nvmeTemp,
		PowerWatts: watts,
		PowerAvail: powerAvail,
	}

	snap.Memory = readMemAndZswap()
	snap.Network = tc.readNetwork("enp2s0")
	snap.Drives = tc.readDrives(ctx, nvmeTemp)
	snap.Tailscale = tc.readTailscale(ctx)
	snap.VPN = tc.readVPN(ctx)

	tc.lastSnap = &snap
	tc.lastSnapAt = time.Now()
	return snap
}

func (tc *TelemetryCollector) GetVPN(ctx context.Context) VPNInfo {
	tc.mu.Lock()
	defer tc.mu.Unlock()
	return tc.readVPN(ctx)
}

func readUptimeSec() float64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[0], 64)
	return v
}

func readCPUStat() (idle, total uint64) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0
	}
	lines := strings.SplitN(string(b), "\n", 2)
	if len(lines) == 0 {
		return 0, 0
	}
	fields := strings.Fields(lines[0])
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0
	}
	for i := 1; i < len(fields); i++ {
		v, _ := strconv.ParseUint(fields[i], 10, 64)
		total += v
		if i == 4 || i == 5 { // idle + iowait
			idle += v
		}
	}
	return idle, total
}

func readLoadAvg() (float64, float64, float64) {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, 0, 0
	}
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return 0, 0, 0
	}
	l1, _ := strconv.ParseFloat(f[0], 64)
	l5, _ := strconv.ParseFloat(f[1], 64)
	l15, _ := strconv.ParseFloat(f[2], 64)
	return l1, l5, l15
}

func readRAPLEnergyUJ() (uint64, bool) {
	b, err := os.ReadFile("/sys/class/powercap/intel-rapl:0/energy_uj")
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return v, err == nil
}

func readRAPLMaxUJ() (uint64, bool) {
	b, err := os.ReadFile("/sys/class/powercap/intel-rapl:0/max_energy_range_uj")
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return v, err == nil
}

func readHwmonTemps() (cpuTemp, nvmeTemp float64) {
	dirs, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	for _, d := range dirs {
		nameBytes, err := os.ReadFile(filepath.Join(d, "name"))
		if err != nil {
			continue
		}
		name := strings.TrimSpace(string(nameBytes))
		switch name {
		case "coretemp":
			if v, ok := readTempInput(filepath.Join(d, "temp1_input")); ok {
				cpuTemp = v
			}
		case "nvme":
			if v, ok := readTempInput(filepath.Join(d, "temp1_input")); ok && nvmeTemp == 0 {
				nvmeTemp = v
			}
		}
	}
	return cpuTemp, nvmeTemp
}

func readTempInput(path string) (float64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if err != nil {
		return 0, false
	}
	return round1(v / 1000.0), true
}

func readMemAndZswap() MemTelemetry {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return MemTelemetry{}
	}
	vals := map[string]float64{}
	for _, line := range strings.Split(string(b), "\n") {
		parts := strings.Fields(line)
		if len(parts) >= 2 {
			k := strings.TrimSuffix(parts[0], ":")
			v, _ := strconv.ParseFloat(parts[1], 64)
			vals[k] = v / 1024.0 // KiB -> MiB
		}
	}
	total := vals["MemTotal"]
	avail := vals["MemAvailable"]
	used := total - avail
	var pct float64
	if total > 0 {
		pct = (used / total) * 100.0
	}
	swapTotal := vals["SwapTotal"]
	swapUsed := swapTotal - vals["SwapFree"]

	mt := MemTelemetry{
		TotalMB:     round1(total),
		UsedMB:      round1(used),
		AvailMB:     round1(avail),
		UsedPercent: round1(pct),
		SwapTotalMB: round1(swapTotal),
		SwapUsedMB:  round1(swapUsed),
	}

	if poolBytes, ok := readUintFile("/sys/kernel/debug/zswap/pool_total_size"); ok {
		mt.ZswapPoolMB = round1(float64(poolBytes) / (1024 * 1024))
		if storedPages, ok2 := readUintFile("/sys/kernel/debug/zswap/stored_pages"); ok2 {
			storedBytes := float64(storedPages * 4096)
			mt.ZswapStoredMB = round1(storedBytes / (1024 * 1024))
			if poolBytes > 0 {
				mt.ZswapRatio = round1(storedBytes / float64(poolBytes))
			}
		}
	}
	return mt
}

func readUintFile(path string) (uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return v, err == nil
}

func (tc *TelemetryCollector) readNetwork(iface string) NetTelemetry {
	nt := NetTelemetry{Iface: iface}
	if sp, ok := readUintFile(filepath.Join("/sys/class/net", iface, "speed")); ok {
		nt.SpeedMbps = int(sp)
	}
	rx, okRx := readUintFile(filepath.Join("/sys/class/net", iface, "statistics/rx_bytes"))
	tx, okTx := readUintFile(filepath.Join("/sys/class/net", iface, "statistics/tx_bytes"))
	now := time.Now()
	if okRx && okTx {
		if !tc.prevNetAt.IsZero() {
			dt := now.Sub(tc.prevNetAt).Seconds()
			if dt > 0.2 && dt < 60 {
				if rx >= tc.prevNetRx {
					nt.RxMbps = round2(float64(rx-tc.prevNetRx) * 8.0 / (dt * 1e6))
				}
				if tx >= tc.prevNetTx {
					nt.TxMbps = round2(float64(tx-tc.prevNetTx) * 8.0 / (dt * 1e6))
				}
			}
		}
		tc.prevNetRx = rx
		tc.prevNetTx = tx
		tc.prevNetAt = now
	}

	if tc.wolCached == "" || time.Since(tc.wolCachedAt) > 30*time.Minute {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := exec.CommandContext(ctx, "/usr/sbin/ethtool", iface).Output()
		cancel()
		wol := "unknown"
		if err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				t := strings.TrimSpace(line)
				if strings.HasPrefix(t, "Wake-on:") {
					wol = strings.TrimSpace(strings.TrimPrefix(t, "Wake-on:"))
				}
			}
		}
		tc.wolCached = wol
		tc.wolCachedAt = time.Now()
	}
	nt.WoL = tc.wolCached
	return nt
}

func (tc *TelemetryCollector) readDrives(ctx context.Context, osNVMeTemp float64) []DriveInfo {
	out := make([]DriveInfo, 0, len(trackedDrives))
	for _, spec := range trackedDrives {
		di := DriveInfo{
			Name:  spec.Name,
			Mount: spec.Mount,
			Kind:  spec.Kind,
			State: "ACTIVE",
		}
		var st syscall.Statfs_t
		if err := syscall.Statfs(spec.Mount, &st); err == nil && st.Blocks > 0 {
			bsize := float64(st.Bsize)
			total := float64(st.Blocks) * bsize
			avail := float64(st.Bavail) * bsize
			free := float64(st.Bfree) * bsize
			used := total - free
			gb := 1024.0 * 1024.0 * 1024.0
			di.TotalGB = round1(total / gb)
			di.UsedGB = round1(used / gb)
			di.FreeGB = round1(avail / gb)
			if total > 0 {
				di.UsedPct = round1((used / total) * 100.0)
			}
		}

		switch spec.Kind {
		case "nvme":
			di.State = "ACTIVE"
			if osNVMeTemp > 0 {
				t := int(math.Round(osNVMeTemp))
				di.TempC = &t
			}
		case "usb-nvme":
			di.State = "ACTIVE"
			if spec.SmartByID != "" {
				entry := tc.readUSBNVMeSmartCached(ctx, spec.SmartByID)
				di.TempC = entry.tempC
			}
		case "hdd":
			if spec.SmartByID != "" {
				var entry smartCacheEntry
				if spec.NoCheckPowerMode {
					entry = tc.readPassiveDASDrive(ctx, spec)
				} else {
					entry = tc.readSmartCached(ctx, spec.SmartByID)
				}
				di.State = entry.state
				di.TempC = entry.tempC
				di.TempIsLast = entry.tempIsLast
				di.LoadCycles = entry.loadCycles
			}
		}
		out = append(out, di)
	}
	return out
}

func (tc *TelemetryCollector) saveLastTemp(devPath string, temp int) {
	if temp <= 0 || temp >= 120 {
		return
	}
	if prev, ok := tc.lastTemps[devPath]; ok && prev == temp {
		return
	}
	tc.lastTemps[devPath] = temp
	_ = os.MkdirAll(filepath.Dir(tc.lastTempsPath), 0755)
	if b, err := json.Marshal(tc.lastTemps); err == nil {
		_ = os.WriteFile(tc.lastTempsPath, b, 0644)
	}
}

func (tc *TelemetryCollector) readUSBNVMeSmartCached(ctx context.Context, devPath string) smartCacheEntry {
	if cached, ok := tc.smartCache[devPath]; ok && time.Since(cached.at) < 5*time.Minute {
		return cached
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	// USB NVMe SSD never spins up/parks heads; safe to read Temperature via smartctl
	cmd := exec.CommandContext(cctx, "/usr/sbin/smartctl", "-d", "sntrealtek", "-A", devPath)
	raw, _ := cmd.CombinedOutput()
	entry := smartCacheEntry{at: time.Now(), state: "ACTIVE"}
	for _, line := range strings.Split(string(raw), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "Temperature:") {
			fields := strings.Fields(trim)
			if len(fields) >= 2 {
				if v, err := strconv.Atoi(fields[1]); err == nil && v > 0 && v < 120 {
					entry.tempC = &v
					tc.saveLastTemp(devPath, v)
					break
				}
			}
		}
	}
	tc.smartCache[devPath] = entry
	return entry
}

func (tc *TelemetryCollector) saveIOStates() {
	if tc.ioStatesPath == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(tc.ioStatesPath), 0755)
	if b, err := json.Marshal(tc.ioStates); err == nil {
		tmp := tc.ioStatesPath + ".tmp"
		if os.WriteFile(tmp, b, 0644) == nil {
			_ = os.Rename(tmp, tc.ioStatesPath)
		}
	}
}

func (tc *TelemetryCollector) readDiskIOCount(devPath string) (string, uint64, bool) {
	realPath, err := filepath.EvalSymlinks(devPath)
	if err != nil {
		return "", 0, false
	}
	devName := filepath.Base(realPath)
	raw, err := os.ReadFile(tc.diskstatsPath)
	if err != nil {
		return devName, 0, false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 8 && fields[2] == devName {
			reads, e1 := strconv.ParseUint(fields[3], 10, 64)
			writes, e2 := strconv.ParseUint(fields[7], 10, 64)
			if e1 == nil && e2 == nil {
				return devName, reads + writes, true
			}
		}
	}
	return devName, 0, false
}

const (
	passiveStaleGapSec     = int64(180)
	passiveLiveSmartMaxGap = int64(20)
	passiveLiveSmartMinOps = uint64(4)
)

// SamplePassiveDrives polls /proc/diskstats for passive USB-SATA drives without ever invoking smartctl.
func (tc *TelemetryCollector) SamplePassiveDrives() {
	tc.mu.Lock()
	defer tc.mu.Unlock()
	now := time.Now()
	for _, spec := range trackedDrives {
		if spec.Kind == "hdd" && spec.NoCheckPowerMode && spec.SmartByID != "" {
			tc.observePassiveDASIO(spec, now)
		}
	}
}

// StartPassiveDriveWatcher periodically samples /proc/diskstats so real I/O is observed
// even while the Admin dashboard is closed, preventing stale-gap false RUNNING states.
func (tc *TelemetryCollector) StartPassiveDriveWatcher(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 60 * time.Second
	}
	tc.SamplePassiveDrives()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tc.SamplePassiveDrives()
		}
	}
}

func (tc *TelemetryCollector) observePassiveDASIO(spec driveSpec, now time.Time) (driveIOState, bool) {
	devPath := spec.SmartByID
	devName, ioNow, okIO := tc.readDiskIOCount(devPath)
	prev, hadPrev := tc.ioStates[devPath]
	if !okIO {
		return prev, false
	}

	nowUnix := now.Unix()
	sampleGap := nowUnix - prev.LastSampleUnix
	isFresh := hadPrev && prev.LastSampleUnix > 0 && sampleGap >= 0 && sampleGap <= passiveStaleGapSec

	if !hadPrev {
		// First observation: record baseline WITHOUT waking the drive (treat as standby until real I/O occurs).
		prev = driveIOState{DevName: devName, IOCount: ioNow, LastIOUnix: 0, LastSampleUnix: nowUnix}
		tc.ioStates[devPath] = prev
		tc.saveIOStates()
		return prev, false
	}

	if prev.DevName != devName || ioNow < prev.IOCount {
		// USB hotplug/re-enumeration or host reboot counter reset.
		lastIO := prev.LastIOUnix
		if isFresh {
			lastIO = nowUnix
		}
		prev = driveIOState{DevName: devName, IOCount: ioNow, LastIOUnix: lastIO, LastSampleUnix: nowUnix}
		tc.ioStates[devPath] = prev
		tc.saveIOStates()
		return prev, false
	}

	if ioNow > prev.IOCount {
		delta := ioNow - prev.IOCount
		if isFresh {
			prev = driveIOState{DevName: devName, IOCount: ioNow, LastIOUnix: nowUnix, LastSampleUnix: nowUnix}
			tc.ioStates[devPath] = prev
			tc.saveIOStates()
			allowLiveSmart := sampleGap <= passiveLiveSmartMaxGap && delta >= passiveLiveSmartMinOps
			return prev, allowLiveSmart
		}
		// Stale baseline (e.g. legacy state without LastSampleUnix, or gap > 3m):
		// re-baseline WITHOUT bumping LastIOUnix and WITHOUT waking the drive.
		prev = driveIOState{DevName: devName, IOCount: ioNow, LastIOUnix: prev.LastIOUnix, LastSampleUnix: nowUnix}
		tc.ioStates[devPath] = prev
		tc.saveIOStates()
		return prev, false
	}

	// Idle (ioNow == prev.IOCount && prev.DevName == devName): update in-memory sample time only.
	prev.LastSampleUnix = nowUnix
	tc.ioStates[devPath] = prev
	return prev, false
}

// readPassiveDASDrive monitors drives behind USB-SATA bridges (like Realtek RTL9201DP)
// where ATA CHECK POWER MODE is unimplemented and smartctl -n standby ignores -n and
// physically spins up sleeping drives.
//
// Zero ATA/SMART commands are EVER issued while the drive is idle.
// Only genuine kernel /proc/diskstats read+write activity within a fresh sample window triggers
// a live SMART temp sample (throttled to 5 min and stopped immediately once I/O stops so the
// 30m spindown countdown is never reset).
func (tc *TelemetryCollector) readPassiveDASDrive(ctx context.Context, spec driveSpec) smartCacheEntry {
	devPath := spec.SmartByID
	standbyAfter := spec.StandbyAfter
	if standbyAfter <= 0 {
		standbyAfter = 30 * time.Minute
	}

	now := time.Now()
	prev, allowLiveSmart := tc.observePassiveDASIO(spec, now)

	// Determine whether drive is currently within its post-I/O active window or spun down
	isActive := false
	if prev.LastIOUnix > 0 {
		idleFor := now.Sub(time.Unix(prev.LastIOUnix, 0))
		if idleFor < standbyAfter {
			isActive = true
		}
	}

	if !isActive {
		entry := smartCacheEntry{
			at:    now,
			state: "STANDBY",
		}
		if last, ok := tc.lastTemps[devPath]; ok && last > 0 {
			v := last
			entry.tempC = &v
			entry.tempIsLast = true
		}
		tc.smartCache[devPath] = entry
		return entry
	}

	// Drive is ACTIVE due to real I/O. Only read live SMART temp if fresh I/O JUST happened
	// (so we never reset the standby timer once I/O goes quiet!) and at most once per 5m.
	cached, hasCached := tc.smartCache[devPath]
	if allowLiveSmart && (!hasCached || cached.state != "ACTIVE" || time.Since(cached.at) >= 5*time.Minute) {
		live := tc.runSmart(ctx, devPath, false)
		live.state = "ACTIVE"
		if live.tempC == nil {
			if last, ok := tc.lastTemps[devPath]; ok && last > 0 {
				v := last
				live.tempC = &v
				live.tempIsLast = true
			}
		}
		tc.smartCache[devPath] = live
		if postDev, postIO, okPost := tc.readDiskIOCount(devPath); okPost && postDev == prev.DevName && postIO > prev.IOCount {
			cur := tc.ioStates[devPath]
			cur.IOCount = postIO
			tc.ioStates[devPath] = cur
			tc.saveIOStates()
		}
		return live
	}

	// Drive is still in its post-I/O active cooldown window: return cached/last temp with ZERO smartctl calls.
	entry := smartCacheEntry{
		at:    now,
		state: "ACTIVE",
	}
	if hasCached && cached.tempC != nil {
		entry.tempC = cached.tempC
		entry.tempIsLast = cached.tempIsLast
		entry.loadCycles = cached.loadCycles
	} else if last, ok := tc.lastTemps[devPath]; ok && last > 0 {
		v := last
		entry.tempC = &v
		entry.tempIsLast = true
	}
	return entry
}

func (tc *TelemetryCollector) readSmartCached(ctx context.Context, devPath string) smartCacheEntry {
	// Check passive diskstats first: if already STANDBY and zero I/O occurred, skip smartctl for 15m
	devName, ioNow, okIO := tc.readDiskIOCount(devPath)
	prev, hadPrev := tc.ioStates[devPath]
	ioChanged := false
	if okIO {
		if !hadPrev || prev.DevName != devName || ioNow != prev.IOCount {
			ioChanged = hadPrev
			tc.ioStates[devPath] = driveIOState{DevName: devName, IOCount: ioNow, LastIOUnix: time.Now().Unix()}
			tc.saveIOStates()
		}
	}
	if cached, ok := tc.smartCache[devPath]; ok {
		ttl := 5 * time.Minute
		if cached.state == "STANDBY" && !ioChanged {
			ttl = 15 * time.Minute
		}
		if !ioChanged && time.Since(cached.at) < ttl {
			return cached
		}
		if ioChanged && time.Since(cached.at) < 30*time.Second {
			return cached
		}
	}
	entry := tc.runSmart(ctx, devPath, true)
	tc.smartCache[devPath] = entry
	return entry
}

func (tc *TelemetryCollector) runSmart(ctx context.Context, devPath string, checkStandby bool) smartCacheEntry {
	if tc.smartRunner != nil {
		return tc.smartRunner(ctx, devPath, checkStandby)
	}
	return tc.querySmartDirect(ctx, devPath, checkStandby)
}

func (tc *TelemetryCollector) querySmartDirect(ctx context.Context, devPath string, checkStandby bool) smartCacheEntry {
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	args := []string{"-A", devPath}
	if checkStandby {
		args = []string{"-n", "standby", "-A", devPath}
	}
	cmd := exec.CommandContext(cctx, "/usr/sbin/smartctl", args...)
	raw, err := cmd.CombinedOutput()
	text := string(raw)

	entry := smartCacheEntry{
		at:    time.Now(),
		state: "ACTIVE",
	}

	if checkStandby {
		isStandby := strings.Contains(strings.ToUpper(text), "STANDBY")
		if !isStandby && err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 2 {
				isStandby = true
			}
		}
		if isStandby {
			entry.state = "STANDBY"
			if last, ok := tc.lastTemps[devPath]; ok && last > 0 {
				v := last
				entry.tempC = &v
				entry.tempIsLast = true
			}
			return entry
		}
	}

	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}
		attr := fields[1]
		if attr == "Temperature_Celsius" || attr == "Airflow_Temperature_Cel" {
			if entry.tempC == nil {
				if v, err := strconv.Atoi(fields[9]); err == nil && v > 0 && v < 120 {
					entry.tempC = &v
					tc.saveLastTemp(devPath, v)
				}
			}
		}
		if attr == "Load_Cycle_Count" {
			if v, err := strconv.ParseInt(fields[9], 10, 64); err == nil {
				entry.loadCycles = &v
			}
		}
	}
	return entry
}

// InvalidateVPN clears the cached VPN and Gluetun PID state so the next read queries fresh state.
func (tc *TelemetryCollector) InvalidateVPN() {
	tc.mu.Lock()
	defer tc.mu.Unlock()
	tc.vpnCachedAt = time.Time{}
	tc.gluetunPID = 0
}

func (tc *TelemetryCollector) readTailscale(ctx context.Context) TailscaleInfo {
	if !tc.tsCachedAt.IsZero() && time.Since(tc.tsCachedAt) < 60*time.Second {
		return tc.tsCache
	}
	var out []byte
	var err error
	if tc.tsHTTP != nil {
		req, rErr := http.NewRequestWithContext(ctx, http.MethodGet, "http://local-tailscaled.sock/localapi/v0/status", nil)
		if rErr == nil {
			resp, dErr := tc.tsHTTP.Do(req)
			if dErr == nil {
				if resp.StatusCode == 200 {
					out, err = io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
				} else {
					err = fmt.Errorf("tailscaled HTTP %d", resp.StatusCode)
				}
				resp.Body.Close()
			} else {
				err = dErr
			}
		} else {
			err = rErr
		}
	} else {
		err = fmt.Errorf("tailscaled socket client unset")
	}
	if err != nil || len(out) == 0 {
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		out, err = exec.CommandContext(cctx, "/usr/bin/tailscale", "status", "--json").Output()
		cancel()
		if err != nil {
			return tc.tsCache
		}
	}
	var parsed struct {
		Self struct {
			HostName     string   `json:"HostName"`
			TailscaleIPs []string `json:"TailscaleIPs"`
		} `json:"Self"`
		Peer map[string]struct {
			HostName     string   `json:"HostName"`
			Online       bool     `json:"Online"`
			TailscaleIPs []string `json:"TailscaleIPs"`
		} `json:"Peer"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return tc.tsCache
	}
	info := TailscaleInfo{
		SelfName: parsed.Self.HostName,
	}
	if len(parsed.Self.TailscaleIPs) > 0 {
		info.SelfIP = parsed.Self.TailscaleIPs[0]
	}
	var piPeer, gwPeer *TailscalePeer
	for _, p := range parsed.Peer {
		if p.Online {
			info.OnlinePeers++
		}
		ip := ""
		if len(p.TailscaleIPs) > 0 {
			ip = p.TailscaleIPs[0]
		}
		low := strings.ToLower(p.HostName)
		if low == "pi400" {
			piPeer = &TailscalePeer{Name: p.HostName, IP: ip, Online: p.Online}
		} else if low == "aj-gw" {
			gwPeer = &TailscalePeer{Name: p.HostName, IP: ip, Online: p.Online}
		}
	}
	if gwPeer != nil {
		info.KeyPeers = append(info.KeyPeers, *gwPeer)
	}
	if piPeer != nil {
		info.KeyPeers = append(info.KeyPeers, *piPeer)
	}
	tc.tsCache = info
	tc.tsCachedAt = time.Now()
	return info
}

func (tc *TelemetryCollector) readGluetunProcFiles(pid int) (string, string, bool) {
	if pid <= 0 {
		return "", "", false
	}
	prefix := tc.gluetunProcRootPrefix
	if prefix == "" {
		prefix = "/proc"
	}
	base := filepath.Join(prefix, strconv.Itoa(pid), "root", "tmp", "gluetun")
	ipB, err := os.ReadFile(filepath.Join(base, "ip"))
	if err != nil {
		return "", "", false
	}
	portB, _ := os.ReadFile(filepath.Join(base, "forwarded_port"))
	return strings.TrimSpace(string(ipB)), strings.TrimSpace(string(portB)), true
}

func (tc *TelemetryCollector) readVPN(ctx context.Context) VPNInfo {
	if !tc.vpnCachedAt.IsZero() && time.Since(tc.vpnCachedAt) < 60*time.Second {
		return tc.vpnCache
	}
	info := VPNInfo{}

	// 1. Fast zero-fork path: read /proc/<pid>/root/tmp/gluetun/* directly using cached PID
	if ip, port, ok := tc.readGluetunProcFiles(tc.gluetunPID); ok {
		if ip != "" {
			info.Running = true
			info.PublicIP = ip
			info.ForwardedPort = port
		}
		tc.vpnCache = info
		tc.vpnCachedAt = time.Now()
		return info
	}

	// 2. Refresh Gluetun PID over Docker unix socket
	if tc.docker != nil {
		pid, running, err := tc.docker.GetContainerPID(ctx, "gluetun")
		if err == nil {
			if !running || pid <= 0 {
				tc.gluetunPID = 0
				tc.vpnCache = info
				tc.vpnCachedAt = time.Now()
				return info
			}
			tc.gluetunPID = pid
			if ip, port, ok := tc.readGluetunProcFiles(pid); ok {
				if ip != "" {
					info.Running = true
					info.PublicIP = ip
					info.ForwardedPort = port
				}
				tc.vpnCache = info
				tc.vpnCachedAt = time.Now()
				return info
			}
		}

		// 3. Fallback if container is running but /proc/<pid>/root was inaccessible
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		out, err := tc.docker.ExecSimple(cctx, "gluetun", []string{"sh", "-c", "cat /tmp/gluetun/ip 2>/dev/null; echo '|'; cat /tmp/gluetun/forwarded_port 2>/dev/null"})
		cancel()
		if err == nil {
			parts := strings.SplitN(out, "|", 2)
			ip := strings.TrimSpace(parts[0])
			port := ""
			if len(parts) > 1 {
				port = strings.TrimSpace(parts[1])
			}
			if ip != "" {
				info.Running = true
				info.PublicIP = ip
				info.ForwardedPort = port
			}
		}
	}
	tc.vpnCache = info
	tc.vpnCachedAt = time.Now()
	return info
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
