package subtitle

import (
	"context"
	"testing"
	"time"
)

func TestSourceDiskKeyIdentifiesTheVolume(t *testing.T) {
	cases := []struct {
		name string
		path string
		want string
	}{
		{name: "windows drive", path: `F:\movies\ABP-123.mp4`, want: "F:"},
		{name: "lowercase drive", path: `f:\movies\ABP-123.mp4`, want: "F:"},
		{name: "windows forward slashes", path: `H:/movies/ABP-123.mp4`, want: "H:"},
		{name: "mac external volume", path: "/Volumes/Media/Films/ABP-123.mp4", want: "/Volumes/Media"},
		{name: "posix root", path: "/home/user/films/ABP-123.mp4", want: "/"},
		{name: "blank", path: "  ", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sourceDiskKey(tc.path); got != tc.want {
				t.Fatalf("sourceDiskKey(%q) = %q, want %q", tc.path, got, tc.want)
			}
		})
	}
}

func TestDiskGatesRunOneExtractionPerVolumeAtATime(t *testing.T) {
	gates := newDiskGates()
	first, ok := gates.acquire(context.Background(), "F:", nil)
	if !ok {
		t.Fatal("first acquire failed")
	}
	firstReleased := false
	releaseFirst := func() {
		if !firstReleased {
			firstReleased = true
			first()
		}
	}
	defer releaseFirst()

	waited := make(chan struct{}, 1)
	second := make(chan func(), 1)
	go func() {
		release, ok := gates.acquire(context.Background(), "F:", func() { waited <- struct{}{} })
		if ok {
			second <- release
		}
	}()
	select {
	case <-waited:
	case <-time.After(time.Second):
		t.Fatal("second acquire did not report waiting on the busy volume")
	}
	select {
	case release := <-second:
		release()
		t.Fatal("second extraction started while the first still held the volume")
	case <-time.After(50 * time.Millisecond):
	}

	// A different volume is not blocked by the held one.
	other, ok := gates.acquire(context.Background(), "H:", nil)
	if !ok {
		t.Fatal("acquire on another volume failed")
	}
	other()

	releaseFirst()
	select {
	case release := <-second:
		release()
	case <-time.After(time.Second):
		t.Fatal("second extraction did not start after the first released the volume")
	}
}

func TestDiskGatesStopWaitingWhenTheTaskIsCancelled(t *testing.T) {
	gates := newDiskGates()
	release, ok := gates.acquire(context.Background(), "F:", nil)
	if !ok {
		t.Fatal("first acquire failed")
	}
	defer release()

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan bool, 1)
	go func() {
		_, ok := gates.acquire(ctx, "F:", nil)
		result <- ok
	}()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case ok := <-result:
		if ok {
			t.Fatal("cancelled task acquired the busy volume")
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled acquire did not return")
	}
}

func TestDiskGatesDoNotGateTasksWithoutAVolume(t *testing.T) {
	gates := newDiskGates()
	first, ok := gates.acquire(context.Background(), "", nil)
	if !ok {
		t.Fatal("first acquire failed")
	}
	second, ok := gates.acquire(context.Background(), "", nil)
	if !ok {
		t.Fatal("second acquire failed")
	}
	second()
	first()
}
