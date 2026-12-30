package backup

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestParseResticVersion(t *testing.T) {
	cases := []struct {
		out                 string
		major, minor, patch int
		ok                  bool
		supported           bool
	}{
		{"restic 0.20.0 compiled with go1.26.10 on windows/amd64\n", 0, 20, 0, true, true},
		{"restic 0.17.0 compiled with go1.24.0\n", 0, 17, 0, true, true},
		{"restic 0.16.4 compiled with go1.22.0\n", 0, 16, 4, true, false},
		{"restic 1.2.3\n", 1, 2, 3, true, true},
		{"unexpected output\n", 0, 0, 0, false, false},
	}
	for _, tc := range cases {
		major, minor, patch, ok := parseResticVersion(tc.out)
		if ok != tc.ok || major != tc.major || minor != tc.minor || patch != tc.patch {
			t.Errorf("parseResticVersion(%q) = %d.%d.%d,%v", tc.out, major, minor, patch, ok)
		}
		if ok && resticVersionSupported(major, minor) != tc.supported {
			t.Errorf("supported(%d.%d) = %v, want %v", major, minor, !tc.supported, tc.supported)
		}
	}
}

func TestClassifyResticFailure(t *testing.T) {
	cases := []struct {
		name      string
		stderr    string
		wantCode  string
		retryable bool
		contains  string
	}{
		{"access denied", "Fatal: unable to open repository: AccessDenied (HTTP 403)", "auth", false, "403 AccessDenied"},
		{"no such bucket", "Fatal: NoSuchBucket: The specified bucket does not exist", "bucket", false, "bucket-name"},
		{"lock", "Fatal: repository is already locked exclusively by PID 1", "lock", true, "锁定"},
		{"network timeout", "dial tcp 1.2.3.4:443: i/o timeout", "network", true, "无法连接 Cloudflare R2"},
		{"proxy", "proxyconnect tcp: dial tcp 127.0.0.1:7890: connectex: connection refused", "network", true, "无法连接"},
		{"quota", "insufficient storage quota exceeded", "quota", false, "配额"},
		{"generic", "Fatal: something odd happened\n", "restic", false, "something odd happened"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyResticFailure(tc.stderr, "", "bucket-name")
			if got.Code != tc.wantCode {
				t.Errorf("code = %q, want %q", got.Code, tc.wantCode)
			}
			if got.Retryable != tc.retryable {
				t.Errorf("retryable = %v, want %v", got.Retryable, tc.retryable)
			}
			if !strings.Contains(got.Message, tc.contains) {
				t.Errorf("message %q does not contain %q", got.Message, tc.contains)
			}
		})
	}
	// Empty detail still yields a readable message.
	if got := classifyResticFailure("", "", "b"); got.Message == "" || got.Code != "restic" {
		t.Errorf("empty failure = %+v", got)
	}
}

func TestErrorOutputDetectors(t *testing.T) {
	if !isRepoMissingOutput("Fatal: unable to open config file: repository does not exist", "") {
		t.Error("missing repo output not detected")
	}
	if isRepoMissingOutput("AccessDenied", "") {
		t.Error("auth error misdetected as missing repo")
	}
	if !isRepoExistsOutput("Fatal: create repository failed: config already exists", "") {
		t.Error("existing repo output not detected")
	}
	if !isLockOutput("Fatal: repository is already locked", "") {
		t.Error("lock output not detected")
	}
}

func TestParseSnapshotsJSONFiltersMuseAndSorts(t *testing.T) {
	raw := `[
		{"id":"bbbbbbbb1111","short_id":"bbbbbbbb","time":"2026-12-29T03:00:00.5+08:00","hostname":"DESKTOP-A","tags":["muse","trigger:schedule"]},
		{"id":"cccccccc2222","short_id":"cccccccc","time":"2026-12-30T03:00:00+08:00","hostname":"","tags":["other"]},
		{"id":"aaaaaaaa3333","short_id":"","time":"2026-12-30T03:00:00+08:00","hostname":"","tags":["muse","trigger:manual"]}
	]`
	snaps, err := parseSnapshotsJSON(raw, "FALLBACK")
	if err != nil {
		t.Fatalf("parseSnapshotsJSON: %v", err)
	}
	if len(snaps) != 2 {
		t.Fatalf("len = %d, want 2 (%+v)", len(snaps), snaps)
	}
	if snaps[0].ID != "aaaaaaaa3333" || snaps[0].ShortID != "aaaaaaaa" || snaps[0].Kind != "manual" || snaps[0].Hostname != "FALLBACK" {
		t.Errorf("first snapshot = %+v", snaps[0])
	}
	if snaps[1].ID != "bbbbbbbb1111" || snaps[1].Kind != "schedule" || snaps[1].Hostname != "DESKTOP-A" {
		t.Errorf("second snapshot = %+v", snaps[1])
	}
	if empty, err := parseSnapshotsJSON("", "x"); err != nil || len(empty) != 0 {
		t.Errorf("empty snapshots = %v err=%v", empty, err)
	}
	if _, err := parseSnapshotsJSON("not json", "x"); err == nil {
		t.Error("invalid JSON should fail")
	}
}

func TestBackupStatsParsesNDJSON(t *testing.T) {
	st := &backupStats{}
	if st.applyLine("not json line") {
		t.Error("non-JSON line marked changed")
	}
	if !st.applyLine(`{"message_type":"status","percent_done":0.5,"total_files":4,"files_done":2,"total_bytes":100,"bytes_done":50,"current_files":["/covers/1.jpg"]}`) {
		t.Fatal("status line not parsed")
	}
	if st.Percent != 0.5 || st.FilesDone != 2 || st.TotalFiles != 4 || st.BytesDone != 50 || st.TotalBytes != 100 {
		t.Errorf("stats after status = %+v", st)
	}
	if !st.applyLine(`{"message_type":"summary","snapshot_id":"deadbeef","data_added":4200,"total_files_processed":8,"total_bytes_processed":256}`) {
		t.Fatal("summary line not parsed")
	}
	if st.SnapshotID != "deadbeef" || st.DataAdded != 4200 || st.TotalFilesProcessed != 8 || st.Percent != 1 {
		t.Errorf("stats after summary = %+v", st)
	}
	// Restore status uses files_restored / bytes_restored.
	r := &backupStats{}
	if !r.applyLine(`{"message_type":"status","percent_done":0.25,"total_files":10,"files_restored":3,"total_bytes":1000,"bytes_restored":250}`) {
		t.Fatal("restore status not parsed")
	}
	if r.FilesDone != 3 || r.TotalFiles != 10 || r.BytesDone != 250 || r.TotalBytes != 1000 {
		t.Errorf("restore stats = %+v", r)
	}
}

func TestResticEnvInjectsCredentialsOutOfBand(t *testing.T) {
	svc, _, _ := newTestService(t)
	target := targetConfig{AccountID: "acct", AccessKeyID: "AKIA", Secret: "SECRET"}
	env := svc.resticEnv(target)
	if got := envValue(env, "AWS_ACCESS_KEY_ID"); got != "AKIA" {
		t.Errorf("AWS_ACCESS_KEY_ID = %q", got)
	}
	if got := envValue(env, "AWS_SECRET_ACCESS_KEY"); got != "SECRET" {
		t.Errorf("AWS_SECRET_ACCESS_KEY = %q", got)
	}
	if got := envValue(env, "AWS_DEFAULT_REGION"); got != "auto" {
		t.Errorf("AWS_DEFAULT_REGION = %q", got)
	}
	args := svc.resticBaseArgs(repoURL("acct", "bucket", "muse-backup", "device"))
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "AKIA") || strings.Contains(joined, "SECRET") {
		t.Errorf("credentials leaked into args: %s", joined)
	}
	for _, want := range []string{"--insecure-no-password", "s3.region=auto", "s3.bucket-lookup=path", "--cache-dir"} {
		if !strings.Contains(joined, want) {
			t.Errorf("base args missing %q: %s", want, joined)
		}
	}
	// setEnvVar replaces existing keys instead of duplicating them.
	env = setEnvVar([]string{"Path=C:\\x", "AWS_ACCESS_KEY_ID=old"}, "AWS_ACCESS_KEY_ID", "new")
	count := 0
	for _, entry := range env {
		if strings.HasPrefix(entry, "AWS_ACCESS_KEY_ID=") {
			count++
			if entry != "AWS_ACCESS_KEY_ID=new" {
				t.Errorf("entry = %q", entry)
			}
		}
	}
	if count != 1 {
		t.Errorf("AWS_ACCESS_KEY_ID appears %d times", count)
	}
}

func TestEnsureRepoInitialisesMissingRepoAndClassifiesAuthError(t *testing.T) {
	svc, _, _ := newTestService(t)
	info := ResticInfo{Available: true, Path: "restic.exe", Version: "0.20.0"}
	target := targetConfig{AccountID: "acct", Bucket: "bucket", Prefix: "muse-backup", AccessKeyID: "AKIA", Secret: "SECRET"}
	cfg := config{DeviceID: "device-1"}

	t.Run("missing repo is initialised", func(t *testing.T) {
		runner := &fakeRunner{}
		runner.handler = func(call cmdCall) cmdResult {
			switch resticCommand(call.Args) {
			case "cat":
				return cmdResult{ExitCode: 1, Stderr: "Fatal: unable to open config file: repository does not exist\n"}
			case "init":
				return cmdResult{ExitCode: 0}
			}
			return cmdResult{ExitCode: 99}
		}
		svc.runner = runner
		if err := svc.ensureRepo(context.Background(), info, target, cfg); err != nil {
			t.Fatalf("ensureRepo: %v", err)
		}
		calls := runner.Calls()
		if len(calls) != 2 || resticCommand(calls[0].Args) != "cat" || resticCommand(calls[1].Args) != "init" {
			t.Fatalf("commands = %+v", calls)
		}
		initCall := calls[1]
		if repoArg(initCall.Args) != "s3:https://acct.r2.cloudflarestorage.com/bucket/muse-backup/device-1" {
			t.Errorf("repo = %q", repoArg(initCall.Args))
		}
		if flagValue(initCall.Args, "--cache-dir") == "" {
			t.Error("cache dir missing")
		}
		if envValue(initCall.Env, "AWS_SECRET_ACCESS_KEY") != "SECRET" {
			t.Error("secret env missing on init")
		}
	})

	t.Run("auth failure is not treated as missing repo", func(t *testing.T) {
		runner := &fakeRunner{}
		runner.def = cmdResult{ExitCode: 1, Stderr: "Fatal: unable to open config file: AccessDenied (HTTP 403)"}
		svc.runner = runner
		err := svc.ensureRepo(context.Background(), info, target, cfg)
		if err == nil {
			t.Fatal("expected error")
		}
		var coded *codedError
		if !errors.As(err, &coded) || coded.Code != "auth" {
			t.Errorf("error = %#v", err)
		}
		if calls := runner.Calls(); len(calls) != 1 {
			t.Errorf("should not init after auth failure, calls=%d", len(calls))
		}
	})

	t.Run("existing repo is reused", func(t *testing.T) {
		runner := &fakeRunner{}
		runner.def = cmdResult{ExitCode: 0, Stdout: "{}"}
		svc.runner = runner
		if err := svc.ensureRepo(context.Background(), info, target, cfg); err != nil {
			t.Fatalf("ensureRepo: %v", err)
		}
		if calls := runner.Calls(); len(calls) != 1 || resticCommand(calls[0].Args) != "cat" {
			t.Errorf("calls = %+v", calls)
		}
	})
}

func TestProbeResticVersionAndAvailability(t *testing.T) {
	svc, _, _ := newTestService(t)

	svc.runner = &fakeRunner{def: cmdResult{ExitCode: 0, Stdout: "restic 0.20.0 compiled with go1.26.10 on windows/amd64\n"}}
	info := svc.RecheckResticInfo()
	if !info.Available || info.Version != "0.20.0" {
		t.Errorf("info = %+v", info)
	}

	svc.runner = &fakeRunner{def: cmdResult{ExitCode: 0, Stdout: "restic 0.16.4 compiled with go1.22.0\n"}}
	svc.resticMu.Lock()
	svc.resticCacheOK = false
	svc.resticMu.Unlock()
	info = svc.resticInfo()
	if info.Available || !strings.Contains(info.Error, "版本过低") {
		t.Errorf("old restic info = %+v", info)
	}

	svc.lookupRestic = func() (string, error) { return "", errors.New("未找到 restic 组件：请重新安装 Muse") }
	svc.resticMu.Lock()
	svc.resticCacheOK = false
	svc.resticMu.Unlock()
	info = svc.resticInfo()
	if info.Available || !strings.Contains(info.Error, "未找到 restic") {
		t.Errorf("missing restic info = %+v", info)
	}
}
