// Copyright 2026 Thorsten Kukuk
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	// embed the timezone database, the container image has none
	_ "time/tzdata"

	"github.com/spf13/cobra"
	log "github.com/thkukuk/mqtt-exporter/pkg/logger"
	"gopkg.in/yaml.v3"

	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
	daikin "github.com/thkukuk/daikin-gomod/api"
)

const (
	defInterval    = 60 * time.Second
	defHTTPTimeout = 10 * time.Second
)

type InfluxDBConfig struct {
	URL    string `yaml:"server"`
	Token  string `yaml:"token"`
	Org    string `yaml:"organization"`
	Bucket string `yaml:"database"`
}

type ConfigType struct {
	Address  string         `yaml:"address,omitempty"`
	Interval time.Duration  `yaml:"interval,omitempty"`
	Verbose  bool           `yaml:"verbose"`
	InfluxDB InfluxDBConfig `yaml:"influxdb"`
}

var (
	Version    = "unreleased"
	Quiet      = false
	Verbose    = false
	configFile = "config.yaml"
	address    string
	interval   time.Duration
)

func readYamlConfig(conffile string) (ConfigType, error) {
	var config ConfigType

	file, err := os.ReadFile(conffile)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return config, nil
		}
		return config, fmt.Errorf("Cannot read %q: %v", conffile, err)
	}
	if err = yaml.Unmarshal(file, &config); err != nil {
		return config, fmt.Errorf("Unmarshal error: %v", err)
	}
	return config, nil
}

// envOverride replaces the value with the content of the environment
// variable, if set. Useful to not store the token in the config file.
func envOverride(value *string, env string) {
	if v, ok := os.LookupEnv(env); ok && len(v) > 0 {
		*value = v
	}
}

func main() {
	daikinAcInfluxDBCmd := &cobra.Command{
		Use:   "daikin-ac-influxdb",
		Short: "Writes Daikin AC values into InfluxDB",
		Long:  `Starts a daemon which periodically queries the Daikin Air Conditioner and writes the values into an InfluxDB v2 bucket.`,
		Run:   runDaikinAcInfluxDBCmd,
		Args:  cobra.ExactArgs(0),
	}

	daikinAcInfluxDBCmd.Version = Version

	daikinAcInfluxDBCmd.Flags().StringVarP(&address, "address", "a", "", "Daikin aircon address")
	daikinAcInfluxDBCmd.Flags().StringVarP(&configFile, "config", "c", configFile, "configuration file")
	daikinAcInfluxDBCmd.Flags().DurationVarP(&interval, "interval", "i", 0, "query interval (default 60s)")

	daikinAcInfluxDBCmd.Flags().BoolVarP(&Quiet, "quiet", "q", Quiet, "don't print any informative messages")
	daikinAcInfluxDBCmd.Flags().BoolVarP(&Verbose, "verbose", "v", Verbose, "become really verbose in printing messages")

	if err := daikinAcInfluxDBCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func runDaikinAcInfluxDBCmd(cmd *cobra.Command, args []string) {
	if !Quiet {
		log.Infof("Read yaml config %q\n", configFile)
	}
	config, err := readYamlConfig(configFile)
	if err != nil {
		log.Fatalf("Could not load config: %v", err)
	}

	if !Quiet {
		log.Infof("Daikin AC InfluxDB writer %s is starting...\n", Version)
	}

	if len(address) == 0 && len(config.Address) > 0 {
		address = config.Address
	}
	if interval == 0 {
		interval = config.Interval
	}
	if interval <= 0 {
		interval = defInterval
	}
	if config.Verbose {
		Verbose = true
	}

	envOverride(&config.InfluxDB.URL, "INFLUXDB_URL")
	envOverride(&config.InfluxDB.Token, "INFLUXDB_TOKEN")
	envOverride(&config.InfluxDB.Org, "INFLUXDB_ORG")
	envOverride(&config.InfluxDB.Bucket, "INFLUXDB_BUCKET")

	if len(config.InfluxDB.URL) == 0 || len(config.InfluxDB.Org) == 0 ||
		len(config.InfluxDB.Bucket) == 0 {
		log.Fatal("InfluxDB url, org and bucket must be configured")
	}

	// The api package uses the default http client, which has no
	// timeout. Don't let an unreachable AC block the loop forever.
	http.DefaultClient.Timeout = defHTTPTimeout

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := influxdb2.NewClient(config.InfluxDB.URL, config.InfluxDB.Token)
	defer client.Close()

	if ok, err := client.Ping(ctx); !ok || err != nil {
		// Not fatal, InfluxDB may come up later, writes are retried every interval.
		log.Errorf("InfluxDB at %s not reachable: %v", config.InfluxDB.URL, err)
	}

	writeAPI := client.WriteAPIBlocking(config.InfluxDB.Org, config.InfluxDB.Bucket)

	network, err := daikin.NewNetwork(daikin.DebugOption(Verbose),
		daikin.AddressOption(address))
	if err != nil {
		log.Fatalf("Error: %v", err)
	}

	if !Quiet {
		log.Infof("Writing to %s (org %q, bucket %q) every %s",
			config.InfluxDB.URL, config.InfluxDB.Org, config.InfluxDB.Bucket, interval)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		if len(network.Devices) == 0 {
			if err := network.Discover(); err != nil {
				log.Errorf("Discover Error: %v", err)
			}
			if len(network.Devices) == 0 {
				log.Warn("No Daikin AC found, retrying next interval")
			}
		}

		for target, d := range network.Devices {
			if err := pollAndWrite(ctx, writeAPI, target, d); err != nil {
				log.Errorf("%s: %v", target, err)
			}
		}

		select {
		case <-ctx.Done():
			if !Quiet {
				log.Info("Terminated via Signal. Shutting down...")
			}
			return
		case <-ticker.C:
		}
	}
}
