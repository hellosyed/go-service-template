package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// startProcess builds the service and runs it as a process of its own, on a free port.
func startProcess(t *testing.T, env ...string) (cmd *exec.Cmd, url string, logs *bufio.Scanner) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), service)
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	cmd = exec.CommandContext(t.Context(), bin)
	cmd.Env = append([]string{"HTTP_ADDR=127.0.0.1:0"}, env...)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	logs = bufio.NewScanner(stdout)
	return cmd, "http://" + waitFor(t, logs, "listening")["addr"].(string), logs
}

// waitFor reads the log up to the line with this message.
func waitFor(t *testing.T, logs *bufio.Scanner, msg string) map[string]any {
	t.Helper()
	for logs.Scan() {
		var line map[string]any
		if err := json.Unmarshal(logs.Bytes(), &line); err != nil {
			t.Fatalf("not JSON: %s", logs.Text())
		}
		if line["msg"] == msg {
			return line
		}
	}
	t.Fatalf("the log ended without %q", msg)
	return nil
}

func get(t *testing.T, url string, header http.Header) (status int, body string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = header
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

func TestProcessFromStartToSIGTERM(t *testing.T) {
	cmd, url, logs := startProcess(t, "DRAIN_DELAY=1s")

	for _, path := range []string{"/livez", "/readyz"} {
		if status, body := get(t, url+path, nil); status != http.StatusOK {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}

	// The trace of the caller goes on in the log.
	const traceID = "0af7651916cd43dd8448eb211c80319c"
	caller := http.Header{"Traceparent": {"00-" + traceID + "-b7ad6b7169203331-01"}}
	if status, body := get(t, url+"/v1/hello/Ada", caller); status != http.StatusOK || !strings.Contains(body, "Ada") {
		t.Errorf("hello: %d %s", status, body)
	}
	if line := waitFor(t, logs, "request"); line["trace_id"] != traceID || line["route"] != "GET /v1/hello/{name}" {
		t.Errorf("access log: %v", line)
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitFor(t, logs, "draining")
	// Not ready is the first thing to happen after this line, but not part of it.
	for deadline := time.Now().Add(500 * time.Millisecond); ; time.Sleep(5 * time.Millisecond) {
		if status, _ := get(t, url+"/readyz", nil); status == http.StatusServiceUnavailable {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("still ready after SIGTERM")
		}
	}
	if status, _ := get(t, url+"/v1/hello/Ada", nil); status != http.StatusOK {
		t.Errorf("a request while draining got %d", status)
	}
	waitFor(t, logs, "stopped")
	if err := cmd.Wait(); err != nil {
		t.Errorf("exit: %v", err)
	}
}

func TestSecondSignalEndsTheProcessAtOnce(t *testing.T) {
	cmd, _, logs := startProcess(t, "DRAIN_DELAY=1m")
	_ = cmd.Process.Signal(syscall.SIGTERM)
	waitFor(t, logs, "draining")
	begin := time.Now()
	// The first signal hands the second one back to the system a moment later.
	ended := make(chan struct{})
	go func() { _ = cmd.Wait(); close(ended) }()
	for {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-ended:
			return
		case <-time.After(20 * time.Millisecond):
		}
		if time.Since(begin) > 10*time.Second {
			t.Fatal("still running")
		}
	}
}

func TestBadConfigurationIsAnError(t *testing.T) {
	err := run(t.Context(), func(key string) string {
		return map[string]string{"REQUEST_TIMEOUT": "soon"}[key]
	}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "REQUEST_TIMEOUT") {
		t.Errorf("got %v", err)
	}
}
