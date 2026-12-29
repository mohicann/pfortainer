package pf

import (
	"encoding/binary"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/mohicann/pfortainer/internal/httpx"
)

// 시스템 정보: 커널 sysctl에서 직접 읽는다(2026-12 이전에는 Podman /libpod/info).
// jail 안에서도 CPU·메모리·스왑·부팅 시각은 호스트 값이 보인다. 호스트명만 jail 이름이라 hostd에 묻는다.

type hostMem struct{ Total, Free, SwapTotal, SwapUsed int64 }

func sysctlText(name string) string {
	b, _ := sysctlRaw(name)
	return strings.TrimRight(string(b), "\x00\n")
}

// parseKernVersion: "FreeBSD 15.1-RELEASE-p2 releng/..." → "FreeBSD 15.1", "15.1-RELEASE-p2".
// kern.osrelease는 jail마다 달리 보일 수 있어 호스트 커널 문자열을 쓴다.
func parseKernVersion(v string) (osLabel, kernel string) {
	f := strings.Fields(v)
	if len(f) < 2 {
		return strings.TrimSpace(v), ""
	}
	ver, _, _ := strings.Cut(f[1], "-")
	return f[0] + " " + ver, f[1]
}

// parseXswdev: struct xswdev v2 { u32 version; u64 dev; i32 flags, nblks, used } — 페이지 수.
func parseXswdev(b []byte) (total, used int64, ok bool) {
	if len(b) < 28 || binary.LittleEndian.Uint32(b) != 2 {
		return 0, 0, false
	}
	return int64(int32(binary.LittleEndian.Uint32(b[20:]))), int64(int32(binary.LittleEndian.Uint32(b[24:]))), true
}

func readHostMem() hostMem {
	ps := int64(sysctlUint("hw.pagesize"))
	m := hostMem{Total: int64(sysctlUint("hw.physmem")), Free: int64(sysctlUint("vm.stats.vm.v_free_count")) * ps}
	for i := 0; i < int(sysctlUint("vm.nswapdev")); i++ {
		b, _ := sysctlRaw("vm.swap_info", i)
		if t, u, ok := parseXswdev(b); ok {
			m.SwapTotal += t * ps
			m.SwapUsed += u * ps
		}
	}
	return m
}

func fmtUptime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	min := int64(d / time.Minute)
	days, hours, mins := min/1440, min/60%24, min%60
	switch {
	case days > 0:
		return fmt.Sprintf("%d일 %d시간 %d분", days, hours, mins)
	case hours > 0:
		return fmt.Sprintf("%d시간 %d분", hours, mins)
	}
	return fmt.Sprintf("%d분", mins)
}

func hostUptime() string {
	b, ok := sysctlRaw("kern.boottime") // struct timeval, sec이 앞
	if !ok || len(b) < 8 {
		return "-"
	}
	return fmtUptime(time.Since(time.Unix(int64(le64(b, 0)), 0)))
}

// cpuPct: 수집기의 최근 표본(user+nice, sys+intr, idle).
func cpuPct(c [4]float64) (user, system, idle int32) {
	u, s := c[0]+c[1], c[2]+c[3]
	return capPct(rround(u)), capPct(rround(s)), capPct(rround(100 - u - s))
}

func (mc *MetricsCollector) latestCPU() [4]float64 {
	mc.mu.Lock()
	defer mc.mu.Unlock()
	if len(mc.ring) == 0 {
		return [4]float64{}
	}
	return mc.ring[len(mc.ring)-1].CPU
}

func (a *App) hostName() string {
	if b, err := a.HC.GetAgent("/hostname"); err == nil {
		if n := strings.TrimSpace(string(b)); n != "" {
			return n
		}
	}
	n, _ := os.Hostname()
	return n
}

func (a *App) systemInfo(w http.ResponseWriter, r *http.Request) {
	u, ok := a.auth(w, r)
	if !ok {
		return
	}
	m := readHostMem()
	osLabel, kernel := parseKernVersion(sysctlText("kern.version"))
	used, swapFree := m.Total-m.Free, m.SwapTotal-m.SwapUsed
	s := SystemInfoVm{Hostname: a.hostName(), OS: osLabel, Kernel: kernel, Arch: sysctlText("hw.machine"), Uptime: hostUptime(),
		CpuModel: sysctlText("hw.model"), Cpus: int32(sysctlUint("hw.ncpu")),
		MemTotal: fmtBytes(m.Total), MemUsed: fmtBytes(used), MemFree: fmtBytes(m.Free), MemUsedPct: pct(used, m.Total),
		HasSwap: m.SwapTotal > 0, SwapTotal: fmtBytes(m.SwapTotal), SwapUsed: fmtBytes(m.SwapUsed), SwapFree: fmtBytes(swapFree), SwapUsedPct: pct(m.SwapUsed, m.SwapTotal)}
	s.CpuUser, s.CpuSystem, s.CpuIdle = cpuPct(a.MC.latestCPU())
	c := base("system", u)
	c["s"] = s
	page(w, 200, "system.html", c)
}

type systemStatsResp struct {
	CpuUser     int32  `json:"cpuUser"`
	CpuSystem   int32  `json:"cpuSystem"`
	CpuIdle     int32  `json:"cpuIdle"`
	MemTotal    string `json:"memTotal"`
	MemUsed     string `json:"memUsed"`
	MemFree     string `json:"memFree"`
	MemUsedPct  int32  `json:"memUsedPct"`
	HasSwap     bool   `json:"hasSwap"`
	SwapTotal   string `json:"swapTotal"`
	SwapUsed    string `json:"swapUsed"`
	SwapFree    string `json:"swapFree"`
	SwapUsedPct int32  `json:"swapUsedPct"`
}

func (a *App) systemStats(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.auth(w, r); !ok {
		return
	}
	m := readHostMem()
	used := m.Total - m.Free
	user, system, idle := cpuPct(a.MC.latestCPU())
	httpx.JSON(w, 200, systemStatsResp{user, system, idle,
		fmtBytes(m.Total), fmtBytes(used), fmtBytes(m.Free), pct(used, m.Total), m.SwapTotal > 0, fmtBytes(m.SwapTotal), fmtBytes(m.SwapUsed), fmtBytes(m.SwapTotal - m.SwapUsed), pct(m.SwapUsed, m.SwapTotal)})
}
