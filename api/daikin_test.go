package daikin

import "testing"

func TestPowerInfoPopulate(t *testing.T) {
	values := map[string]string{
		"ret":            "OK",
		"curr_day_heat":  "1/2/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0",
		"curr_day_cool":  "0/1/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0",
		"prev_1day_heat": "0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/5",
		"prev_1day_cool": "3/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0/0",
	}
	var p PowerInfo
	if err := p.populate(values); err != nil {
		t.Fatal(err)
	}
	if got := p.DayHeat.Float64(); got != 0.3 {
		t.Errorf("DayHeat = %v, want 0.3", got)
	}
	if got := p.DayCool.Float64(); got != 0.1 {
		t.Errorf("DayCool = %v, want 0.1", got)
	}
	if p.CurrDayHeatHourly[1] != 0.2 || p.PrevDayHeatHourly[23] != 0.5 || p.PrevDayCoolHourly[0] != 0.3 {
		t.Errorf("unexpected hourly values: %+v", p)
	}

	values["curr_day_heat"] = "1/2/3"
	if err := p.populate(values); err == nil {
		t.Error("expected error for short hourly data")
	}
}
