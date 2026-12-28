package assetmeta

import (
	"context"
	"math"
	"slices"
	"strconv"
	"time"
)

type ZabbixMetric struct {
	ID, Host, Name, Units string
	Value                 float64
	Observed              time.Time
}

// Read only numeric items attached to this trigger on the allowed hosts.
// Never request keys, credentials, log or text values.
func (c *Client) ZabbixMetrics(ctx context.Context, endpoint string, cred ZabbixCredential, groups, hosts []string, trigger string) ([]ZabbixMetric, error) {
	if len(groups) == 0 || len(hosts) == 0 || trigger == "" || trigger == "0" {
		return nil, ErrZabbixScope
	}
	var rows []struct {
		ItemID, HostID, Name, Units, LastClock, LastValue, State string
		ValueType                                                string `json:"value_type"`
	}
	err := c.withZabbix(ctx, endpoint, cred, func(s zabbixSession, _ string) error {
		return s.call(ctx, "item.get", map[string]any{
			"triggerids": []string{trigger}, "hostids": hosts, "groupids": groups, "monitored": true,
			"output": []string{"itemid", "hostid", "name", "units", "lastclock", "lastvalue", "value_type", "state"},
			"filter": map[string]any{"value_type": []string{"0", "3"}}, "limit": 11}, &rows)
	})
	if err != nil {
		return nil, err
	}
	if len(rows) > 11 {
		return nil, ErrZabbixLimit
	}
	var out []ZabbixMetric
	for _, r := range rows {
		if !slices.Contains(hosts, r.HostID) || r.State != "0" || (r.ValueType != "0" && r.ValueType != "3") {
			continue
		}
		stamp, err := strconv.ParseInt(r.LastClock, 10, 64)
		if err != nil || stamp <= 0 {
			continue
		}
		value, err := strconv.ParseFloat(r.LastValue, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		out = append(out, ZabbixMetric{ID: r.ItemID, Host: r.HostID, Name: r.Name, Units: r.Units, Value: value, Observed: time.Unix(stamp, 0).UTC()})
	}
	return out, nil
}
