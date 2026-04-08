# gamesvr_exporter

A Prometheus exporter for game server infrastructure. Collects system, network, process, and game-specific metrics and exposes them on a `/metrics` endpoint for scraping.

[![Go Version](https://img.shields.io/badge/go-1.24+-blue)](https://golang.org)
[![License](https://img.shields.io/badge/license-MIT-green)](LICENSE)

---

## Features

- **System metrics** — CPU (aggregate + per-core), RAM, swap, disk usage and I/O, system load
- **Network metrics** — bytes/packets per interface, connection states, TCP error counters (retransmits, RSTs)
- **Firewall metrics** — iptables rule status per chain
- **Game-server metrics** — configurable port monitoring with:
  - Port health (is the game server listening?)
  - Estimated player count (unique source IPs per port)
  - Per-process CPU, RSS memory, uptime, and restart detection
- **Info metrics** — hostname, CPU model, motherboard (DMI), OS, NTP sync status
- **`/health`** endpoint for liveness probes
- Graceful shutdown on `SIGTERM`/`SIGINT`
- Configuration via CLI flags or environment variables

---

## Quick Start

```bash
# Download the latest release for your platform (see Releases page)
tar -xzf gamesvr_exporter-*.linux-amd64.tar.gz
cd gamesvr_exporter-*/

# Run with game server port monitoring
./gamesvr_exporter --game.ports=27015,25565

# Metrics available at:
curl http://localhost:9108/metrics
```

---

## Installation

### Pre-built Binaries

Download the latest release from the [Releases](../../releases) page.

| Platform       | Archive                                              |
|----------------|------------------------------------------------------|
| Linux x86_64   | `gamesvr_exporter-VERSION.linux-amd64.tar.gz`        |
| Linux ARM64    | `gamesvr_exporter-VERSION.linux-arm64.tar.gz`        |
| Linux ARMv7    | `gamesvr_exporter-VERSION.linux-armv7.tar.gz`        |
| Linux 386      | `gamesvr_exporter-VERSION.linux-386.tar.gz`          |
| Windows x86_64 | `gamesvr_exporter-VERSION.windows-amd64.zip`         |
| Windows 386    | `gamesvr_exporter-VERSION.windows-386.zip`           |
| macOS x86_64   | `gamesvr_exporter-VERSION.darwin-amd64.tar.gz`       |
| macOS ARM64    | `gamesvr_exporter-VERSION.darwin-arm64.tar.gz`       |

Verify the checksum after downloading:

```bash
sha256sum -c sha256sums.txt
```

### From Source

Requires Go 1.21+.

```bash
git clone https://github.com/I-Fun/gamesvr_exporter.git
cd gamesvr_exporter
make build
```

---

## Configuration

All flags can also be set via environment variables.

| Flag                    | Env var           | Default    | Description                                         |
|-------------------------|-------------------|------------|-----------------------------------------------------|
| `--web.listen-address`  | `GAMESVR_LISTEN`  | `:9108`    | Address and port to expose metrics on               |
| `--collect.interval`    | —                 | `5s`       | How often to collect metrics                        |
| `--game.ports`          | `GAMESVR_PORTS`   | _(none)_   | Comma-separated game server ports to monitor        |
| `--game.processes`      | `GAMESVR_PROCS`   | _(none)_   | Comma-separated game process names to monitor       |
| `--log.level`           | —                 | `info`     | Log verbosity: `debug`, `info`, `warn`, `error`     |

### Examples

```bash
# Monitor Source engine game server (CS2, TF2, etc.)
./gamesvr_exporter --game.ports=27015

# Monitor Minecraft Java Edition
./gamesvr_exporter --game.ports=25565 --game.processes=java

# Monitor multiple games, faster polling, custom port
./gamesvr_exporter \
  --game.ports=27015,27016,25565 \
  --collect.interval=10s \
  --web.listen-address=:9200

# Via environment variables (useful for systemd or Docker)
GAMESVR_PORTS=27015,25565 GAMESVR_LISTEN=:9200 ./gamesvr_exporter
```

---

## Running as a Service

### systemd

Create `/etc/systemd/system/gamesvr_exporter.service`:

```ini
[Unit]
Description=Game Server Prometheus Exporter
After=network.target

[Service]
Type=simple
User=gamesvr_exporter
ExecStart=/usr/local/bin/gamesvr_exporter \
  --game.ports=27015 \
  --web.listen-address=:9108
Restart=on-failure
RestartSec=5s

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now gamesvr_exporter
```

### Docker

```dockerfile
FROM gcr.io/distroless/static-debian12
COPY gamesvr_exporter /gamesvr_exporter
EXPOSE 9108
ENTRYPOINT ["/gamesvr_exporter"]
```

```bash
docker run -d \
  --name gamesvr_exporter \
  --net host \
  -e GAMESVR_PORTS=27015 \
  gamesvr_exporter:latest
```

> **Note:** `--net host` is required so the exporter can see process connections and interface statistics.

---

## Prometheus Configuration

Add to `prometheus.yml`:

```yaml
scrape_configs:
  - job_name: gamesvr
    static_configs:
      - targets:
          - gameserver1:9108
          - gameserver2:9108
    relabel_configs:
      - source_labels: [__address__]
        target_label: instance
        regex: '([^:]+).*'
        replacement: '$1'
```

---

## Metrics Reference

### Info / Identification

| Metric                  | Type  | Labels                                          | Description                        |
|-------------------------|-------|-------------------------------------------------|------------------------------------|
| `game_info_hostname`    | Gauge | `hostname`                                      | Always 1; hostname in label        |
| `game_info_cpu`         | Gauge | `architecture`, `cores`, `mhz`, `model_name`, `vendor` | CPU model info               |
| `game_info_motherboard` | Gauge | `manufacturer`, `product`, `serial`             | Board info from DMI (Linux)        |
| `game_info_os`          | Gauge | `codename`, `os`, `version`, `build`, `architecture` | OS details                    |
| `game_info_time`        | Gauge | `timezone`, `ntp`                               | Unix timestamp; NTP sync status    |

### CPU

| Metric                        | Type  | Labels  | Description                              |
|-------------------------------|-------|---------|------------------------------------------|
| `game_cpu_usage_percent`      | Gauge | —       | Average usage across all cores (%)       |
| `game_cpu_idle_percent`       | Gauge | —       | Idle time excluding iowait (%)           |
| `game_cpu_available_percent`  | Gauge | —       | Idle + iowait (%)                        |
| `game_cpu_core_usage_percent` | Gauge | `core`  | Per-core usage (%)                       |

### Memory

| Metric          | Type  | Labels       | Description                                  |
|-----------------|-------|--------------|----------------------------------------------|
| `game_memory`   | Gauge | `type`, `unit` | RAM: total/used/available/buff_cache/free  |
| `game_swap`     | Gauge | `type`, `unit` | Swap: total/used/free                      |

`unit` is either `bytes` or `percent`.

### Disk

| Metric                       | Type    | Labels                            | Description            |
|------------------------------|---------|-----------------------------------|------------------------|
| `game_disk_size_bytes`       | Gauge   | `device`, `mountpoint`, `fstype`  | Total partition size   |
| `game_disk_usage_bytes`      | Gauge   | `device`, `mountpoint`, `fstype`  | Used bytes             |
| `game_disk_usage_percent`    | Gauge   | `device`, `mountpoint`, `fstype`  | Used (%)               |
| `game_disk_available_bytes`  | Gauge   | `device`, `mountpoint`, `fstype`  | Free bytes             |
| `game_disk_available_percent`| Gauge   | `device`, `mountpoint`, `fstype`  | Free (%)               |
| `game_disk_performance`      | Counter | `type`, `device`, `unit`          | I/O delta per interval |

`game_disk_performance` labels: `type`=read/write, `unit`=bytes/iops.

### Network

| Metric              | Type    | Labels                                   | Description                     |
|---------------------|---------|------------------------------------------|---------------------------------|
| `game_network`      | Counter | `activity`, `interface`, `ipaddress`, `unit` | I/O delta per interval      |
| `game_netstat`      | Gauge   | `protocol`, `port`, `process`, `state`   | Connection count by state       |
| `game_tcp_errors`   | Counter | `type`                                   | TCP error counters (Linux only) |

`game_network` labels: `activity`=in/out, `unit`=bps/pps.

`game_tcp_errors` types: `RetransSegs`, `InErrs`, `OutRsts`, `AttemptFails`.
High `RetransSegs` indicates packet loss — a critical signal for game server quality.

### Firewall

| Metric                 | Type  | Labels                                                               | Description                       |
|------------------------|-------|----------------------------------------------------------------------|-----------------------------------|
| `game_firewall_status` | Gauge | `chain`, `target`, `protocol`, `source`, `destination`, `port`, `multiport`, `options` | 1=ACCEPT, 0=DROP/REJECT |

### System

| Metric               | Type  | Labels   | Description            |
|----------------------|-------|----------|------------------------|
| `game_system_load`   | Gauge | `period` | Load average (1m/5m/15m)|
| `game_process_uptime`| Gauge | `port`, `process_name`, `pid` | Uptime for all listening processes |

### Game-Server Specific

> These metrics are only emitted when `--game.ports` or `--game.processes` is configured.

| Metric                         | Type  | Labels                            | Description                                  |
|--------------------------------|-------|-----------------------------------|----------------------------------------------|
| `game_port_listening`          | Gauge | `port`, `process`                 | 1 if port is in LISTEN state                 |
| `game_player_connections`      | Gauge | `port`                            | Unique source IPs (proxy for player count)   |
| `game_process_cpu_percent`     | Gauge | `process_name`, `pid`, `ports`    | Game process CPU usage (%)                   |
| `game_process_memory_bytes`    | Gauge | `process_name`, `pid`, `ports`    | Game process RSS memory                      |
| `game_process_uptime_seconds`  | Gauge | `process_name`, `pid`, `ports`    | Game process uptime                          |
| `game_process_restart_total`   | Gauge | `process_name`, `ports`           | Restart count since exporter start           |

---

## Useful Prometheus Queries

```promql
# Is the game server running?
game_port_listening{port="27015"} == 0

# Current player count
game_player_connections{port="27015"}

# CPU usage over last 5 minutes
avg_over_time(game_cpu_usage_percent[5m])

# Disk almost full (>90%)
game_disk_usage_percent > 90

# TCP retransmit rate (packet loss indicator)
rate(game_tcp_errors{type="RetransSegs"}[5m])

# Game server has restarted
increase(game_process_restart_total[1h]) > 0

# RAM available dropping below 10%
game_memory{type="available", unit="percent"} < 10

# Swap in use
game_swap{type="used", unit="percent"} > 0
```

---

## Grafana Dashboard

Suggested panels:

- **Game Server Status** — `game_port_listening` with threshold alert (red = 0)
- **Player Count** — `game_player_connections` time series
- **CPU** — `game_cpu_usage_percent` + per-core heatmap from `game_cpu_core_usage_percent`
- **Memory** — stacked area: used / buff_cache / free from `game_memory`
- **Disk** — gauge panels per device from `game_disk_usage_percent`
- **Network** — `rate(game_network[1m])` bytes in/out per interface
- **Packet Loss** — `rate(game_tcp_errors{type="RetransSegs"}[5m])`
- **Process Restarts** — `increase(game_process_restart_total[24h])` stat panel

---

## Building

### Build for current platform

```bash
make build
```

### Build for all platforms

```bash
make build-all
```

### Build release archives (tar.gz / zip) with checksums

```bash
make release
```

Archives are created in `dist/`.

### Clean build artifacts

```bash
make clean
```

---

## Permissions

On Linux, some features require elevated permissions:

| Feature                     | Requirement                                         |
|-----------------------------|-----------------------------------------------------|
| Process names in netstat    | Run as root, or set `CAP_NET_ADMIN`                 |
| iptables rule listing       | Run as root, or `CAP_NET_ADMIN`                     |
| Motherboard serial number   | Run as root (reads `/sys/class/dmi/id/board_serial`)|
| TCP /proc stats             | No special permission required                      |

For minimal permissions, use Linux capabilities:

```bash
sudo setcap 'cap_net_admin+ep' /usr/local/bin/gamesvr_exporter
```

---

## Tested Game Servers

| Game                          | Default Port | Protocol |
|-------------------------------|--------------|----------|
| Counter-Strike 2 / CS:GO      | 27015        | UDP/TCP  |
| Team Fortress 2               | 27015        | UDP/TCP  |
| Minecraft Java Edition        | 25565        | TCP      |
| Minecraft Bedrock Edition     | 19132        | UDP      |
| Valheim                       | 2456–2458    | UDP      |
| ARK: Survival Evolved         | 7777         | UDP      |
| Rust                          | 28015        | UDP      |
| Garry's Mod                   | 27015        | UDP/TCP  |
| Terraria                      | 7777         | TCP      |
| Project Zomboid               | 16261        | UDP      |

---

## Contributing

1. Fork the repository
2. Create a feature branch: `git checkout -b feature/my-feature`
3. Commit your changes and push
4. Open a pull request

Please keep the single-file structure and avoid adding external dependencies beyond the existing ones.

---

## License

MIT License — see [LICENSE](LICENSE) for details.
