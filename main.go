package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/load"
	"github.com/shirou/gopsutil/v3/mem"
	gopsutilnet "github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
)

// Build-time variables injected via -ldflags.
var (
	version   = "dev"
	commit    = "unknown"
	buildDate = "unknown"
)

// envOr returns the value of the environment variable key, or def if unset.
func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// ── CLI flags ────────────────────────────────────────────────────────────────

var (
	listenAddr    = flag.String("web.listen-address", envOr("GAMESVR_LISTEN", ":9108"), "Address to listen on (env: GAMESVR_LISTEN)")
	collectPeriod = flag.Duration("collect.interval", 5*time.Second, "Metrics collection interval")
	gamePortsFlag = flag.String("game.ports", envOr("GAMESVR_PORTS", ""), "Comma-separated game ports to monitor, e.g. 27015,25565 (env: GAMESVR_PORTS)")
	gameProcFlag  = flag.String("game.processes", envOr("GAMESVR_PROCS", ""), "Comma-separated game process names to monitor, e.g. srcds,java (env: GAMESVR_PROCS)")
	logLevelFlag  = flag.String("log.level", "info", "Log level: debug, info, warn, error")
	showVersion   = flag.Bool("version", false, "Print version and exit")
)

// ── Prometheus metrics ───────────────────────────────────────────────────────

var (
	// Info / identification
	hostnameMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_info_hostname", Help: "Server hostname (value=1)"},
		[]string{"hostname"},
	)
	cpuInfoMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_info_cpu", Help: "CPU information (value=1)"},
		[]string{"architecture", "cores", "mhz", "model_name", "vendor"},
	)
	motherboardInfoMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_info_motherboard", Help: "Motherboard information (value=1)"},
		[]string{"manufacturer", "product", "serial"},
	)
	osInfoMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_info_os", Help: "Operating system information (value=1)"},
		[]string{"codename", "os", "version", "build", "architecture"},
	)
	serverTimeMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_info_time", Help: "Server Unix timestamp"},
		[]string{"timezone", "ntp"},
	)

	// CPU
	cpuUsageMetric = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "game_cpu_usage_percent", Help: "Average CPU usage across all cores (%)"},
	)
	// FIX: available (idle+iowait) and idle (pure idle) are now computed separately from cpu.Times deltas.
	cpuAvailableMetric = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "game_cpu_available_percent", Help: "CPU available percent (idle + iowait)"},
	)
	cpuIdleMetric = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "game_cpu_idle_percent", Help: "CPU idle percent (excludes iowait)"},
	)
	// NEW: per-core usage
	cpuPerCoreMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_cpu_core_usage_percent", Help: "Per-core CPU usage (%)"},
		[]string{"core"},
	)

	// Disk
	diskSizeMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_disk_size_bytes", Help: "Total disk size in bytes"},
		[]string{"device", "mountpoint", "fstype"},
	)
	diskUsagePercentMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_disk_usage_percent", Help: "Disk usage (%)"},
		[]string{"device", "mountpoint", "fstype"},
	)
	diskUsageBytesMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_disk_usage_bytes", Help: "Disk used bytes"},
		[]string{"device", "mountpoint", "fstype"},
	)
	diskAvailableBytesMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_disk_available_bytes", Help: "Disk available bytes"},
		[]string{"device", "mountpoint", "fstype"},
	)
	diskAvailablePercentMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_disk_available_percent", Help: "Disk available (%)"},
		[]string{"device", "mountpoint", "fstype"},
	)
	// FIX: was double-counting cumulative OS values; now adds deltas only.
	diskPerformanceMetric = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "game_disk_performance", Help: "Disk I/O bytes and ops (delta per interval)"},
		[]string{"type", "device", "unit"},
	)

	// Memory
	memoryUsageMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_memory", Help: "RAM usage (bytes and %)"},
		[]string{"type", "unit"},
	)
	// NEW: swap usage
	swapMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_swap", Help: "Swap usage (bytes and %)"},
		[]string{"type", "unit"},
	)

	// Network
	netstatConnectionsMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_netstat", Help: "Network connection count by state"},
		[]string{"protocol", "port", "process", "state"},
	)
	// FIX: was double-counting cumulative OS values; now adds deltas only.
	networkActivityMetric = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "game_network", Help: "Network I/O bytes and packets (delta per interval)"},
		[]string{"activity", "interface", "ipaddress", "unit"},
	)
	// NEW: TCP error counters from /proc/net/snmp (Linux only, silently skipped elsewhere)
	tcpErrorsMetric = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "game_tcp_errors", Help: "TCP error counters (RetransSegs, InErrs, OutRsts, AttemptFails)"},
		[]string{"type"},
	)

	// Firewall
	// FIX: chain was never populated due to ordering bug; target was line-number not rule target.
	firewallRulesMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_firewall_status", Help: "Firewall rule status (1=ACCEPT, 0=DROP/REJECT)"},
		[]string{"chain", "target", "protocol", "source", "destination", "port", "multiport", "options"},
	)

	// System
	systemLoadMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_system_load", Help: "System load averages"},
		[]string{"period"},
	)
	processUptimeMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_process_uptime", Help: "Uptime in seconds for all listening processes"},
		[]string{"port", "process_name", "pid"},
	)

	// Game-server specific (only emitted when --game.ports / --game.processes are set)
	// NEW: port health
	portListeningMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_port_listening", Help: "1 if the configured game port is in LISTEN state"},
		[]string{"port", "process"},
	)
	// NEW: player connection count (unique source IPs per game port)
	playerConnectionsMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_player_connections", Help: "Estimated active players (unique src IPs) per game port"},
		[]string{"port"},
	)
	// NEW: per-process metrics for game processes
	gameProcessCPUMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_process_cpu_percent", Help: "CPU usage of monitored game process (%)"},
		[]string{"process_name", "pid", "ports"},
	)
	gameProcessMemoryMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_process_memory_bytes", Help: "RSS memory of monitored game process (bytes)"},
		[]string{"process_name", "pid", "ports"},
	)
	gameProcessUptimeMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_process_uptime_seconds", Help: "Game process uptime in seconds"},
		[]string{"process_name", "pid", "ports"},
	)
	// NEW: restart detection
	gameProcessRestartMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "game_process_restart_total", Help: "Times the game process has restarted since exporter start"},
		[]string{"process_name", "ports"},
	)
)

func init() {
	prometheus.MustRegister(
		hostnameMetric, cpuInfoMetric, motherboardInfoMetric, osInfoMetric, serverTimeMetric,
		cpuUsageMetric, cpuAvailableMetric, cpuIdleMetric, cpuPerCoreMetric,
		diskSizeMetric, diskUsagePercentMetric, diskUsageBytesMetric,
		diskAvailableBytesMetric, diskAvailablePercentMetric, diskPerformanceMetric,
		memoryUsageMetric, swapMetric,
		netstatConnectionsMetric, networkActivityMetric, tcpErrorsMetric,
		firewallRulesMetric,
		systemLoadMetric, processUptimeMetric,
		portListeningMetric, playerConnectionsMetric,
		gameProcessCPUMetric, gameProcessMemoryMetric,
		gameProcessUptimeMetric, gameProcessRestartMetric,
	)
}

// ── Collector ────────────────────────────────────────────────────────────────

type collector struct {
	// State for counter delta tracking (prevents double-counting cumulative OS values)
	prevDiskIO   map[string]disk.IOCountersStat
	prevNetIO    map[string]gopsutilnet.IOCountersStat
	prevTCPStats map[string]uint64

	// CPU time snapshot for computing idle vs iowait separately
	prevCPUTimes []cpu.TimesStat

	// NTP status is slow to check; cache for 1 minute
	ntpStatus    string
	ntpCheckedAt time.Time

	// Process restart tracking: key = "name:portsLabel"
	prevProcPIDs  map[string]int32
	restartCounts map[string]float64

	// Configured game targets
	gamePorts     map[string]struct{}
	gameProcesses map[string]struct{}

	startTime time.Time
}

func newCollector(ports, procs string) *collector {
	c := &collector{
		prevDiskIO:    make(map[string]disk.IOCountersStat),
		prevNetIO:     make(map[string]gopsutilnet.IOCountersStat),
		prevTCPStats:  make(map[string]uint64),
		prevProcPIDs:  make(map[string]int32),
		restartCounts: make(map[string]float64),
		gamePorts:     make(map[string]struct{}),
		gameProcesses: make(map[string]struct{}),
		startTime:     time.Now(),
	}
	for _, p := range strings.Split(ports, ",") {
		if p = strings.TrimSpace(p); p != "" {
			c.gamePorts[p] = struct{}{}
		}
	}
	for _, p := range strings.Split(procs, ",") {
		if p = strings.TrimSpace(p); p != "" {
			c.gameProcesses[p] = struct{}{}
		}
	}
	return c
}

// ── Collection methods ───────────────────────────────────────────────────────

func (c *collector) collectHostname() {
	hostname, err := os.Hostname()
	if err != nil {
		slog.Error("failed to get hostname", "err", err)
		return
	}
	hostnameMetric.WithLabelValues(hostname).Set(1)
}

// collectCPUMetrics collects aggregate + per-core usage and computes idle vs
// available from cpu.Times deltas so the two values differ meaningfully.
func (c *collector) collectCPUMetrics() {
	// cpu.Percent(0, ...) is non-blocking: returns usage since the previous
	// call. The very first call returns 0 — acceptable as a cold-start artifact.
	perCore, err := cpu.Percent(0, true)
	if err != nil {
		slog.Error("failed to get cpu percent", "err", err)
		return
	}
	var total float64
	for i, usage := range perCore {
		cpuPerCoreMetric.WithLabelValues(strconv.Itoa(i)).Set(usage)
		total += usage
	}
	if len(perCore) > 0 {
		cpuUsageMetric.Set(total / float64(len(perCore)))
	}

	// Derive idle and available from raw CPU time deltas.
	times, err := cpu.Times(false)
	if err != nil || len(times) == 0 {
		return
	}
	t := times[0]
	if len(c.prevCPUTimes) > 0 {
		p := c.prevCPUTimes[0]
		totalDelta := (t.User + t.System + t.Idle + t.Iowait + t.Irq + t.Softirq + t.Steal + t.Nice) -
			(p.User + p.System + p.Idle + p.Iowait + p.Irq + p.Softirq + p.Steal + p.Nice)
		if totalDelta > 0 {
			cpuIdleMetric.Set(((t.Idle - p.Idle) / totalDelta) * 100)
			cpuAvailableMetric.Set(((t.Idle + t.Iowait - p.Idle - p.Iowait) / totalDelta) * 100)
		}
	}
	c.prevCPUTimes = times
}

// collectCPUInfo collects static CPU information.
// FIX: architecture label now uses host.KernelArch instead of ModelName.
func (c *collector) collectCPUInfo() {
	infos, err := cpu.Info()
	if err != nil || len(infos) == 0 {
		slog.Error("failed to get cpu info", "err", err)
		return
	}
	info := infos[0]

	arch := "unknown"
	if hi, err := host.Info(); err == nil {
		arch = hi.KernelArch
	}

	cpuInfoMetric.WithLabelValues(
		arch,
		strconv.FormatInt(int64(info.Cores), 10),
		strconv.FormatFloat(info.Mhz, 'f', 2, 64),
		info.ModelName,
		info.VendorID,
	).Set(1)
}

// readDMI reads a DMI field from sysfs (Linux only; returns "unknown" on other OSes).
func readDMI(field string) string {
	data, err := os.ReadFile("/sys/class/dmi/id/" + field)
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(data))
}

// collectMotherboardInfo reads real motherboard data from DMI sysfs.
// FIX: was always "Unknown" — now reads board_vendor, board_name, board_serial.
func (c *collector) collectMotherboardInfo() {
	motherboardInfoMetric.WithLabelValues(
		readDMI("board_vendor"),
		readDMI("board_name"),
		readDMI("board_serial"), // may be "unknown" without root
	).Set(1)
}

func (c *collector) collectOSInfo() {
	hi, err := host.Info()
	if err != nil {
		slog.Error("failed to get host info", "err", err)
		return
	}
	osInfoMetric.WithLabelValues(
		hi.PlatformVersion,
		hi.Platform,
		hi.KernelVersion,
		hi.KernelVersion,
		hi.KernelArch,
	).Set(1)
}

func (c *collector) collectDiskMetrics() {
	partitions, err := disk.Partitions(false)
	if err != nil {
		slog.Error("failed to get disk partitions", "err", err)
		return
	}
	for _, p := range partitions {
		usage, err := disk.Usage(p.Mountpoint)
		if err != nil {
			slog.Warn("failed to get disk usage", "device", p.Device, "err", err)
			continue
		}
		lv := []string{p.Device, p.Mountpoint, p.Fstype}
		diskSizeMetric.WithLabelValues(lv...).Set(float64(usage.Total))
		diskUsagePercentMetric.WithLabelValues(lv...).Set(usage.UsedPercent)
		diskUsageBytesMetric.WithLabelValues(lv...).Set(float64(usage.Used))
		diskAvailableBytesMetric.WithLabelValues(lv...).Set(float64(usage.Free))
		diskAvailablePercentMetric.WithLabelValues(lv...).Set(100 - usage.UsedPercent)
	}
}

// collectDiskPerformance tracks deltas so the counter only accumulates the
// increment since the last scrape, not the full cumulative OS total.
func (c *collector) collectDiskPerformance() {
	counters, err := disk.IOCounters()
	if err != nil {
		slog.Error("failed to get disk io counters", "err", err)
		return
	}
	for device, cur := range counters {
		prev := c.prevDiskIO[device]
		if d := cur.ReadBytes - prev.ReadBytes; d > 0 {
			diskPerformanceMetric.WithLabelValues("read", device, "bytes").Add(float64(d))
		}
		if d := cur.WriteBytes - prev.WriteBytes; d > 0 {
			diskPerformanceMetric.WithLabelValues("write", device, "bytes").Add(float64(d))
		}
		if d := cur.ReadCount - prev.ReadCount; d > 0 {
			diskPerformanceMetric.WithLabelValues("read", device, "iops").Add(float64(d))
		}
		if d := cur.WriteCount - prev.WriteCount; d > 0 {
			diskPerformanceMetric.WithLabelValues("write", device, "iops").Add(float64(d))
		}
		c.prevDiskIO[device] = cur
	}
}

// collectMemoryMetrics collects RAM and swap usage.
// NEW: adds swap metrics.
func (c *collector) collectMemoryMetrics() {
	vm, err := mem.VirtualMemory()
	if err != nil {
		slog.Error("failed to get virtual memory", "err", err)
		return
	}
	if vm.Total > 0 {
		memoryUsageMetric.WithLabelValues("total", "bytes").Set(float64(vm.Total))
		memoryUsageMetric.WithLabelValues("used", "bytes").Set(float64(vm.Used))
		memoryUsageMetric.WithLabelValues("available", "bytes").Set(float64(vm.Available))
		memoryUsageMetric.WithLabelValues("buff_cache", "bytes").Set(float64(vm.Buffers + vm.Cached))
		memoryUsageMetric.WithLabelValues("free", "bytes").Set(float64(vm.Free))
		memoryUsageMetric.WithLabelValues("used", "percent").Set(vm.UsedPercent)
		memoryUsageMetric.WithLabelValues("available", "percent").Set(100 - vm.UsedPercent)
		memoryUsageMetric.WithLabelValues("buff_cache", "percent").Set(float64(vm.Buffers+vm.Cached) / float64(vm.Total) * 100)
		memoryUsageMetric.WithLabelValues("free", "percent").Set(float64(vm.Free) / float64(vm.Total) * 100)
	}

	swap, err := mem.SwapMemory()
	if err != nil {
		slog.Warn("failed to get swap memory", "err", err)
		return
	}
	swapMetric.WithLabelValues("total", "bytes").Set(float64(swap.Total))
	swapMetric.WithLabelValues("used", "bytes").Set(float64(swap.Used))
	swapMetric.WithLabelValues("free", "bytes").Set(float64(swap.Free))
	if swap.Total > 0 {
		swapMetric.WithLabelValues("used", "percent").Set(swap.UsedPercent)
		swapMetric.WithLabelValues("free", "percent").Set(float64(swap.Free) / float64(swap.Total) * 100)
	}
}

// connKey is a typed key for connection grouping, replacing the fragile
// colon-joined string that broke when process names contained colons.
type connKey struct {
	protocol, port, process, state string
}

// collectNetstatConnections counts connections grouped by protocol/port/process/state.
// FIX: uses struct map key (not colon-joined string) and caches PID→name lookups.
func (c *collector) collectNetstatConnections() {
	conns, err := gopsutilnet.Connections("all")
	if err != nil {
		slog.Error("failed to get netstat connections", "err", err)
		return
	}

	// Cache PID→name so each process is looked up only once per cycle.
	pidNames := make(map[int32]string)
	getName := func(pid int32) string {
		if name, ok := pidNames[pid]; ok {
			return name
		}
		if pid <= 0 {
			return "unknown"
		}
		proc, err := process.NewProcess(pid)
		if err != nil {
			pidNames[pid] = "unknown"
			return "unknown"
		}
		name, err := proc.Name()
		if err != nil {
			name = "unknown"
		}
		pidNames[pid] = name
		return name
	}

	counts := make(map[connKey]int)
	for _, conn := range conns {
		proto := "unknown"
		switch conn.Type {
		case 1:
			proto = "tcp"
		case 2:
			proto = "udp"
		case 3:
			proto = "unix"
		}
		counts[connKey{
			protocol: proto,
			port:     strconv.FormatUint(uint64(conn.Laddr.Port), 10),
			process:  getName(conn.Pid),
			state:    conn.Status,
		}]++
	}

	for key, count := range counts {
		netstatConnectionsMetric.WithLabelValues(key.protocol, key.port, key.process, key.state).Set(float64(count))
	}
}

// collectNetworkActivity tracks deltas to avoid double-counting cumulative totals.
func (c *collector) collectNetworkActivity() {
	counters, err := gopsutilnet.IOCounters(true)
	if err != nil {
		slog.Error("failed to get network io counters", "err", err)
		return
	}

	ifaceIPs := make(map[string]string)
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			addrs, _ := iface.Addrs()
			for _, addr := range addrs {
				if ipNet, ok := addr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() && ipNet.IP.To4() != nil {
					ifaceIPs[iface.Name] = ipNet.IP.String()
					break
				}
			}
		}
	}

	for _, cur := range counters {
		prev := c.prevNetIO[cur.Name]
		ip := ifaceIPs[cur.Name]
		if ip == "" {
			ip = "unknown"
		}
		if d := cur.BytesRecv - prev.BytesRecv; d > 0 {
			networkActivityMetric.WithLabelValues("in", cur.Name, ip, "bps").Add(float64(d))
		}
		if d := cur.BytesSent - prev.BytesSent; d > 0 {
			networkActivityMetric.WithLabelValues("out", cur.Name, ip, "bps").Add(float64(d))
		}
		if d := cur.PacketsRecv - prev.PacketsRecv; d > 0 {
			networkActivityMetric.WithLabelValues("in", cur.Name, ip, "pps").Add(float64(d))
		}
		if d := cur.PacketsSent - prev.PacketsSent; d > 0 {
			networkActivityMetric.WithLabelValues("out", cur.Name, ip, "pps").Add(float64(d))
		}
		c.prevNetIO[cur.Name] = cur
	}
}

// collectTCPErrors reads TCP counters from /proc/net/snmp (Linux only).
// High RetransSegs indicates packet loss — critical for multiplayer game quality.
// Silently skipped on non-Linux or when running without the required permissions.
func (c *collector) collectTCPErrors() {
	data, err := os.ReadFile("/proc/net/snmp")
	if err != nil {
		return
	}

	lines := strings.Split(string(data), "\n")
	var headers []string
	interested := map[string]bool{
		"RetransSegs":  true,
		"InErrs":       true,
		"OutRsts":      true,
		"AttemptFails": true,
	}

	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.TrimSuffix(fields[0], ":") != "Tcp" {
			continue
		}
		if headers == nil {
			headers = fields[1:]
			continue
		}
		vals := fields[1:]
		for i, name := range headers {
			if !interested[name] || i >= len(vals) {
				continue
			}
			v, err := strconv.ParseUint(vals[i], 10, 64)
			if err != nil {
				continue
			}
			prev := c.prevTCPStats[name]
			if v >= prev {
				tcpErrorsMetric.WithLabelValues(name).Add(float64(v - prev))
			}
			c.prevTCPStats[name] = v
		}
		break
	}
}

// collectFirewallRules parses iptables rules.
// FIX: chain was never updated (ordering bug); target was the line-number not the action.
//
//	Removed --line-numbers so field indices are correct (target=fields[0]).
func (c *collector) collectFirewallRules() {
	out, err := exec.Command("iptables", "-L", "-n").Output()
	if err != nil {
		slog.Warn("iptables unavailable (skipping firewall metrics)", "err", err)
		return
	}

	currentChain := ""
	ruleCount := 0

	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Chain header must be detected FIRST to update currentChain.
		if strings.HasPrefix(line, "Chain ") {
			if parts := strings.Fields(line); len(parts) >= 2 {
				currentChain = parts[1]
			}
			continue
		}
		// Skip the column-header row.
		if strings.HasPrefix(line, "target") {
			continue
		}

		// Rule line: target prot opt source destination [options...]
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		target := fields[0]
		protocol := fields[1]
		source := fields[3]
		destination := fields[4]

		port, multiport, options := "all", "null", "null"
		if len(fields) > 5 {
			rest := strings.Join(fields[5:], " ")
			if idx := strings.Index(rest, "dports "); idx >= 0 {
				s := rest[idx+7:]
				if end := strings.IndexByte(s, ' '); end >= 0 {
					multiport = s[:end]
				} else {
					multiport = s
				}
				port = "null"
			} else if idx := strings.Index(rest, "dpt:"); idx >= 0 {
				s := rest[idx+4:]
				if end := strings.IndexByte(s, ' '); end >= 0 {
					port = s[:end]
				} else {
					port = s
				}
			}
			if idx := strings.Index(rest, "state "); idx >= 0 {
				s := rest[idx+6:]
				if end := strings.IndexByte(s, ' '); end >= 0 {
					options = s[:end]
				} else {
					options = s
				}
			}
		}

		status := 0.0
		if target == "ACCEPT" {
			status = 1.0
		}
		firewallRulesMetric.WithLabelValues(currentChain, target, protocol, source, destination, port, multiport, options).Set(status)
		ruleCount++
	}
	slog.Debug("collected firewall rules", "count", ruleCount)
}

// collectProcessMetrics is the main process collector. It fetches all
// connections once, then only calls process.NewProcess for PIDs that actually
// have listening sockets — avoiding the expensive O(all-processes) loop.
//
// For each listening process:
//   - emits game_process_uptime (all listeners)
//   - if the port is a configured game port: emits game_process_*, port health,
//     player connections, and restart detection
//
// If --game.processes is set, also monitors those processes by name.
func (c *collector) collectProcessMetrics() {
	allConns, err := gopsutilnet.Connections("all")
	if err != nil {
		slog.Error("failed to get connections for process metrics", "err", err)
		return
	}

	// Single pass over connections to build efficient lookup tables.
	pidListening := make(map[int32][]string)  // pid -> all ports it LISTENs on
	pidGamePorts := make(map[int32][]string)   // pid -> game ports only
	playersByPort := make(map[string]map[string]struct{})

	for _, conn := range allConns {
		if conn.Laddr.Port == 0 {
			continue
		}
		portStr := strconv.FormatUint(uint64(conn.Laddr.Port), 10)
		if conn.Status == "LISTEN" && conn.Pid > 0 {
			pidListening[conn.Pid] = append(pidListening[conn.Pid], portStr)
			if _, ok := c.gamePorts[portStr]; ok {
				pidGamePorts[conn.Pid] = append(pidGamePorts[conn.Pid], portStr)
			}
		}
		if conn.Status == "ESTABLISHED" && conn.Raddr.IP != "" {
			if _, ok := c.gamePorts[portStr]; ok {
				if playersByPort[portStr] == nil {
					playersByPort[portStr] = make(map[string]struct{})
				}
				playersByPort[portStr][conn.Raddr.IP] = struct{}{}
			}
		}
	}

	portListeningProcess := make(map[string]string)
	now := time.Now().Unix()

	// Only look up processes that have at least one listening port.
	for pid, listeningPorts := range pidListening {
		proc, err := process.NewProcess(pid)
		if err != nil {
			continue
		}
		name, err := proc.Name()
		if err != nil {
			continue
		}
		ct, err := proc.CreateTime()
		if err != nil {
			continue
		}
		uptime := now - ct/1000
		pidStr := strconv.FormatInt(int64(pid), 10)

		// General uptime for all listening processes (original behaviour).
		for _, port := range listeningPorts {
			processUptimeMetric.WithLabelValues(port, name, pidStr).Set(float64(uptime))
		}

		gamePorts := pidGamePorts[pid]
		if len(gamePorts) == 0 {
			continue
		}

		portsLabel := strings.Join(gamePorts, ",")
		for _, port := range gamePorts {
			portListeningProcess[port] = name
		}

		if cpuPct, err := proc.CPUPercent(); err == nil {
			gameProcessCPUMetric.WithLabelValues(name, pidStr, portsLabel).Set(cpuPct)
		}
		if mi, err := proc.MemoryInfo(); err == nil {
			gameProcessMemoryMetric.WithLabelValues(name, pidStr, portsLabel).Set(float64(mi.RSS))
		}
		gameProcessUptimeMetric.WithLabelValues(name, pidStr, portsLabel).Set(float64(uptime))

		// Restart detection: if the PID changed for the same name+ports key, count a restart.
		restartKey := name + ":" + portsLabel
		if prevPID, exists := c.prevProcPIDs[restartKey]; exists && prevPID != pid {
			c.restartCounts[restartKey]++
		}
		c.prevProcPIDs[restartKey] = pid
		gameProcessRestartMetric.WithLabelValues(name, portsLabel).Set(c.restartCounts[restartKey])
	}

	// Monitor processes by name (only when --game.processes is set and the
	// process isn't already tracked via a game port above).
	if len(c.gameProcesses) > 0 {
		procs, err := process.Processes()
		if err == nil {
			for _, proc := range procs {
				name, err := proc.Name()
				if err != nil {
					continue
				}
				if _, ok := c.gameProcesses[name]; !ok {
					continue
				}
				if len(pidGamePorts[proc.Pid]) > 0 {
					continue // already tracked via port
				}
				pidStr := strconv.FormatInt(int64(proc.Pid), 10)
				if cpuPct, err := proc.CPUPercent(); err == nil {
					gameProcessCPUMetric.WithLabelValues(name, pidStr, "n/a").Set(cpuPct)
				}
				if mi, err := proc.MemoryInfo(); err == nil {
					gameProcessMemoryMetric.WithLabelValues(name, pidStr, "n/a").Set(float64(mi.RSS))
				}
				if ct, err := proc.CreateTime(); err == nil {
					gameProcessUptimeMetric.WithLabelValues(name, pidStr, "n/a").Set(float64(now - ct/1000))
				}
				restartKey := name + ":n/a"
				if prevPID, exists := c.prevProcPIDs[restartKey]; exists && prevPID != proc.Pid {
					c.restartCounts[restartKey]++
				}
				c.prevProcPIDs[restartKey] = proc.Pid
				gameProcessRestartMetric.WithLabelValues(name, "n/a").Set(c.restartCounts[restartKey])
			}
		}
	}

	// Emit player connection counts.
	for port, ips := range playersByPort {
		playerConnectionsMetric.WithLabelValues(port).Set(float64(len(ips)))
	}

	// Emit port listening status for every configured game port.
	for port := range c.gamePorts {
		if procName := portListeningProcess[port]; procName != "" {
			portListeningMetric.WithLabelValues(port, procName).Set(1)
		} else {
			portListeningMetric.WithLabelValues(port, "none").Set(0)
		}
	}
}

// collectServerTime records the current Unix timestamp with timezone metadata.
// FIX: NTP status is cached for 1 minute to avoid spawning a shell every 5 s.
func (c *collector) collectServerTime() {
	now := time.Now()

	if c.ntpStatus == "" || time.Since(c.ntpCheckedAt) > time.Minute {
		c.ntpStatus = "disabled"
		// timedatectl (systemd): preferred method
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := exec.CommandContext(ctx, "timedatectl", "show", "--property=NTPSynchronized", "--value").Output()
		cancel()
		if err == nil && strings.TrimSpace(string(out)) == "yes" {
			c.ntpStatus = "enabled"
		} else {
			// Fallback: ntpq presence implies NTP daemon is running
			ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
			if exec.CommandContext(ctx2, "ntpq", "-p").Run() == nil {
				c.ntpStatus = "enabled"
			}
			cancel2()
		}
		c.ntpCheckedAt = now
	}

	_, offset := now.Zone()
	offsetHours := offset / 3600
	offsetMins := (offset % 3600) / 60
	var offsetStr string
	if offsetHours >= 0 {
		offsetStr = fmt.Sprintf("+%02d%02d", offsetHours, offsetMins)
	} else {
		offsetStr = fmt.Sprintf("-%02d%02d", -offsetHours, offsetMins)
	}
	tz := fmt.Sprintf("%s (%s)", now.Location().String(), offsetStr)
	serverTimeMetric.WithLabelValues(tz, c.ntpStatus).Set(float64(now.Unix()))
}

func (c *collector) collectSystemLoad() {
	avg, err := load.Avg()
	if err != nil {
		slog.Error("failed to get system load", "err", err)
		return
	}
	systemLoadMetric.WithLabelValues("1m").Set(avg.Load1)
	systemLoadMetric.WithLabelValues("5m").Set(avg.Load5)
	systemLoadMetric.WithLabelValues("15m").Set(avg.Load15)
}

func (c *collector) collectAll() {
	c.collectHostname()
	c.collectCPUMetrics()
	c.collectCPUInfo()
	c.collectMotherboardInfo()
	c.collectOSInfo()
	c.collectDiskMetrics()
	c.collectDiskPerformance()
	c.collectMemoryMetrics()
	c.collectNetstatConnections()
	c.collectNetworkActivity()
	c.collectTCPErrors()
	c.collectFirewallRules()
	c.collectProcessMetrics()
	c.collectServerTime()
	c.collectSystemLoad()
}

// ── Main ─────────────────────────────────────────────────────────────────────

func main() {
	flag.Parse()

	if *showVersion {
		fmt.Printf("gamesvr_exporter %s (commit=%s, built=%s)\n", version, commit, buildDate)
		os.Exit(0)
	}

	if *collectPeriod <= 0 {
		*collectPeriod = 5 * time.Second
	}

	// Structured logging
	var level slog.Level
	_ = level.UnmarshalText([]byte(*logLevelFlag))
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level})))

	slog.Info("game exporter starting",
		"version", version,
		"commit", commit,
		"built", buildDate,
		"listen", *listenAddr,
		"interval", collectPeriod.String(),
	)

	c := newCollector(*gamePortsFlag, *gameProcFlag)
	if len(c.gamePorts) > 0 {
		ports := make([]string, 0, len(c.gamePorts))
		for p := range c.gamePorts {
			ports = append(ports, p)
		}
		slog.Info("monitoring game ports", "ports", strings.Join(ports, ","))
	}
	if len(c.gameProcesses) > 0 {
		names := make([]string, 0, len(c.gameProcesses))
		for n := range c.gameProcesses {
			names = append(names, n)
		}
		slog.Info("monitoring game processes", "processes", strings.Join(names, ","))
	}

	// Initial collection establishes counter baselines (prevents a spike on first scrape).
	slog.Info("performing initial metrics collection")
	c.collectAll()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Periodic collection goroutine. Uses select so shutdown cancels cleanly.
	go func() {
		ticker := time.NewTicker(*collectPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				c.collectAll()
			case <-ctx.Done():
				return
			}
		}
	}()

	// HTTP handlers
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":         "ok",
			"version":        version,
			"commit":         commit,
			"built":          buildDate,
			"uptime_seconds": int64(time.Since(c.startTime).Seconds()),
		})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintln(w, `<html><body>
<h1>Game Server Exporter</h1>
<ul>
  <li><a href="/metrics">Metrics</a></li>
  <li><a href="/health">Health</a></li>
</ul>
</body></html>`)
	})

	srv := &http.Server{Addr: *listenAddr, Handler: mux}

	go func() {
		slog.Info("HTTP server ready", "metrics", "http://"+*listenAddr+"/metrics", "health", "http://"+*listenAddr+"/health")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("HTTP server error", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	slog.Info("shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful shutdown error", "err", err)
	}
	slog.Info("game exporter stopped")
}
