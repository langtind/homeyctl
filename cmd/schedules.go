package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

// Schedule holds the fields of a Homey schedule that commands read.
// Full objects are passed through as JSON, so fields not named here survive.
type Schedule struct {
	ID         string            `json:"id"`
	Name       *string           `json:"name"`
	Enabled    bool              `json:"enabled"`
	Target     map[string]string `json:"target"`
	TargetURIs []string          `json:"targetUris"`
	Events     []json.RawMessage `json:"events"`
}

func (s Schedule) displayName() string {
	if s.Name == nil || *s.Name == "" {
		return "(unnamed)"
	}
	return *s.Name
}

func (s Schedule) targetLabel() string {
	label := s.Target["type"]
	if group := s.Target["classGroup"]; group != "" {
		label += "/" + group
	}
	if label == "" {
		return "-"
	}
	return label
}

// sortedValues turns Homey's id-keyed map into a flat array, ordered by the
// given key so output is stable between runs.
func sortedValues(data []byte, key func(json.RawMessage) string) ([]json.RawMessage, error) {
	var byID map[string]json.RawMessage
	if err := json.Unmarshal(data, &byID); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	items := make([]json.RawMessage, 0, len(byID))
	for _, v := range byID {
		items = append(items, v)
	}
	sort.SliceStable(items, func(i, j int) bool { return key(items[i]) < key(items[j]) })
	return items, nil
}

func parseSchedules(data []byte) ([]Schedule, []json.RawMessage, error) {
	raw, err := sortedValues(data, func(m json.RawMessage) string {
		var s Schedule
		_ = json.Unmarshal(m, &s)
		return strings.ToLower(s.displayName()) + "\x00" + s.ID
	})
	if err != nil {
		return nil, nil, err
	}
	schedules := make([]Schedule, len(raw))
	for i, m := range raw {
		if err := json.Unmarshal(m, &schedules[i]); err != nil {
			return nil, nil, fmt.Errorf("failed to parse schedule: %w", err)
		}
	}
	return schedules, raw, nil
}

// findSchedule finds a schedule by ID or by name (case-insensitive).
// A name shared by several schedules is refused, since acting on the wrong one
// changes the house.
func findSchedule(nameOrID string) (*Schedule, error) {
	data, err := apiClient.GetSchedules()
	if err != nil {
		return nil, err
	}
	schedules, _, err := parseSchedules(data)
	if err != nil {
		return nil, err
	}

	var matches []Schedule
	for _, s := range schedules {
		if s.ID == nameOrID {
			return &s, nil
		}
		if s.Name != nil && strings.EqualFold(*s.Name, nameOrID) {
			matches = append(matches, s)
		}
	}

	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("schedule not found: %s", nameOrID)
	case 1:
		return &matches[0], nil
	default:
		ids := make([]string, len(matches))
		for i, m := range matches {
			ids[i] = m.ID
		}
		return nil, fmt.Errorf("%d schedules are named %q; use the ID instead: %s", len(matches), nameOrID, strings.Join(ids, ", "))
	}
}

// readJSONObject reads a JSON object from a file, or from stdin when path is "-".
func readJSONObject(path string) (map[string]interface{}, error) {
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", path, err)
	}

	var obj map[string]interface{}
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, fmt.Errorf("invalid JSON in %s: %w", path, err)
	}
	if obj == nil {
		return nil, fmt.Errorf("%s must hold a JSON object, not null", path)
	}
	return obj, nil
}

var schedulesCmd = &cobra.Command{
	Use:   "schedules",
	Short: "Manage schedules",
	Long: `List, create, update, delete, enable and disable schedules.

A schedule sets devices, moods, variables or users to a state during weekly
time windows. When no event is active, a target returns to its default state.
Requires Homey v13.6.0 or later.

Run 'homeyctl schedules create --help' for the JSON format.`,
}

var schedulesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all schedules",
	Long: `List all schedules, optionally filtered by name.

Examples:
  homeyctl schedules list
  homeyctl schedules list --match "heat"`,
	RunE: func(cmd *cobra.Command, args []string) error {
		data, err := apiClient.GetSchedules()
		if err != nil {
			return err
		}
		schedules, raw, err := parseSchedules(data)
		if err != nil {
			return err
		}

		match, _ := cmd.Flags().GetString("match")
		var keptSchedules []Schedule
		keptRaw := []json.RawMessage{}
		for i, s := range schedules {
			if match != "" && !strings.Contains(strings.ToLower(s.displayName()), strings.ToLower(match)) {
				continue
			}
			keptSchedules = append(keptSchedules, s)
			keptRaw = append(keptRaw, raw[i])
		}

		if isTableFormat() {
			if len(keptSchedules) == 0 {
				fmt.Println("No schedules found.")
				return nil
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "NAME\tENABLED\tTARGET\tTARGETS\tEVENTS\tID")
			fmt.Fprintln(w, "----\t-------\t------\t-------\t------\t--")
			for _, s := range keptSchedules {
				enabled := "no"
				if s.Enabled {
					enabled = "yes"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%s\n", s.displayName(), enabled, s.targetLabel(), len(s.TargetURIs), len(s.Events), s.ID)
			}
			return w.Flush()
		}

		out, err := json.Marshal(keptRaw)
		if err != nil {
			return err
		}
		outputJSON(out)
		return nil
	},
}

var schedulesGetCmd = &cobra.Command{
	Use:   "get <name-or-id>",
	Short: "Get a schedule with its events",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		s, err := findSchedule(args[0])
		if err != nil {
			return err
		}
		data, err := apiClient.GetSchedule(s.ID)
		if err != nil {
			return err
		}
		outputJSON(data)
		return nil
	},
}

var schedulesCreateCmd = &cobra.Command{
	Use:   "create <json-file>",
	Short: "Create a schedule from JSON",
	Long: `Create a schedule from a JSON file, or from stdin with "-".

Format:
{
  "name": "Kitchen evenings",
  "enabled": true,
  "target": {"type": "device", "classGroup": "light"},
  "targetUris": ["homey:device:<device-id>"],
  "events": [
    {
      "days": ["monday", "tuesday", "wednesday", "thursday", "friday"],
      "start": {"type": "sunset", "offset": 0},
      "end": {"type": "time", "time": "23:00"},
      "conditions": {
        "presence": [{"property": "present", "value": true, "users": {"type": "all"}, "match": "any"}]
      },
      "state": {
        "homey:device:<device-id>": {"capabilities": {"onoff": true, "dim": 0.5}}
      }
    }
  ]
}

target.type:       device | mood | variable | user | homey | any
target.classGroup: light | socket | climate | fan | windowcoverings (devices only)
start/end:         {"type":"time","time":"HH:mm"} or {"type":"sunrise"|"sunset","offset":<-120..120 min>}
                   Either may add "random": {"min":-15,"max":15} (minutes, range must include 0).
                   null start or end means the event is open on that side.
days:              monday .. sunday
conditions (all optional, every listed condition must hold):
  presence:     [{"property":"present"|"asleep","value":bool,"users":{"type":"all"} or
                  {"type":"selected","userIds":[...]},"match":"all"|"any"}]
  zoneActivity: [{"zoneId":"<uuid>","active":bool,"keepFor":<minutes>}]
  logic:        [{"variables":{"type":"selected","variableIds":[...]},"operator":"eq"|"neq"|"gt"|
                  "gte"|"lt"|"lte"|"contains","value":...}]
  capabilities: [{"uri":"homey:device:<id>:<capability>","operator":"lt","value":16,"matchFor":<minutes>}]
state per target URI:
  device:   {"capabilities":{"onoff":true,"target_temperature":21}}
  mood:     {}
  variable: {"value":...}
  user:     {"enabled":true}
endState (optional) sets a state when the event ends, instead of the default state.

The --name flag overrides the name in the file.

Examples:
  homeyctl schedules create kitchen.json
  homeyctl schedules create heating.json --name "Heating" --disabled
  cat plan.json | homeyctl schedules create -`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		schedule, err := readJSONObject(args[0])
		if err != nil {
			return err
		}
		if name, _ := cmd.Flags().GetString("name"); name != "" {
			schedule["name"] = name
		}
		if disabled, _ := cmd.Flags().GetBool("disabled"); disabled {
			schedule["enabled"] = false
		}
		if _, ok := schedule["target"]; !ok {
			return fmt.Errorf(`schedule needs a "target", for example {"type": "device"}`)
		}

		result, err := apiClient.CreateSchedule(schedule)
		if err != nil {
			return err
		}

		if isTableFormat() {
			var s Schedule
			if err := json.Unmarshal(result, &s); err != nil {
				return fmt.Errorf("failed to parse response: %w", err)
			}
			fmt.Printf("Created schedule: %s (%s)\n", s.displayName(), s.ID)
			return nil
		}
		outputJSON(result)
		return nil
	},
}

var schedulesUpdateCmd = &cobra.Command{
	Use:   "update <name-or-id> <json-file>",
	Short: "Update a schedule from JSON",
	Long: `Update a schedule from a JSON file, or from stdin with "-".

Only the fields you send change. "events" replaces the whole event list, so
fetch the schedule first when you change one event.

Examples:
  homeyctl schedules get "Heating" > heating.json
  # Edit heating.json
  homeyctl schedules update "Heating" heating.json
  echo '{"name": "Heating weekdays"}' | homeyctl schedules update "Heating" -`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		s, err := findSchedule(args[0])
		if err != nil {
			return err
		}
		updates, err := readJSONObject(args[1])
		if err != nil {
			return err
		}
		// The schedule's own id may come along from 'get'; the server refuses
		// any other id in the body.
		if id, ok := updates["id"]; ok && id != s.ID {
			return fmt.Errorf("id in %s (%v) does not match schedule %s", args[1], id, s.ID)
		}

		result, err := apiClient.UpdateSchedule(s.ID, updates)
		if err != nil {
			return err
		}
		if isTableFormat() {
			fmt.Printf("Updated schedule: %s\n", s.displayName())
			return nil
		}
		outputJSON(result)
		return nil
	},
}

func setScheduleEnabled(nameOrID string, enabled bool) error {
	s, err := findSchedule(nameOrID)
	if err != nil {
		return err
	}
	if _, err := apiClient.UpdateSchedule(s.ID, map[string]interface{}{"enabled": enabled}); err != nil {
		return err
	}
	verb := "Disabled"
	if enabled {
		verb = "Enabled"
	}
	fmt.Printf("%s schedule: %s\n", verb, s.displayName())
	return nil
}

var schedulesEnableCmd = &cobra.Command{
	Use:   "enable <name-or-id>",
	Short: "Enable a schedule",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return setScheduleEnabled(args[0], true)
	},
}

var schedulesDisableCmd = &cobra.Command{
	Use:   "disable <name-or-id>",
	Short: "Disable a schedule",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return setScheduleEnabled(args[0], false)
	},
}

var schedulesDeleteCmd = &cobra.Command{
	Use:   "delete <name-or-id>",
	Short: "Delete a schedule",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		s, err := findSchedule(args[0])
		if err != nil {
			return err
		}
		if err := apiClient.DeleteSchedule(s.ID); err != nil {
			return err
		}
		fmt.Printf("Deleted schedule: %s\n", s.displayName())
		return nil
	},
}

var schedulesTargetsCmd = &cobra.Command{
	Use:   "targets",
	Short: "List targets that have schedules, with their default state",
	Long: `List every target (device, mood, variable, user) that a schedule controls,
the schedules that control it, and its default state.

Examples:
  homeyctl schedules targets
  homeyctl schedules targets --format table`,
	RunE: func(cmd *cobra.Command, args []string) error {
		data, err := apiClient.GetScheduleTargets()
		if err != nil {
			return err
		}
		raw, err := sortedValues(data, func(m json.RawMessage) string {
			var t struct {
				TargetURI string `json:"targetUri"`
			}
			_ = json.Unmarshal(m, &t)
			return t.TargetURI
		})
		if err != nil {
			return err
		}

		if isTableFormat() {
			if len(raw) == 0 {
				fmt.Println("No schedule targets found.")
				return nil
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "TARGET\tSCHEDULES\tDEFAULT STATE")
			fmt.Fprintln(w, "------\t---------\t-------------")
			for _, m := range raw {
				var t struct {
					TargetURI    string          `json:"targetUri"`
					ScheduleIDs  []string        `json:"scheduleIds"`
					DefaultState json.RawMessage `json:"defaultState"`
				}
				if err := json.Unmarshal(m, &t); err != nil {
					return fmt.Errorf("failed to parse target: %w", err)
				}
				state := "built-in"
				if len(t.DefaultState) > 0 && string(t.DefaultState) != "null" {
					state = string(t.DefaultState)
				}
				fmt.Fprintf(w, "%s\t%d\t%s\n", t.TargetURI, len(t.ScheduleIDs), state)
			}
			return w.Flush()
		}

		out, err := json.Marshal(raw)
		if err != nil {
			return err
		}
		outputJSON(out)
		return nil
	},
}

var schedulesDefaultStateCmd = &cobra.Command{
	Use:   "default-state",
	Short: "Set or clear the state a target returns to between events",
	Long: `Set or clear the default state of a schedule target.

Without a default state of your own, Homey uses a built-in one: lights and
sockets turn off, blinds and curtains open.`,
}

var schedulesDefaultStateSetCmd = &cobra.Command{
	Use:   "set <target-uri> <json-file>",
	Short: "Set a target's default state",
	Long: `Set a target's default state from a JSON file, or from stdin with "-".

The JSON has the same shape as an event state:
  device:   {"capabilities": {"target_temperature": 17}}
  variable: {"value": false}
  user:     {"enabled": false}

Examples:
  echo '{"capabilities":{"target_temperature":17}}' | \
    homeyctl schedules default-state set homey:device:<id> -`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		state, err := readJSONObject(args[1])
		if err != nil {
			return err
		}
		if err := apiClient.SetScheduleTargetDefaultState(args[0], state); err != nil {
			return err
		}
		fmt.Printf("Set default state for %s\n", args[0])
		return nil
	},
}

var schedulesDefaultStateUnsetCmd = &cobra.Command{
	Use:   "unset <target-uri>",
	Short: "Go back to Homey's built-in default state",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := apiClient.UnsetScheduleTargetDefaultState(args[0]); err != nil {
			return err
		}
		fmt.Printf("Cleared default state for %s\n", args[0])
		return nil
	},
}

func init() {
	rootCmd.AddCommand(schedulesCmd)

	schedulesListCmd.Flags().String("match", "", "Filter schedules by name (case-insensitive)")
	schedulesCreateCmd.Flags().String("name", "", "Schedule name (overrides the name in the file)")
	schedulesCreateCmd.Flags().Bool("disabled", false, "Create the schedule disabled")

	schedulesDefaultStateCmd.AddCommand(schedulesDefaultStateSetCmd)
	schedulesDefaultStateCmd.AddCommand(schedulesDefaultStateUnsetCmd)

	schedulesCmd.AddCommand(schedulesListCmd)
	schedulesCmd.AddCommand(schedulesGetCmd)
	schedulesCmd.AddCommand(schedulesCreateCmd)
	schedulesCmd.AddCommand(schedulesUpdateCmd)
	schedulesCmd.AddCommand(schedulesEnableCmd)
	schedulesCmd.AddCommand(schedulesDisableCmd)
	schedulesCmd.AddCommand(schedulesDeleteCmd)
	schedulesCmd.AddCommand(schedulesTargetsCmd)
	schedulesCmd.AddCommand(schedulesDefaultStateCmd)
}
