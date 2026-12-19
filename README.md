# Daikin AC go library and control utility

This package provides a go library to query and control Daikin AirConditioner, an application to query and set current settings and an exporter for Prometheus.

## Features

* Library
  * Discover devices on the local network
  * Query current sensor values
  * Query power consumption of the current day
  * Query and set current operating parameters
* **daikin-ac-ctrl**
  * Discover devices on the local network if none specified
  * Print current sensor data, power consumption and control options
  * Power on and off
  * Set target temperatur
* **daikin-ac-exporter**
  * Discover devices on the local network if none specified
  * Export current sensor data, power consuption and control options as [Prometheus](https://prometheus.io) metrics
* **daikin-ac-influxdb**
  * Discover devices on the local network if none specified
  * Periodically query current sensor data, control options and hourly power consumption and write them into [InfluxDB v2](https://www.influxdata.com)


## API/Library

## Container

### Public Container Image

The command to run the public available image would be:

```bash
podman run -p 9071:9071 -v <path>/config.yaml:/config.yaml registry.opensuse.org/home/kukuk/containerfile/daikin-ac-exporter:latest
```

`podman` can be replaced with `docker` without any further changes.

### Build locally

To build the container image with the `daikin-ac-exporter` binary included run:

```bash
sudo podman build --rm --no-cache --build-arg VERSION=$(cat VERSION) --build-arg BUILDTIME=$(date +%Y-%m-%dT%TZ) -t daikin-ac-exporter .
```

## Configuration

daikin-ac-exporter can be configured via command line and configuration file.

### Commandline

Available options are:
```plaintext
Usage:
  daikin-ac-exporter [flags]

Flags:
  -a, --address string   Daikin aircon address
  -c, --config string    configuration file (default "config.yaml")
  -h, --help             help for daikin-ac-exporter
  -q, --quiet            don't print any informative messages
  -v, --verbose          become really verbose in printing messages
      --version          version for daikin-ac-exporter
```

### Configuration File

By default `daikin-ac-exporter` looks for the file `config.yaml` in the local directory. This can be overriden with the `--config` option.

```yaml
# Optional: address and port to listen on, default is port 9071
listen: ":9071"
# Optional: address of Daikin AC
#address: <IPv4 address>
```

## daikin-ac-influxdb

`daikin-ac-influxdb` queries the Daikin AC in a fixed interval (default 60s) and writes the values into an InfluxDB v2 bucket, e.g. as data source for Grafana.

### Commandline

```plaintext
Usage:
  daikin-ac-influxdb [flags]

Flags:
  -a, --address string      Daikin aircon address
  -c, --config string       configuration file (default "config.yaml")
  -h, --help                help for daikin-ac-influxdb
  -i, --interval duration   query interval (default 60s)
  -q, --quiet               don't print any informative messages
  -v, --verbose             become really verbose in printing messages
      --version             version for daikin-ac-influxdb
```

### Configuration File

```yaml
# Optional: address of Daikin AC, autodetected if not set
#address: <IPv4 address>
# Optional: query interval, default 60s
interval: 60s
influxdb:
  server: http://localhost:8086
  organization: my-org
  database: daikin-ac
  # better provide the token via INFLUXDB_TOKEN environment variable
  token: <token>
```

All `influxdb` settings can be overridden with the environment variables `INFLUXDB_URL`, `INFLUXDB_ORG`, `INFLUXDB_BUCKET` and `INFLUXDB_TOKEN`.

### Data

Every point has the tags `target` (address of the AC) and `name` (name of the AC).

* Measurement `daikin_ac`, written on every query:
  * `htemp`, `hhum`, `otemp`: inside temperature, inside humidity, outside temperature
  * `pow`, `mode`, `stemp`, `shum`, `f_rate`, `f_dir`: control settings
  * `day_heat_kwh`, `day_cool_kwh`: power consumption of the current day
  * `version`: firmware version

  Values the AC reports as not available (e.g. outside temperature if the AC is off) are not written.
* Measurement `daikin_ac_energy`, fields `heat_kwh` and `cool_kwh`: power consumption per hour. The timestamp is the start of the hour. The AC reports the hourly values of the current and the previous day, they are rewritten on every query, so the values are complete even if the service was not running for some hours. The timestamps are calculated in the local timezone, so make sure it matches the timezone of the AC, e.g. by setting the `TZ` environment variable in the container (`-e TZ=Europe/Berlin`).

Example Flux query for the daily consumption:

```flux
from(bucket: "daikin-ac")
  |> range(start: -30d)
  |> filter(fn: (r) => r._measurement == "daikin_ac_energy")
  |> aggregateWindow(every: 1d, fn: sum, timeSrc: "_start", location: {zone: "Europe/Berlin", offset: 0s})
```

### Grafana Dashboard

[grafana/daikin-ac-influxdb.json](grafana/daikin-ac-influxdb.json) is a Grafana dashboard for the data written by `daikin-ac-influxdb`. Import it via *Dashboards → New → Import*. It needs an InfluxDB data source using the *Flux* query language.

The dashboard variables at the top select the data source, the bucket (default `daikin-ac`), the device and the timezone used to split the daily consumption (default `Europe/Berlin`).

The dashboard shows:
* Current state: power, mode, fan rate and direction, today's consumption, inside/outside/target temperature and humidity
* History: temperatures with the target temperature, humidity, and a timeline of power, mode and fan settings
* Energy: hourly and daily (last 30 days) consumption for heating and cooling, the total for the selected time range, and device information

### Container

The `daikin-ac-influxdb` binary is part of the container image:

```bash
podman run -e TZ=Europe/Berlin -e INFLUXDB_TOKEN=<token> -v <path>/config.yaml:/config.yaml registry.opensuse.org/home/kukuk/containerfile/daikin-ac-exporter:latest daikin-ac-influxdb
```

If no address is configured, autodetection needs `--network host`.
