package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/langtind/homeyctl/internal/client"
	"github.com/langtind/homeyctl/internal/config"
)

const schedulesFixture = `{
  "id-1": {"id": "id-1", "name": "Heating", "enabled": true, "target": {"type": "device", "classGroup": "climate"}, "targetUris": ["homey:device:a"], "events": [{}]},
  "id-2": {"id": "id-2", "name": "Lights", "enabled": false, "target": {"type": "device"}, "targetUris": [], "events": []},
  "id-3": {"id": "id-3", "name": "lights", "enabled": true, "target": {"type": "device"}, "targetUris": [], "events": []},
  "id-4": {"id": "id-4", "name": null, "enabled": true, "target": {"type": "mood"}, "targetUris": [], "events": []}
}`

func withFakeSchedules(t *testing.T) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(schedulesFixture))
	}))
	t.Cleanup(server.Close)
	prev := apiClient
	apiClient = client.New(&config.Config{Mode: "local", Local: config.LocalConfig{Address: server.URL}})
	t.Cleanup(func() { apiClient = prev })
}

func TestFindSchedule(t *testing.T) {
	withFakeSchedules(t)

	tests := []struct {
		query   string
		wantID  string
		wantErr string
	}{
		{query: "id-1", wantID: "id-1"},
		{query: "heating", wantID: "id-1"},
		{query: "id-3", wantID: "id-3"},
		{query: "Lights", wantErr: "2 schedules are named"},
		{query: "nope", wantErr: "schedule not found"},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			s, err := findSchedule(tt.query)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if s.ID != tt.wantID {
				t.Errorf("got %s, want %s", s.ID, tt.wantID)
			}
		})
	}
}

func TestParseSchedulesSortsByName(t *testing.T) {
	schedules, raw, err := parseSchedules([]byte(schedulesFixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != len(schedules) {
		t.Fatalf("raw and parsed lengths differ: %d vs %d", len(raw), len(schedules))
	}
	var got []string
	for _, s := range schedules {
		got = append(got, s.ID)
	}
	// "(unnamed)" sorts before letters; equal names fall back to ID.
	want := "id-4,id-1,id-2,id-3"
	if strings.Join(got, ",") != want {
		t.Errorf("order = %s, want %s", strings.Join(got, ","), want)
	}
	if schedules[1].targetLabel() != "device/climate" {
		t.Errorf("targetLabel = %q", schedules[1].targetLabel())
	}
}

func TestReadJSONObject(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := dir + "/" + name
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	if _, err := readJSONObject(write("null.json", "null")); err == nil || !strings.Contains(err.Error(), "not null") {
		t.Errorf("null: err = %v, want refusal", err)
	}
	if _, err := readJSONObject(write("array.json", "[]")); err == nil {
		t.Error("array: want error")
	}
	obj, err := readJSONObject(write("empty.json", "{}"))
	if err != nil || obj == nil {
		t.Errorf("{}: obj = %v, err = %v; want empty map", obj, err)
	}
}
