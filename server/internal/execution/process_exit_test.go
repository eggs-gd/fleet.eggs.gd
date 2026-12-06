package execution

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

type bufferLog struct{ bytes.Buffer }

func (*bufferLog) Close() error { return nil }

var _ io.WriteCloser = (*bufferLog)(nil)

// exitedProcess is a process whose context ended the way the test says.
func exitedProcess(ctx context.Context, timeout time.Duration) (*RunningProcess, *bufferLog) {
	log := &bufferLog{}
	return &RunningProcess{Context: ctx, Timeout: timeout, LogFile: log}, log
}

func TestRecordProcessExit(t *testing.T) {
	t.Parallel()
	deadline, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-deadline.Done()
	exit3 := exec.Command("sh", "-c", "exit 3").Run()
	if exit3 == nil {
		t.Fatal("sh -c 'exit 3' succeeded")
	}

	cases := []struct {
		name       string
		ctx        context.Context
		err        error
		wantStatus string
		wantExec   string
		wantCode   int
		wantMsg    string
		wantLogged bool
	}{
		{name: "clean exit", ctx: context.Background(), wantStatus: "exited", wantExec: "succeeded"},
		{name: "non-zero exit", ctx: context.Background(), err: exit3, wantStatus: "failed", wantExec: "failed", wantCode: 3, wantMsg: "exit status 3", wantLogged: true},
		{name: "timeout", ctx: deadline, err: errors.New("signal: killed"), wantStatus: "failed", wantExec: "timed_out", wantMsg: "process timed out after 5s", wantLogged: true},
		{name: "binary missing", ctx: context.Background(), err: fmt.Errorf("start: %w", exec.ErrNotFound), wantStatus: "failed", wantExec: "provider_error", wantMsg: "executable file not found", wantLogged: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := &Service{cfg: Config{RuntimeRoot: t.TempDir()}}
			process, log := exitedProcess(tc.ctx, 5*time.Second)
			session := RuntimeSession{Agent: "claude"}

			s.recordProcessExit(&session, process, tc.err)

			if session.Status != tc.wantStatus || session.ExecutionStatus != tc.wantExec || session.ExitCode != tc.wantCode {
				t.Fatalf("status=%q execution=%q exit=%d, want %q %q %d", session.Status, session.ExecutionStatus, session.ExitCode, tc.wantStatus, tc.wantExec, tc.wantCode)
			}
			if !strings.Contains(session.ErrorMessage, tc.wantMsg) {
				t.Fatalf("error message %q, want it to contain %q", session.ErrorMessage, tc.wantMsg)
			}
			if session.ExitedAt == "" {
				t.Fatal("exit time not stamped")
			}
			if (session.ProviderError != nil) != (tc.wantExec == "provider_error") {
				t.Fatalf("provider error = %+v for execution status %q", session.ProviderError, session.ExecutionStatus)
			}
			if logged := strings.Contains(log.String(), "[core] session failed:"); logged != tc.wantLogged {
				t.Fatalf("failure noted in the session log = %v, want %v (log %q)", logged, tc.wantLogged, log.String())
			}
		})
	}
}
