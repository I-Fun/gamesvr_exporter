package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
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

// Define Prometheus metrics
var (
	// Hostname metric
	hostnameMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_info_hostname",
			Help: "Hostname information",
		},
		[]string{"hostname"},
	)

	// CPU metrics
	cpuUsageMetric = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "game_cpu_usage_percent",
			Help: "CPU usage percentage",
		},
	)

	cpuAvailableMetric = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "game_cpu_available_percent",
			Help: "CPU available percentage",
		},
	)

	cpuIdleMetric = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "game_cpu_idle_percent",
			Help: "CPU idle percentage",
		},
	)

	// Disk metrics
	diskSizeMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_disk_size_bytes",
			Help: "Disk size in bytes",
		},
		[]string{"device", "mountpoint", "fstype"},
	)

	diskUsagePercentMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_disk_usage_percent",
			Help: "Disk usage percentage",
		},
		[]string{"device", "mountpoint", "fstype"},
	)

	diskUsageBytesMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_disk_usage_bytes",
			Help: "Disk usage in bytes",
		},
		[]string{"device", "mountpoint", "fstype"},
	)

	diskAvailableBytesMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_disk_available_bytes",
			Help: "Disk available space in bytes",
		},
		[]string{"device", "mountpoint", "fstype"},
	)

	diskAvailablePercentMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_disk_available_percent",
			Help: "Disk available space percentage",
		},
		[]string{"device", "mountpoint", "fstype"},
	)

	// Disk performance metrics
	diskPerformanceMetric = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "game_disk_performance",
			Help: "Disk performance metrics (read/write bytes and IOPS)",
		},
		[]string{"type", "device", "unit"},
	)

	// Firewall rules metric
	firewallRulesMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_firewall_status",
			Help: "Firewall rule status (1=allow, 0=reject/deny)",
		},
		[]string{"chain", "target", "protocol", "source", "destination", "port", "multiport", "options"},
	)

	// CPU info metrics
	cpuInfoMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_info_cpu",
			Help: "CPU information",
		},
		[]string{"architecture", "cores", "mhz", "model_name", "vendor"},
	)

	// Motherboard info metric
	motherboardInfoMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_info_motherboard",
			Help: "Motherboard information",
		},
		[]string{"manufacturer", "product", "serial"},
	)

	// OS info metric
	osInfoMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_info_os",
			Help: "Operating system information",
		},
		[]string{"codename", "os", "version", "build", "architecture"},
	)

	// Memory metrics
	memoryUsageMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_memory",
			Help: "Memory usage metrics (bytes and percentage)",
		},
		[]string{"type", "unit"},
	)

	// Network connections metric
	netstatConnectionsMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_netstat",
			Help: "Network connections count",
		},
		[]string{"protocol", "port", "process", "state"},
	)

	// Network activity metrics
	networkActivityMetric = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "game_network",
			Help: "Network activity metrics (bytes and packets per second)",
		},
		[]string{"activity", "interface", "ipaddress", "unit"},
	)

	// Process uptime metric
	processUptimeMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_process_uptime",
			Help: "Process uptime in seconds",
		},
		[]string{"port", "process_name", "pid"},
	)

	// Server time metrics
	serverTimeMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_info_time",
			Help: "Server current time as Unix timestamp",
		},
		[]string{"timezone", "ntp"},
	)

	// System load metrics
	systemLoadMetric = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "game_system_load",
			Help: "System load average",
		},
		[]string{"period"},
	)
)

func init() {
	// Register all metrics
	prometheus.MustRegister(hostnameMetric)
	prometheus.MustRegister(cpuUsageMetric)
	prometheus.MustRegister(cpuAvailableMetric)
	prometheus.MustRegister(cpuIdleMetric)
	prometheus.MustRegister(diskSizeMetric)
	prometheus.MustRegister(diskUsagePercentMetric)
	prometheus.MustRegister(diskUsageBytesMetric)
	prometheus.MustRegister(diskAvailableBytesMetric)
	prometheus.MustRegister(diskAvailablePercentMetric)
	prometheus.MustRegister(diskPerformanceMetric)
	prometheus.MustRegister(firewallRulesMetric)
	prometheus.MustRegister(cpuInfoMetric)
	prometheus.MustRegister(motherboardInfoMetric)
	prometheus.MustRegister(osInfoMetric)
	prometheus.MustRegister(memoryUsageMetric)
	prometheus.MustRegister(netstatConnectionsMetric)
	prometheus.MustRegister(networkActivityMetric)
	prometheus.MustRegister(processUptimeMetric)
	prometheus.MustRegister(serverTimeMetric)
	prometheus.MustRegister(systemLoadMetric)
}

func collectHostname() {
	hostname, err := os.Hostname()
	if err != nil {
		log.Printf("ERROR: Failed to get hostname: %v", err)
		return
	}
	hostnameMetric.WithLabelValues(hostname).Set(1)
}

func collectCPUMetrics() {
	cpuStats, err := cpu.Percent(time.Second, true)
	if err != nil {
		log.Printf("ERROR: Failed to get CPU stats: %v", err)
		return
	}

	if len(cpuStats) == 0 {
		log.Printf("WARN: No CPU stats returned")
		return
	}

	// Calculate average CPU usage across all cores
	var totalUsage float64
	for _, usage := range cpuStats {
		totalUsage += usage
	}
	avgUsage := totalUsage / float64(len(cpuStats))

	cpuUsageMetric.Set(avgUsage)
	cpuAvailableMetric.Set(100 - avgUsage)
	cpuIdleMetric.Set(100 - avgUsage)
}

func collectDiskMetrics() {
	partitions, err := disk.Partitions(false)
	if err != nil {
		log.Printf("ERROR: Failed to get disk partitions: %v", err)
		return
	}

	if len(partitions) == 0 {
		log.Printf("WARN: No disk partitions found")
		return
	}

	for _, partition := range partitions {
		usage, err := disk.Usage(partition.Mountpoint)
		if err != nil {
			log.Printf("WARN: Failed to get usage for partition %s (%s): %v", partition.Device, partition.Mountpoint, err)
			continue
		}

		labels := []string{partition.Device, partition.Mountpoint, partition.Fstype}
		
		diskSizeMetric.WithLabelValues(labels...).Set(float64(usage.Total))
		diskUsagePercentMetric.WithLabelValues(labels...).Set(usage.UsedPercent)
		diskUsageBytesMetric.WithLabelValues(labels...).Set(float64(usage.Used))
		diskAvailableBytesMetric.WithLabelValues(labels...).Set(float64(usage.Free))
		diskAvailablePercentMetric.WithLabelValues(labels...).Set(100 - usage.UsedPercent)
	}
}

func collectDiskPerformanceMetrics() {
	ioCounters, err := disk.IOCounters()
	if err != nil {
		log.Printf("ERROR: Failed to get disk IO counters: %v", err)
		return
	}

	if len(ioCounters) == 0 {
		log.Printf("WARN: No disk IO counters found")
		return
	}

	for device, ioCounter := range ioCounters {
		// Read bytes
		diskPerformanceMetric.WithLabelValues("read", device, "bytes").Add(float64(ioCounter.ReadBytes))
		// Write bytes
		diskPerformanceMetric.WithLabelValues("write", device, "bytes").Add(float64(ioCounter.WriteBytes))
		// Read IOPS
		diskPerformanceMetric.WithLabelValues("read", device, "iops").Add(float64(ioCounter.ReadCount))
		// Write IOPS
		diskPerformanceMetric.WithLabelValues("write", device, "iops").Add(float64(ioCounter.WriteCount))
	}
}

func collectFirewallRules() {
	cmd := exec.Command("iptables", "-L", "-n", "--line-numbers")
	output, err := cmd.Output()
	if err != nil {
		log.Printf("ERROR: Failed to get iptables rules (iptables command failed): %v", err)
		log.Printf("WARN: Make sure iptables is installed and accessible")
		return
	}

	lines := strings.Split(string(output), "\n")
	ruleCount := 0
	currentChain := ""
	
	for _, line := range lines {
		line = strings.TrimSpace(line)
		
		// Skip empty lines and headers
		if line == "" || strings.HasPrefix(line, "Chain") || strings.HasPrefix(line, "target") {
			continue
		}
		
		// Check if this is a chain name line
		if strings.HasPrefix(line, "Chain ") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				currentChain = parts[1]
			}
			continue
		}
		
		// Parse rule lines
		fields := strings.Fields(line)
		if len(fields) >= 6 {
			chain := currentChain
			target := fields[0]
			protocol := fields[1]
			source := fields[3]
			destination := fields[4]
			
			// Extract port and options from remaining fields
			port := "all"
			multiport := "null"
			options := "null"
			
			if len(fields) > 5 {
				remainingFields := fields[5:]
				remainingStr := strings.Join(remainingFields, " ")
				
				// Check for multiport
				if strings.Contains(remainingStr, "multiport dports") {
					multiportStart := strings.Index(remainingStr, "dports ") + 7
					multiportEnd := strings.Index(remainingStr[multiportStart:], " ")
					if multiportEnd == -1 {
						multiport = remainingStr[multiportStart:]
					} else {
						multiport = remainingStr[multiportStart : multiportStart+multiportEnd]
					}
					port = "null"
				} else if strings.Contains(remainingStr, "dpt:") {
					portStart := strings.Index(remainingStr, "dpt:") + 4
					portEnd := strings.Index(remainingStr[portStart:], " ")
					if portEnd == -1 {
						port = remainingStr[portStart:]
					} else {
						port = remainingStr[portStart : portStart+portEnd]
					}
				}
				
				// Extract other options (like state)
				if strings.Contains(remainingStr, "state ") {
					stateStart := strings.Index(remainingStr, "state ") + 6
					stateEnd := strings.Index(remainingStr[stateStart:], " ")
					if stateEnd == -1 {
						options = remainingStr[stateStart:]
					} else {
						options = remainingStr[stateStart : stateStart+stateEnd]
					}
				}
			}

			status := 0.0
			if target == "ACCEPT" {
				status = 1.0
			}

			firewallRulesMetric.WithLabelValues(chain, target, protocol, source, destination, port, multiport, options).Set(status)
			ruleCount++
		}
	}
	
	if ruleCount == 0 {
		log.Printf("WARN: No firewall rules found in iptables output")
	}
}

func collectCPUInfo() {
	cpuInfo, err := cpu.Info()
	if err != nil {
		log.Printf("ERROR: Failed to get CPU info: %v", err)
		return
	}

	if len(cpuInfo) == 0 {
		log.Printf("WARN: No CPU info returned")
		return
	}

	info := cpuInfo[0]
	cpuInfoMetric.WithLabelValues(
		info.ModelName,
		strconv.FormatInt(int64(info.Cores), 10),
		strconv.FormatFloat(info.Mhz, 'f', 2, 64),
		info.ModelName,
		info.VendorID,
	).Set(1)
}

func collectMotherboardInfo() {
	// This is a simplified implementation - in practice, you'd need to read from /sys/class/dmi/id/
	// For now, we'll set placeholder values
	motherboardInfoMetric.WithLabelValues("Unknown", "Unknown", "Unknown").Set(1)
}

func collectOSInfo() {
	hostInfo, err := host.Info()
	if err != nil {
		log.Printf("ERROR: Failed to get host info: %v", err)
		return
	}

	osInfoMetric.WithLabelValues(
		hostInfo.PlatformVersion,
		hostInfo.Platform,
		hostInfo.KernelVersion,
		hostInfo.KernelVersion,
		hostInfo.KernelArch,
	).Set(1)
}

func collectMemoryMetrics() {
	memInfo, err := mem.VirtualMemory()
	if err != nil {
		log.Printf("ERROR: Failed to get memory info: %v", err)
		return
	}

	if memInfo.Total == 0 {
		log.Printf("WARN: Total memory is 0, skipping memory metrics")
		return
	}

	// Memory usage in bytes
	memoryUsageMetric.WithLabelValues("total", "bytes").Set(float64(memInfo.Total))
	memoryUsageMetric.WithLabelValues("used", "bytes").Set(float64(memInfo.Used))
	memoryUsageMetric.WithLabelValues("available", "bytes").Set(float64(memInfo.Available))
	memoryUsageMetric.WithLabelValues("buff_cache", "bytes").Set(float64(memInfo.Buffers + memInfo.Cached))
	memoryUsageMetric.WithLabelValues("free", "bytes").Set(float64(memInfo.Free))

	// Memory usage in percentage
	memoryUsageMetric.WithLabelValues("used", "percent").Set(memInfo.UsedPercent)
	memoryUsageMetric.WithLabelValues("available", "percent").Set(100 - memInfo.UsedPercent)
	memoryUsageMetric.WithLabelValues("buff_cache", "percent").Set((float64(memInfo.Buffers + memInfo.Cached) / float64(memInfo.Total)) * 100)
	memoryUsageMetric.WithLabelValues("free", "percent").Set((float64(memInfo.Free) / float64(memInfo.Total)) * 100)
}

func collectNetstatConnections() {
	connections, err := gopsutilnet.Connections("all")
	if err != nil {
		log.Printf("ERROR: Failed to get network connections: %v", err)
		return
	}

	if len(connections) == 0 {
		log.Printf("WARN: No network connections found")
		return
	}

	connectionCounts := make(map[string]int)
	for _, conn := range connections {
		port := strconv.FormatUint(uint64(conn.Laddr.Port), 10)
		state := conn.Status
		processName := "unknown"
		protocol := "unknown"
		
		// Determine protocol based on connection type
		switch conn.Type {
		case 1: // TCP
			protocol = "tcp"
		case 2: // UDP
			protocol = "udp"
		case 3: // Unix
			protocol = "unix"
		default:
			protocol = "unknown"
		}
		
		if conn.Pid > 0 {
			if proc, err := process.NewProcess(conn.Pid); err == nil {
				if name, err := proc.Name(); err == nil {
					processName = name
				}
			}
		}

		key := fmt.Sprintf("%s:%s:%s:%s", protocol, port, processName, state)
		connectionCounts[key]++
	}

	for key, count := range connectionCounts {
		parts := strings.Split(key, ":")
		if len(parts) >= 4 {
			protocol := parts[0]
			port := parts[1]
			processName := parts[2]
			state := parts[3]
			netstatConnectionsMetric.WithLabelValues(protocol, port, processName, state).Set(float64(count))
		}
	}
}

func collectNetworkActivity() {
	ioCounters, err := gopsutilnet.IOCounters(true)
	if err != nil {
		log.Printf("ERROR: Failed to get network IO counters: %v", err)
		return
	}

	if len(ioCounters) == 0 {
		log.Printf("WARN: No network interfaces found")
		return
	}

	// Get interface addresses to map interface names to IP addresses
	interfaces, err := net.Interfaces()
	if err != nil {
		log.Printf("WARN: Failed to get network interfaces: %v", err)
	}

	// Create a map of interface names to IP addresses
	interfaceIPs := make(map[string]string)
	for _, iface := range interfaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() {
				if ipNet.IP.To4() != nil { // IPv4 only
					interfaceIPs[iface.Name] = ipNet.IP.String()
					break
				}
			}
		}
	}

	for _, ioCounter := range ioCounters {
		// Get IP address for this interface
		ipAddress := "unknown"
		if ip, exists := interfaceIPs[ioCounter.Name]; exists {
			ipAddress = ip
		}

		// Bytes per second (in)
		networkActivityMetric.WithLabelValues("in", ioCounter.Name, ipAddress, "bps").Add(float64(ioCounter.BytesRecv))
		// Bytes per second (out)
		networkActivityMetric.WithLabelValues("out", ioCounter.Name, ipAddress, "bps").Add(float64(ioCounter.BytesSent))
		// Packets per second (in)
		networkActivityMetric.WithLabelValues("in", ioCounter.Name, ipAddress, "pps").Add(float64(ioCounter.PacketsRecv))
		// Packets per second (out)
		networkActivityMetric.WithLabelValues("out", ioCounter.Name, ipAddress, "pps").Add(float64(ioCounter.PacketsSent))
	}
}

func collectProcessUptime() {
	processes, err := process.Processes()
	if err != nil {
		log.Printf("ERROR: Failed to get processes: %v", err)
		return
	}

	if len(processes) == 0 {
		log.Printf("WARN: No processes found")
		return
	}

	for _, proc := range processes {
		createTime, err := proc.CreateTime()
		if err != nil {
			continue
		}

		name, err := proc.Name()
		if err != nil {
			continue
		}

		connections, err := proc.Connections()
		if err != nil {
			continue
		}

		uptime := time.Now().Unix() - createTime/1000

		for _, conn := range connections {
			if conn.Laddr.Port > 0 {
				port := strconv.FormatUint(uint64(conn.Laddr.Port), 10)
				processUptimeMetric.WithLabelValues(port, name, strconv.FormatInt(int64(proc.Pid), 10)).Set(float64(uptime))
			}
		}
	}
}

func collectServerTime() {
	now := time.Now()
	timezone := now.Location().String()
	
	// Check NTP status by trying to run ntpq command
	ntpStatus := "disabled"
	cmd := exec.Command("ntpq", "-p")
	if err := cmd.Run(); err == nil {
		ntpStatus = "enabled"
	} else {
		// Try alternative NTP commands
		cmd = exec.Command("timedatectl", "status")
		if err := cmd.Run(); err == nil {
			ntpStatus = "enabled"
		}
	}
	
	// Format timezone with offset
	_, offset := now.Zone()
	offsetHours := offset / 3600
	offsetMinutes := (offset % 3600) / 60
	var offsetStr string
	if offsetHours >= 0 {
		offsetStr = fmt.Sprintf("+%02d%02d", offsetHours, offsetMinutes)
	} else {
		offsetStr = fmt.Sprintf("-%02d%02d", -offsetHours, offsetMinutes)
	}
	
	// Create formatted timezone string
	formattedTimezone := fmt.Sprintf("%s (%s)", timezone, offsetStr)
	
	serverTimeMetric.WithLabelValues(formattedTimezone, ntpStatus).Set(float64(now.Unix()))
}

func collectSystemLoad() {
	loadAvg, err := load.Avg()
	if err != nil {
		log.Printf("ERROR: Failed to get load average: %v", err)
		return
	}

	systemLoadMetric.WithLabelValues("1m").Set(loadAvg.Load1)
	systemLoadMetric.WithLabelValues("5m").Set(loadAvg.Load5)
	systemLoadMetric.WithLabelValues("15m").Set(loadAvg.Load15)
}

func collectMetrics() {
	// Collect all metrics with individual error handling
	collectHostname()
	collectCPUMetrics()
	collectDiskMetrics()
	collectDiskPerformanceMetrics()
	collectFirewallRules()
	collectCPUInfo()
	collectMotherboardInfo()
	collectOSInfo()
	collectMemoryMetrics()
	collectNetstatConnections()
	collectNetworkActivity()
	collectProcessUptime()
	collectServerTime()
	collectSystemLoad()
}

func main() {
	log.Println("=== Game Exporter Starting ===")
	log.Println("INFO: Initializing Prometheus metrics...")
	
	// Perform initial metrics collection
	log.Println("INFO: Performing initial metrics collection...")
	collectMetrics()
	log.Println("INFO: Initial metrics collection completed")
	
	// Start metrics collection in a goroutine
	log.Println("INFO: Starting metrics collection goroutine (5 second interval)...")
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		
		for {
			select {
			case <-ticker.C:
				collectMetrics()
			}
		}
	}()

	// Set up HTTP server
	log.Println("INFO: Setting up HTTP server...")
	http.Handle("/metrics", promhttp.Handler())

	log.Println("INFO: Game Exporter successfully started on port 9108")
	log.Println("INFO: Metrics available at: http://localhost:9108/metrics")
	log.Println("=== Game Exporter Ready ===")
	
	if err := http.ListenAndServe(":9108", nil); err != nil {
		log.Fatalf("FATAL: Failed to start HTTP server: %v", err)
	}
}

