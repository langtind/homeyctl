package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

type recordedRequest struct {
	method string
	path   string
	body   map[string]interface{}
}

func recordingClient(t *testing.T, response string) (*Client, *recordedRequest) {
	t.Helper()
	rec := &recordedRequest{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.method = r.Method
		rec.path = r.URL.EscapedPath()
		if r.ContentLength > 0 {
			if err := json.NewDecoder(r.Body).Decode(&rec.body); err != nil {
				t.Errorf("decode body: %v", err)
			}
		}
		w.Write([]byte(response))
	}))
	t.Cleanup(server.Close)
	return &Client{baseURL: server.URL, httpClient: server.Client()}, rec
}

func TestScheduleRequests(t *testing.T) {
	const target = "homey:device:04ac5ce4"
	tests := []struct {
		name       string
		call       func(c *Client) error
		wantMethod string
		wantPath   string
	}{
		{"list", func(c *Client) error { _, err := c.GetSchedules(); return err }, "GET", "/api/manager/schedules/schedule"},
		{"get", func(c *Client) error { _, err := c.GetSchedule("abc"); return err }, "GET", "/api/manager/schedules/schedule/abc"},
		{"create", func(c *Client) error {
			_, err := c.CreateSchedule(map[string]interface{}{"name": "x"})
			return err
		}, "POST", "/api/manager/schedules/schedule"},
		{"update", func(c *Client) error {
			_, err := c.UpdateSchedule("abc", map[string]interface{}{"enabled": false})
			return err
		}, "PUT", "/api/manager/schedules/schedule/abc"},
		{"delete", func(c *Client) error { return c.DeleteSchedule("abc") }, "DELETE", "/api/manager/schedules/schedule/abc"},
		{"targets", func(c *Client) error { _, err := c.GetScheduleTargets(); return err }, "GET", "/api/manager/schedules/scheduletarget"},
		{"set default", func(c *Client) error {
			return c.SetScheduleTargetDefaultState(target, map[string]interface{}{"capabilities": map[string]interface{}{"onoff": false}})
		}, "PUT", "/api/manager/schedules/scheduletarget/homey:device:04ac5ce4/default-state"},
		{"unset default", func(c *Client) error { return c.UnsetScheduleTargetDefaultState(target) }, "DELETE", "/api/manager/schedules/scheduletarget/homey:device:04ac5ce4/default-state"},
		{"id with slash stays one segment", func(c *Client) error { return c.DeleteSchedule("a/b") }, "DELETE", "/api/manager/schedules/schedule/a%2Fb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, rec := recordingClient(t, `{}`)
			if err := tt.call(c); err != nil {
				t.Fatalf("call failed: %v", err)
			}
			if rec.method != tt.wantMethod || rec.path != tt.wantPath {
				t.Errorf("got %s %s, want %s %s", rec.method, rec.path, tt.wantMethod, tt.wantPath)
			}
		})
	}
}

func TestUpdateScheduleSendsBody(t *testing.T) {
	c, rec := recordingClient(t, `{}`)
	if _, err := c.UpdateSchedule("abc", map[string]interface{}{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	if rec.body["enabled"] != false {
		t.Errorf("body = %v, want enabled=false", rec.body)
	}
}
