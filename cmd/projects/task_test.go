package main

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestReadTask(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      string
		want    Task
		wantErr bool
	}{{
		name:    "empty",
		in:      "",
		wantErr: true,
	}, {
		name:    "malformed",
		in:      `{"id": "T1",`,
		wantErr: true,
	}, {
		name:    "trailing-data",
		in:      `{"id": "T1", "status": "todo"} {"id": "T2", "status": "todo"}`,
		wantErr: true,
	}, {
		name:    "duplicate-key",
		in:      `{"id": "T1", "id": "T2", "status": "todo"}`,
		wantErr: true,
	}, {
		name: "unknown-field",
		in:   `{"id": "T1", "status": "todo", "colour": "red"}`,
		want: Task{ID: "T1", Status: TaskStatusTODO},
	}, {
		name:    "status-missing",
		in:      `{"id": "T1"}`,
		wantErr: true,
	}, {
		name:    "status-null",
		in:      `{"id": "T1", "status": null}`,
		wantErr: true,
	}, {
		name:    "status-unknown",
		in:      `{"id": "T1", "status": "doing"}`,
		wantErr: true,
	}, {
		name: "claim-null",
		in:   `{"id": "T1", "status": "todo", "claim": null}`,
		want: Task{ID: "T1", Status: TaskStatusTODO},
	}, {
		name: "claim-empty",
		in:   `{"id": "T1", "status": "todo", "claim": {}}`,
		want: Task{ID: "T1", Status: TaskStatusTODO},
	}, {
		name:    "claim-wrong-type",
		in:      `{"id": "T1", "status": "todo", "claim": "paul"}`,
		wantErr: true,
	}, {
		name:    "claim-bad-time",
		in:      `{"id": "T1", "status": "in-progress", "claim": {"by": "paul", "at": "yesterday"}}`,
		wantErr: true,
	}, {
		name: "unclaimed",
		in:   `{"id": "T1", "title": "Create the repo", "blocked_by": ["T2", "T10"], "status": "todo"}`,
		want: Task{ID: "T1", Title: "Create the repo", BlockedBy: []string{"T2", "T10"}, Status: TaskStatusTODO},
	}, {
		name: "claimed",
		in:   `{"id": "T1", "status": "in-progress", "claim": {"by": "paul", "at": "2026-11-11T10:02:00Z"}}`,
		want: Task{ID: "T1", Status: TaskStatusInProgress, Claim: Claim{By: "paul", At: time.Date(2026, 11, 11, 10, 2, 0, 0, time.UTC)}},
	}} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "task.json")
			if err := os.WriteFile(path, []byte(c.in), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := readTaskFromFile(path)
			if c.wantErr {
				if err == nil {
					t.Errorf("readTask(%s) = %+v, want an error", c.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("readTask(%s): unexpected error: %v", c.in, err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("readTask(%s):\n got  %+v\n want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestAddTaskBlockedBy(t *testing.T) {
	t0 := func(t *testing.T, dir string) {
		in := `{
			"title": "first",
			"goal": "it works",
			"references": ["design.md"],
			"criteria": ["it works"],
			"expectations": ["it's short"],
			"status": "todo"
		}`
		if _, err := addTask(dir, strings.NewReader(in), "T"); err != nil {
			t.Fatalf("adding T0: %v", err)
		}
	}
	for _, c := range []struct {
		name      string
		blockedBy string
		wantErr   bool
	}{
		{name: "none", blockedBy: `[]`},
		{name: "existing", blockedBy: `["T0"]`},
		{name: "missing", blockedBy: `["T7"]`, wantErr: true},
		{name: "one-missing", blockedBy: `["T0", "T7"]`, wantErr: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			t0(t, dir)
			in := fmt.Sprintf(`{
				"title": "second",
				"goal": "it works",
				"references": ["design.md"],
				"criteria": ["it works"],
				"expectations": ["it's short"],
				"status": "todo",
				"blocked_by": %s
			}`, c.blockedBy)
			_, err := addTask(dir, strings.NewReader(in), "T")
			if !c.wantErr {
				if err != nil {
					t.Errorf("addTask(%s): unexpected error: %v", in, err)
				}
				return
			}
			if err == nil {
				t.Errorf("addTask(%s) succeeded, want err", in)
			}
			if _, err := os.Stat(filepath.Join(dir, "tasks", "T1", "task.json")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("addTask(%s) failed but still wrote tasks/T1/task.json", in)
			}
		})
	}
}

func TestAddTaskMissingField(t *testing.T) {
	dir := t.TempDir()
	full := map[string]any{
		"title":        "a task",
		"goal":         "goal works",
		"references":   []string{"design.md"},
		"criteria":     []string{"it works"},
		"expectations": []string{"it's short"},
		"status":       "todo",
	}
	without := func(key string) []byte {
		m := maps.Clone(full)
		delete(m, key)
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, c := range []struct {
		name        string
		in          []byte
		wantSuccess bool
	}{
		{name: "full", in: without(""), wantSuccess: true},
		{name: "title", in: without("title")},
		{name: "goal", in: without("goal")},
		{name: "references", in: without("references")},
		{name: "criteria", in: without("criteria")},
		{name: "expectations", in: without("expectations")},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := addTask(dir, bytes.NewReader(c.in), "T")
			switch {
			case c.wantSuccess && err != nil:
				t.Errorf("addTask(%q) failed, want success", c.in)
			case c.wantSuccess && err == nil:
				// good
			case !c.wantSuccess && err != nil:
				// good
			case !c.wantSuccess && err == nil:
				t.Errorf("addTask(%q) succeeded, want err", c.in)
			}
		})
	}
}

func TestNextID(t *testing.T) {
	for _, c := range []struct {
		name string
		ids  []string
		want string
	}{
		{name: "none", ids: nil, want: "T0"},
		{name: "one", ids: []string{"T0"}, want: "T1"},
		{name: "gap", ids: []string{"T1", "T5"}, want: "T6"},
		{name: "other-prefix", ids: []string{"A3"}, want: "T0"},
		{name: "mixed-prefix", ids: []string{"A3", "T2"}, want: "T3"},
		{name: "multi-digit", ids: []string{"T9", "T10"}, want: "T11"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var tasks []Task
			for _, id := range c.ids {
				tasks = append(tasks, Task{ID: id})
			}
			if got := nextID("T", tasks); got != c.want {
				t.Errorf("nextID(%q, %v) = %q, want %q", "T", c.ids, got, c.want)
			}
		})
	}
}

func TestReadTaskMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task.json")
	if got, err := readTaskFromFile(path); err == nil {
		t.Errorf("readTask of a missing file = %+v, want err", got)
	}
}
