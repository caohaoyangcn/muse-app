package taskexec

import (
	"testing"

	"muse-app/backend/tasks"
)

func TestSubtitleSourceDriveReadsPayloadHint(t *testing.T) {
	cases := []struct {
		name    string
		payload string
		want    string
	}{
		{name: "drive", payload: `{"force":true,"sourceDrive":"e:"}`, want: "E:"},
		{name: "trimmed", payload: `{"sourceDrive":" I: "}`, want: "I:"},
		{name: "missing", payload: `{"force":true}`, want: ""},
		{name: "invalid", payload: `{`, want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			task := tasks.Task{Payload: []byte(tc.payload)}
			if got := subtitleSourceDrive(task); got != tc.want {
				t.Fatalf("subtitleSourceDrive(%s) = %q, want %q", tc.payload, got, tc.want)
			}
		})
	}
}
