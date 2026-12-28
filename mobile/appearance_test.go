package mobile

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const appearanceResponse = `{"revision":"web/02","mode":"dark","theme":"","night":"same","defaultTheme":"paper","themes":[{"id":"paper","name":"Paper & Ink","light":{"background":"#fcfbf8","text":"#272722","accent":"#23594a","generated":false},"dark":{"background":"#211f1c","text":"#f6f2e9","accent":"#a8d9c4","generated":true}}]}`

func TestAppearanceConflictDoesNotOverwrite(t *testing.T) {
	var writes, reads atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/logout" {
			return
		}
		if r.URL.Path != "/v1/appearance" || r.Header.Get("Authorization") != "Bearer first" {
			t.Error("wrong route or credentials")
		}
		if r.Method == "GET" {
			reads.Add(1)
		} else if r.Method == "PUT" {
			writes.Add(1)
			var data map[string]string
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
				t.Error(err)
			}
			if data["revision"] == "phone/01" {
				if !reflect.DeepEqual(data, map[string]string{"revision": "phone/01", "mode": "day", "theme": "", "night": "same"}) {
					t.Error(data)
				}
				w.WriteHeader(409)
				return
			}
			if data["revision"] != "web/02" {
				t.Error("wrong revision")
			}
		} else {
			t.Error(r.Method)
		}
		_, _ = w.Write([]byte(appearanceResponse))
	}))
	t.Cleanup(server.Close)
	c := testClient(t, nil)
	c.transport = nil
	c.origin = server.URL
	c.http.Transport = server.Client().Transport
	data, err := c.Appearance("phone/01", "day", "", "same")
	var reply appearance
	if err != nil || json.Unmarshal([]byte(data), &reply) != nil || !reply.Conflict || reply.Revision != "web/02" || reply.Mode != "dark" || !reply.Themes[0].Dark.Generated {
		t.Fatal(data, err)
	}
	if writes.Load() != 1 || reads.Load() != 1 {
		t.Fatal("automatic overwrite")
	}
	data, err = c.Appearance(reply.Revision, "dark", "", "same")
	if err != nil || json.Unmarshal([]byte(data), &reply) != nil || reply.Conflict || writes.Load() != 2 {
		t.Fatal(data, err)
	}
}

func TestAppearanceFallback(t *testing.T) {
	for _, code := range []int{403, 404, 405, 501} {
		c := testClient(t, func(_, _, _, _, _ string) (*Reply, error) { return &Reply{Code: code}, nil })
		data, err := c.Appearance("", "", "", "")
		if err != nil || !strings.Contains(data, `"Unsupported":true`) {
			t.Fatal(code, data, err)
		}
	}
	c := testClient(t, func(_, _, _, _, _ string) (*Reply, error) {
		return ok(strings.ReplaceAll(appearanceResponse, "#fcfbf8", "red"))
	})
	if _, err := c.Appearance("", "", "", ""); err != invalid {
		t.Fatal("invalid RGB accepted")
	}
	var a appearance
	if json.Unmarshal([]byte(appearanceResponse), &a) != nil {
		t.Fatal("fixture")
	}
	a.Mode = "future"
	a.Theme = "removed"
	a.DefaultTheme = "unknown"
	a.Night = "removed"
	if a.normalize() != nil || a.Mode != "system" || a.Theme != "" || a.DefaultTheme != "paper" || a.Night != "" {
		t.Fatal(a)
	}
}
func TestSunlight(t *testing.T) {
	for _, tc := range []struct {
		zone  string
		month time.Month
		hour  int
		dark  bool
	}{
		{"America/New_York", time.June, 12, false}, {"America/New_York", time.June, 4, true},
		{"Europe/Oslo", time.June, 12, false}, {"Arctic/Longyearbyen", time.June, 0, false},
		{"Arctic/Longyearbyen", time.December, 12, true}, {"Missing/Zone", time.June, 6, false}, {"Missing/Zone", time.June, 18, true},
	} {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			loc = time.UTC
		}
		sec := time.Date(2026, tc.month, 21, tc.hour, 0, 0, 0, loc).Unix()
		if IsNight(tc.zone, sec, 0) != tc.dark {
			t.Error(tc)
		}
	}
	if outsideDay(0, 1100, 300) || !outsideDay(600, 1100, 300) {
		t.Error("wrapped interval")
	}
}
