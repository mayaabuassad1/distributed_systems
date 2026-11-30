package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitialStateSnapshotValidation(t *testing.T) {
	tests := []struct {
		name     string
		snapshot string
		wantErr  string
	}{
		{
			name:     "ID comes from the map key",
			snapshot: `state { players { key: "alice" value { name: "Alice" score: 0 } } }`,
		},
		{
			name:     "empty ID",
			snapshot: `state { players { key: "" value { name: "Alice" } } }`,
			wantErr:  "player ID cannot be empty",
		},
		{
			name:     "empty name",
			snapshot: `state { players { key: "alice" value {} } }`,
			wantErr:  `player "alice" has an empty name`,
		},
		{
			name:     "negative score",
			snapshot: `state { players { key: "alice" value { name: "Alice" score: -3 } } }`,
			wantErr:  `player "alice" has negative score -3`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "snapshot.txtpb")
			if err := os.WriteFile(path, []byte(tt.snapshot), 0600); err != nil {
				t.Fatal(err)
			}
			state, err := initialState(path)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || state != nil {
					t.Fatalf("initialState() = %v, %v, want nil state and error containing %q", state, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if player := state.GetPlayers()["alice"]; player.GetId() != "alice" || player.GetName() != "Alice" {
				t.Fatalf("restored player = %v, want Alice with ID alice", player)
			}
		})
	}
}
