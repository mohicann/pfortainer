package pf

import (
	"encoding/binary"
	"testing"
	"time"
)

func TestParseKernVersion(t *testing.T) {
	for in, want := range map[string][2]string{
		"FreeBSD 15.1-RELEASE releng/15.1-n283562-96841ea08dcf GENERIC":    {"FreeBSD 15.1", "15.1-RELEASE"},
		"FreeBSD 15.1-RELEASE-p2 releng/15.1-n283562-96841ea08dcf GENERIC": {"FreeBSD 15.1", "15.1-RELEASE-p2"},
		"": {"", ""},
	} {
		if o, k := parseKernVersion(in); o != want[0] || k != want[1] {
			t.Errorf("%q → %q %q", in, o, k)
		}
	}
}

func TestParseXswdev(t *testing.T) {
	b := make([]byte, 32)
	binary.LittleEndian.PutUint32(b[0:], 2)
	binary.LittleEndian.PutUint64(b[8:], 0xffffffff)
	binary.LittleEndian.PutUint32(b[16:], 1)
	binary.LittleEndian.PutUint32(b[20:], 524288)
	binary.LittleEndian.PutUint32(b[24:], 256)
	if total, used, ok := parseXswdev(b); !ok || total != 524288 || used != 256 {
		t.Fatalf("xswdev %d %d %v", total, used, ok)
	}
	if _, _, ok := parseXswdev(b[:20]); ok {
		t.Fatal("짧은 버퍼는 거부")
	}
	b[0] = 1
	if _, _, ok := parseXswdev(b); ok {
		t.Fatal("모르는 버전은 거부")
	}
}

func TestFmtUptimeAndCPUPct(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Second: "0분", 59 * time.Minute: "59분", 13*time.Hour + 2*time.Minute: "13시간 2분", 42*time.Hour + 9*time.Minute: "1일 18시간 9분",
	} {
		if got := fmtUptime(d); got != want {
			t.Errorf("%v → %q", d, got)
		}
	}
	if u, s, i := cpuPct([4]float64{10, 1, 4, 1}); u != 11 || s != 5 || i != 84 {
		t.Fatalf("cpu %d %d %d", u, s, i)
	}
}
