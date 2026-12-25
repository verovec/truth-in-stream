package config

import "testing"

func TestLoadClaudeBridge(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    ClaudeBridge
		wantErr bool
	}{
		{
			name: "defaults",
			env:  map[string]string{"CLAUDE_BRIDGE_TOKEN": "secret"},
			want: ClaudeBridge{Port: 8787, Token: "secret", MaxPlanUse: 0.9},
		},
		{
			name: "overrides",
			env: map[string]string{
				"CLAUDE_BRIDGE_TOKEN":        "secret",
				"CLAUDE_BRIDGE_PORT":         "9999",
				"CLAUDE_BRIDGE_MAX_PLAN_USE": "0.5",
			},
			want: ClaudeBridge{Port: 9999, Token: "secret", MaxPlanUse: 0.5},
		},
		{name: "missing token", wantErr: true},
		{name: "invalid port", env: map[string]string{"CLAUDE_BRIDGE_TOKEN": "secret", "CLAUDE_BRIDGE_PORT": "0"}, wantErr: true},
		{name: "plan use above one", env: map[string]string{"CLAUDE_BRIDGE_TOKEN": "secret", "CLAUDE_BRIDGE_MAX_PLAN_USE": "90"}, wantErr: true},
		{name: "plan use not a number", env: map[string]string{"CLAUDE_BRIDGE_TOKEN": "secret", "CLAUDE_BRIDGE_MAX_PLAN_USE": "NaN"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, key := range []string{"CLAUDE_BRIDGE_TOKEN", "CLAUDE_BRIDGE_PORT", "CLAUDE_BRIDGE_MAX_PLAN_USE"} {
				t.Setenv(key, tt.env[key])
			}
			got, err := LoadClaudeBridge()
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, want error %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
