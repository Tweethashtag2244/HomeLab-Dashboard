package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPassiveDASDriveZeroWake(t *testing.T) {
	dir := t.TempDir()
	fakeDev := filepath.Join(dir, "sde")
	if err := os.WriteFile(fakeDev, nil, 0644); err != nil {
		t.Fatal(err)
	}
	fakeByID := filepath.Join(dir, "ata-ST1000DM010_TEST")
	if err := os.Symlink(fakeDev, fakeByID); err != nil {
		t.Fatal(err)
	}
	diskstats := filepath.Join(dir, "diskstats")
	writeStats := func(reads, writes string) {
		line := "   8      64 sde " + reads + " 0 0 0 " + writes + " 0 0 0 0 0 0\n"
		if err := os.WriteFile(diskstats, []byte(line), 0644); err != nil {
			t.Fatal(err)
		}
	}
	writeStats("4121", "503")

	smartCalls := 0
	tc := &TelemetryCollector{
		smartCache:    map[string]smartCacheEntry{},
		lastTemps:     map[string]int{fakeByID: 46},
		lastTempsPath: filepath.Join(dir, "temps.json"),
		ioStates:      map[string]driveIOState{},
		ioStatesPath:  filepath.Join(dir, "io.json"),
		diskstatsPath: diskstats,
		smartRunner: func(ctx context.Context, devPath string, checkStandby bool) smartCacheEntry {
			smartCalls++
			v := 44
			return smartCacheEntry{at: time.Now(), state: "ACTIVE", tempC: &v}
		},
	}

	spec := driveSpec{
		Name:             "prox-share-2 (DAS 1TB)",
		Kind:             "hdd",
		SmartByID:        fakeByID,
		NoCheckPowerMode: true,
		StandbyAfter:     30 * time.Minute,
	}

	// 1. Initial baseline poll: MUST NOT invoke smartctl, MUST report STANDBY with ~46C
	e1 := tc.readPassiveDASDrive(context.Background(), spec)
	if smartCalls != 0 {
		t.Fatalf("expected 0 smartctl calls on initial idle poll, got %d", smartCalls)
	}
	if e1.state != "STANDBY" || e1.tempC == nil || *e1.tempC != 46 || !e1.tempIsLast {
		t.Fatalf("expected STANDBY ~46C, got %+v", e1)
	}

	// 2. Repeated idle poll with unchanged diskstats: still 0 smartctl calls
	e2 := tc.readPassiveDASDrive(context.Background(), spec)
	if smartCalls != 0 || e2.state != "STANDBY" {
		t.Fatalf("expected 0 smartctl calls and STANDBY, got calls=%d state=%s", smartCalls, e2.state)
	}

	// 3. Real disk I/O occurs -> transitions to ACTIVE and reads live temp ONCE
	writeStats("4125", "504")
	e3 := tc.readPassiveDASDrive(context.Background(), spec)
	if smartCalls != 1 || e3.state != "ACTIVE" || e3.tempC == nil || *e3.tempC != 44 || e3.tempIsLast {
		t.Fatalf("expected 1 live smartctl call and ACTIVE 44C, got calls=%d entry=%+v", smartCalls, e3)
	}

	// 4. I/O stops -> stays ACTIVE during cooldown with ZERO further smartctl calls (never resets 30m standby timer!)
	e4 := tc.readPassiveDASDrive(context.Background(), spec)
	if smartCalls != 1 || e4.state != "ACTIVE" {
		t.Fatalf("expected no extra smartctl call during idle cooldown, got calls=%d state=%s", smartCalls, e4.state)
	}

	// 5. After 31 minutes of zero I/O -> cleanly transitions back to STANDBY with ZERO smartctl calls
	st := tc.ioStates[fakeByID]
	st.LastIOUnix = time.Now().Add(-31 * time.Minute).Unix()
	tc.ioStates[fakeByID] = st
	e5 := tc.readPassiveDASDrive(context.Background(), spec)
	if smartCalls != 1 || e5.state != "STANDBY" || !e5.tempIsLast {
		t.Fatalf("expected STANDBY after 31m idle with 0 smartctl calls, got calls=%d entry=%+v", smartCalls, e5)
	}
}

func TestTelemetryFastDeltaAndProcGluetun(t *testing.T) {
	dir := t.TempDir()
	pidDir := filepath.Join(dir, "12345", "root", "tmp", "gluetun")
	if err := os.MkdirAll(pidDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pidDir, "ip"), []byte("198.51.100.42\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pidDir, "forwarded_port"), []byte("54321\n"), 0644); err != nil {
		t.Fatal(err)
	}

	tc := &TelemetryCollector{
		smartCache:            map[string]smartCacheEntry{},
		lastTemps:             map[string]int{},
		ioStates:              map[string]driveIOState{},
		diskstatsPath:         filepath.Join(dir, "missing-diskstats"),
		gluetunPID:            12345,
		gluetunProcRootPrefix: dir,
		wolCached:             "g",
		wolCachedAt:           time.Now(),
		tsCachedAt:            time.Now(),
	}

	vpn := tc.GetVPN(context.Background())
	if !vpn.Running || vpn.PublicIP != "198.51.100.42" || vpn.ForwardedPort != "54321" {
		t.Fatalf("expected direct /proc read for gluetun, got %+v", vpn)
	}
	tc.InvalidateVPN()
	if tc.gluetunPID != 0 || !tc.vpnCachedAt.IsZero() {
		t.Fatalf("expected InvalidateVPN to clear PID and timestamp")
	}

	// First Collect runs short baseline window; second Collect uses fast zero-sleep delta
	_ = tc.Collect(context.Background())
	if tc.prevSampleAt.IsZero() {
		t.Fatalf("expected prevSampleAt recorded on initial Collect")
	}
	tc.prevSampleAt = time.Now().Add(-3 * time.Second)
	tc.lastSnapAt = time.Now().Add(-3 * time.Second)
	start := time.Now()
	snap2 := tc.Collect(context.Background())
	elapsed := time.Since(start)
	if elapsed > 100*time.Millisecond {
		t.Fatalf("expected fast-delta Collect without 150ms sleep, took %v", elapsed)
	}
	if snap2.Timestamp == 0 {
		t.Fatalf("expected valid snapshot timestamp")
	}
}
