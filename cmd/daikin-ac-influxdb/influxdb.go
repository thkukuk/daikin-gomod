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
	"fmt"
	"time"

	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
	"github.com/influxdata/influxdb-client-go/v2/api"
	"github.com/influxdata/influxdb-client-go/v2/api/write"
	log "github.com/thkukuk/mqtt-exporter/pkg/logger"

	daikin "github.com/thkukuk/daikin-gomod/api"
)

const (
	// current sensor and control values, one point per poll
	measurementState = "daikin_ac"
	// hourly energy consumption, one point per hour, overwritten
	// on every poll until the hour is final
	measurementEnergy = "daikin_ac_energy"
)

// invalid marks values the AC reports as "-" or "--"
const invalid = -1

func query(d *daikin.Daikin) error {
	if err := d.GetBasicInfo(); err != nil {
		return err
	}
	if err := d.GetControlInfo(); err != nil {
		return err
	}
	if err := d.GetSensorInfo(); err != nil {
		return err
	}
	return d.GetPowerInfo()
}

// addValid adds the field only if the AC reported a valid value.
// E.g. the outside temperature is not available if the AC is off.
func addValid(fields map[string]interface{}, name string, v float64) {
	if v != invalid {
		fields[name] = v
	}
}

func statePoint(target string, d *daikin.Daikin, now time.Time) *write.Point {
	tags := map[string]string{
		"target": target,
		"name":   d.BasicInfo.Name.String(),
	}
	fields := map[string]interface{}{
		"pow":          d.ControlInfo.Power.Float64(),
		"mode":         d.ControlInfo.Mode.Float64(),
		"f_rate":       d.ControlInfo.Fan.Float64(),
		"f_dir":        d.ControlInfo.FanDir.Float64(),
		"day_heat_kwh": d.PowerInfo.DayHeat.Float64(),
		"day_cool_kwh": d.PowerInfo.DayCool.Float64(),
		"version":      d.BasicInfo.Version.String(),
	}
	addValid(fields, "htemp", d.SensorInfo.HomeTemperature.Float64())
	addValid(fields, "otemp", d.SensorInfo.OutsideTemperature.Float64())
	addValid(fields, "hhum", d.SensorInfo.Humidity.Float64())
	addValid(fields, "stemp", d.ControlInfo.Temperature.Float64())
	addValid(fields, "shum", d.ControlInfo.Humidity.Float64())

	return influxdb2.NewPoint(measurementState, tags, fields, now)
}

// energyPoints creates one point per hour with the consumption of
// this hour. The AC reports the hourly values of the current and the
// previous day, the timestamp is the start of the hour in local time.
// Since InfluxDB overwrites points with identical measurement, tags and
// timestamp, writing them on every poll is idempotent and the last
// write (latest value) wins.
func energyPoints(target string, d *daikin.Daikin, now time.Time) []*write.Point {
	tags := map[string]string{
		"target": target,
		"name":   d.BasicInfo.Name.String(),
	}

	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	yesterday := today.AddDate(0, 0, -1)
	p := d.PowerInfo

	points := make([]*write.Point, 0, 48)
	for h := 0; h < 24; h++ {
		ts := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), h, 0, 0, 0, now.Location())
		points = append(points, influxdb2.NewPoint(measurementEnergy, tags,
			map[string]interface{}{
				"heat_kwh": p.PrevDayHeatHourly[h],
				"cool_kwh": p.PrevDayCoolHourly[h],
			}, ts))
	}
	// future hours of today are always 0, don't write them
	for h := 0; h <= now.Hour(); h++ {
		ts := time.Date(today.Year(), today.Month(), today.Day(), h, 0, 0, 0, now.Location())
		points = append(points, influxdb2.NewPoint(measurementEnergy, tags,
			map[string]interface{}{
				"heat_kwh": p.CurrDayHeatHourly[h],
				"cool_kwh": p.CurrDayCoolHourly[h],
			}, ts))
	}
	return points
}

func pollAndWrite(ctx context.Context, writeAPI api.WriteAPIBlocking, target string, d *daikin.Daikin) error {
	if err := query(d); err != nil {
		return fmt.Errorf("query failed: %v", err)
	}
	if Verbose {
		log.Debugf("Current %s:\n%s\n\n", target, d)
	}

	now := time.Now()
	points := append([]*write.Point{statePoint(target, d, now)},
		energyPoints(target, d, now)...)

	if err := writeAPI.WritePoint(ctx, points...); err != nil {
		return fmt.Errorf("writing to InfluxDB failed: %v", err)
	}
	return nil
}
