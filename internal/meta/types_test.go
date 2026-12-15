package meta

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseArgumentForms(t *testing.T) {
	raw := `[
		"--username",
		{"rules":[{"action":"allow","features":{"is_demo_user":true}}],"value":"--demo"},
		{"rules":[{"action":"allow","os":{"name":"osx"}}],"value":["-XstartOnFirstThread","-Dfoo=bar"]}
	]`

	var args []Argument
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		t.Fatalf("unmarshal arguments: %v", err)
	}
	if len(args) != 3 {
		t.Fatalf("got %d arguments, want 3", len(args))
	}

	if len(args[0].Rules) != 0 {
		t.Errorf("args[0].Rules = %v, want empty", args[0].Rules)
	}
	if !reflect.DeepEqual(args[0].Values, []string{"--username"}) {
		t.Errorf("args[0].Values = %v, want [--username]", args[0].Values)
	}

	if len(args[1].Rules) != 1 || args[1].Rules[0].Action != "allow" || !args[1].Rules[0].Features["is_demo_user"] {
		t.Errorf("args[1].Rules = %+v, unexpected", args[1].Rules)
	}
	if !reflect.DeepEqual(args[1].Values, []string{"--demo"}) {
		t.Errorf("args[1].Values = %v, want [--demo]", args[1].Values)
	}

	if len(args[2].Rules) != 1 || args[2].Rules[0].OS == nil || args[2].Rules[0].OS.Name != "osx" {
		t.Errorf("args[2].Rules = %+v, unexpected", args[2].Rules)
	}
	if !reflect.DeepEqual(args[2].Values, []string{"-XstartOnFirstThread", "-Dfoo=bar"}) {
		t.Errorf("args[2].Values = %v, want [-XstartOnFirstThread -Dfoo=bar]", args[2].Values)
	}
}
