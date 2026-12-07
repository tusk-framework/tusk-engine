package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tusk-framework/tusk-engine/internal/config"
)

type fakeProvider struct {
	snapshot RuntimeSnapshot
}

func (f fakeProvider) Snapshot() RuntimeSnapshot {
	return f.snapshot
}

func readySnapshot() RuntimeSnapshot {
	now := time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)

	return RuntimeSnapshot{
		EngineState:       EngineRunning,
		ReadinessReason:   ReadinessReady,
		DesiredWorkers:    2,
		ReadyWorkers:      2,
		ActiveWorkers:     0,
		TotalWorkers:      2,
		WorkerCountsKnown: true,
		StartedAt:         now,
		StateChangedAt:    now,
	}
}

func TestHealthAndReadinessUseStableStatusCodes(t *testing.T) {
	tests := []struct {
		name       string
		snapshot   RuntimeSnapshot
		path       string
		wantCode   int
		wantStatus string
		wantReason string
	}{
		{
			name:       "starting health is alive",
			snapshot:   RuntimeSnapshot{EngineState: EngineStarting, ReadinessReason: ReadinessStarting},
			path:       "/v1/healthz",
			wantCode:   200,
			wantStatus: "ok",
		},
		{
			name:       "stopping health is alive",
			snapshot:   RuntimeSnapshot{EngineState: EngineStopping, ReadinessReason: ReadinessStopping},
			path:       "/v1/healthz",
			wantCode:   200,
			wantStatus: "ok",
		},
		{
			name:       "ready readiness succeeds",
			snapshot:   readySnapshot(),
			path:       "/v1/readyz",
			wantCode:   200,
			wantStatus: "ready",
		},
		{
			name:       "no workers is not ready",
			snapshot:   RuntimeSnapshot{EngineState: EngineRunning, ReadinessReason: ReadinessNoWorkers},
			path:       "/v1/readyz",
			wantCode:   503,
			wantStatus: "not_ready",
			wantReason: "no_workers",
		},
		{
			name:       "failed process is unavailable",
			snapshot:   RuntimeSnapshot{EngineState: EngineFailed, ReadinessReason: ReadinessProcessFailed},
			path:       "/v1/readyz",
			wantCode:   503,
			wantStatus: "not_ready",
			wantReason: "process_failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server, err := NewServer(
				config.ControlConfig{Enabled: true, Address: "127.0.0.1", Port: 9091},
				fakeProvider{snapshot: tt.snapshot},
				Metadata{EngineName: "tusk-engine", Version: "0.1.0"},
			)
			if err != nil {
				t.Fatalf("NewServer() error = %v", err)
			}

			recorder := httptest.NewRecorder()
			request := httptest.NewRequest("GET", tt.path, nil)
			server.Handler().ServeHTTP(recorder, request)

			if recorder.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d; body = %s", recorder.Code, tt.wantCode, recorder.Body.String())
			}

			var body map[string]interface{}
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatalf("response is not JSON: %v", err)
			}
			if body["version"] != "v1" || body["status"] != tt.wantStatus {
				t.Fatalf("response = %v", body)
			}
			if tt.wantReason != "" && body["error"] != tt.wantStatus {
				t.Fatalf("error = %v, want %s", body["error"], tt.wantStatus)
			}
			if tt.wantReason != "" && body["reason"] != tt.wantReason {
				t.Fatalf("reason = %v, want %s", body["reason"], tt.wantReason)
			}
			if tt.path == "/v1/readyz" {
				workers, ok := body["workers"].(map[string]interface{})
				if !ok {
					t.Fatalf("workers response = %v", body["workers"])
				}
				if _, ok := workers["known"]; !ok {
					t.Fatalf("workers response lacks knowledge flag: %v", workers)
				}
			}
		})
	}
}

func TestRemoteControlProtectsAllEndpoints(t *testing.T) {
	server, err := NewServer(
		config.ControlConfig{Enabled: true, Address: "0.0.0.0", Port: 9091, Token: "secret"},
		fakeProvider{snapshot: readySnapshot()},
		Metadata{EngineName: "tusk-engine", Version: "0.1.0"},
	)
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}

	for _, path := range []string{"/v1/healthz", "/v1/readyz", "/v1/metadata", "/v1/metrics"} {
		t.Run(path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest("GET", path, nil)
			server.Handler().ServeHTTP(recorder, request)

			if recorder.Code != 401 {
				t.Fatalf("unauthenticated status = %d, want 401", recorder.Code)
			}
			if recorder.Body.String() == "secret" {
				t.Fatal("response must not echo the token")
			}
		})
	}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/v1/metadata", nil)
	request.Header.Set("Authorization", "Bearer secret")
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != 200 {
		t.Fatalf("authenticated status = %d, want 200", recorder.Code)
	}
}

func TestRemoteUnauthorizedResponseUsesVersionedJSON(t *testing.T) {
	server, err := NewServer(
		config.ControlConfig{Enabled: true, Address: "0.0.0.0", Port: 9091, Token: "secret"},
		fakeProvider{snapshot: readySnapshot()},
		Metadata{EngineName: "tusk-engine", Version: "0.1.0"},
	)
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}

	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/v1/healthz", nil))

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	var body map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if body["version"] != "v1" || body["error"] != "unauthorized" || body["message"] != "authentication required" {
		t.Fatalf("response = %v, want versioned unauthorized contract", body)
	}
}

func TestDisabledControlDoesNotExposeRoutes(t *testing.T) {
	server, err := NewServer(
		config.ControlConfig{Enabled: false},
		fakeProvider{snapshot: readySnapshot()},
		Metadata{EngineName: "tusk-engine", Version: "0.1.0"},
	)
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}

	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/v1/healthz", nil))
	if recorder.Code != 404 {
		t.Fatalf("disabled status = %d, want 404", recorder.Code)
	}
}

func TestCustomMetricsPathReplacesDefaultRoute(t *testing.T) {
	server, err := NewServer(
		config.ControlConfig{Enabled: true, Address: "127.0.0.1", Port: 9091, MetricsPath: "/admin/metrics"},
		fakeProvider{snapshot: readySnapshot()},
		Metadata{EngineName: "tusk-engine", Version: "0.1.0"},
	)
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}

	for _, path := range []string{"/v1/metrics", "/admin/metrics"} {
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		want := http.StatusNotFound
		if path == "/admin/metrics" {
			want = http.StatusOK
		}
		if recorder.Code != want {
			t.Fatalf("GET %s status = %d, want %d", path, recorder.Code, want)
		}
	}
}

func TestServerBindsBeforeReportingReadyAndStops(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve control port: %v", err)
	}
	port := reserved.Addr().(*net.TCPAddr).Port
	if err := reserved.Close(); err != nil {
		t.Fatalf("release control port: %v", err)
	}

	server, err := NewServer(
		config.ControlConfig{Enabled: true, Address: "127.0.0.1", Port: port},
		fakeProvider{snapshot: readySnapshot()},
		Metadata{EngineName: "tusk-engine", Version: "0.1.0"},
	)
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- server.Start()
	}()

	readyContext, cancelReady := context.WithTimeout(context.Background(), time.Second)
	if err := server.WaitReady(readyContext); err != nil {
		cancelReady()
		t.Fatalf("WaitReady() error = %v", err)
	}
	cancelReady()

	response, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/v1/readyz")
	if err != nil {
		t.Fatalf("GET /v1/readyz: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatalf("ready status = %d, want 200", response.StatusCode)
	}

	stopContext, cancelStop := context.WithTimeout(context.Background(), time.Second)
	if err := server.Stop(stopContext); err != nil {
		cancelStop()
		t.Fatalf("Stop() error = %v", err)
	}
	cancelStop()

	select {
	case err := <-serverErr:
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("server did not stop")
	}
}

func TestResilienceServerStopClearsRunAndClosesPrivateListener(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := reserved.Addr().(*net.TCPAddr).Port
	reserved.Close()
	ingest, err := NewResilienceIngestServer()
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(config.ControlConfig{Enabled: true, Address: "127.0.0.1", Port: port}, fakeProvider{snapshot: readySnapshot()}, Metadata{Resilience: ingest})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- server.Start() }()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := server.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ingest.Store().Record(report("worker", 1, "payments", "open"), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := server.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ingest.Stop(ctx); err != nil {
		t.Fatalf("deferred second receiver stop failed: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if ingest.Store().Snapshot(time.Now(), true).Status != "unavailable" || ingest.Token() != "" {
		t.Fatal("private run state survived stop")
	}
	connection, err := net.DialTimeout("tcp", strings.TrimPrefix(ingest.URL(), "http://"), 100*time.Millisecond)
	if err == nil {
		connection.Close()
		t.Fatal("private listener still accepts connections")
	}
	next, err := NewResilienceIngestServer()
	if err != nil {
		t.Fatal(err)
	}
	defer next.Stop(context.Background())
	if next.Token() == "" || next.Token() == ingest.Token() || next.Store().Snapshot(time.Now(), true).Status != "unavailable" {
		t.Fatal("new run reused old state")
	}
}

func TestResilienceServerPropagatesPrivateServeFailure(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := reserved.Addr().(*net.TCPAddr).Port
	reserved.Close()
	ingest, err := NewResilienceIngestServer()
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(config.ControlConfig{Enabled: true, Address: "127.0.0.1", Port: port}, fakeProvider{snapshot: readySnapshot()}, Metadata{Resilience: ingest})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- server.Start() }()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := server.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ingest.listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ingest.Store().Record(report("worker", 1, "payments", "open"), time.Now()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("private listener failure was hidden")
		}
	case <-ctx.Done():
		_ = server.Stop(context.Background())
		t.Fatal("control server did not report private listener failure")
	}
	if err := server.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ingest.Store().Snapshot(time.Now(), true).Status != "unavailable" {
		t.Fatal("private run state survived unexpected listener failure")
	}
}

func TestResiliencePrivateReadinessFailureReleasesPublicListener(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := reserved.Addr().(*net.TCPAddr).Port
	reserved.Close()
	ingest, err := NewResilienceIngestServer()
	if err != nil {
		t.Fatal(err)
	}
	if err := ingest.listener.Close(); err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(config.ControlConfig{Enabled: true, Address: "127.0.0.1", Port: port}, fakeProvider{snapshot: readySnapshot()}, Metadata{Resilience: ingest})
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Start(); err == nil {
		t.Fatal("Start() succeeded with unavailable private listener")
	}
	public, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("public listener leaked after startup failure: %v", err)
	}
	public.Close()
}

func TestResilienceServerStopWithExpiredContextForceClosesBothListeners(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := reserved.Addr().(*net.TCPAddr).Port
	reserved.Close()
	ingest, err := NewResilienceIngestServer()
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(config.ControlConfig{Enabled: true, Address: "127.0.0.1", Port: port}, fakeProvider{snapshot: readySnapshot()}, Metadata{Resilience: ingest})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- server.Start() }()
	readyContext, cancelReady := context.WithTimeout(context.Background(), time.Second)
	defer cancelReady()
	if err := server.WaitReady(readyContext); err != nil {
		t.Fatal(err)
	}
	stopContext, cancelStop := context.WithCancel(context.Background())
	cancelStop()
	if err := server.Stop(stopContext); err != nil {
		t.Fatalf("Stop() with expired context = %v, want forced cleanup success", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("control server did not exit after forced close")
	}
	select {
	case <-ingest.stopDone:
	case <-time.After(time.Second):
		t.Fatal("private receiver shutdown did not complete")
	}
	public, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("public listener remained bound: %v", err)
	}
	public.Close()
	private, err := net.Listen("tcp", strings.TrimPrefix(ingest.URL(), "http://"))
	if err != nil {
		t.Fatalf("private listener remained bound: %v", err)
	}
	private.Close()
}

func TestResilienceServerStopWithExpiredContextClosesActivePublicConnection(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := reserved.Addr().(*net.TCPAddr).Port
	reserved.Close()
	server, err := NewServer(config.ControlConfig{Enabled: true, Address: "127.0.0.1", Port: port}, fakeProvider{snapshot: readySnapshot()}, Metadata{})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan error, 1)
	go func() { started <- server.Start() }()
	readyContext, cancelReady := context.WithTimeout(context.Background(), time.Second)
	defer cancelReady()
	if err := server.WaitReady(readyContext); err != nil {
		t.Fatal(err)
	}

	connection, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintf(connection, "GET /v1/readyz HTTP/1.1\r\nHost: localhost\r\n")
	if err != nil {
		t.Fatal(err)
	}
	stopContext, cancelStop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancelStop()
	if err := server.Stop(stopContext); err != nil {
		t.Fatalf("Stop() = %v", err)
	}
	_ = connection.SetReadDeadline(time.Now().Add(time.Second))
	for {
		_, err := connection.Read(make([]byte, 1024))
		if err == nil {
			continue
		}
		var timeout interface{ Timeout() bool }
		if errors.As(err, &timeout) && timeout.Timeout() {
			t.Fatal("active public connection remained open after forced shutdown")
		}
		break
	}
	_ = connection.Close()
	select {
	case err := <-started:
		if err != nil {
			t.Fatalf("Start() = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("public server remained active after forced shutdown")
	}
}

func TestControlHTTPServerConfiguresTimeouts(t *testing.T) {
	srv := newControlHTTPServer(http.NewServeMux())
	if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 {
		t.Fatalf("expected all control server timeouts to be positive, got ReadHeader=%v Read=%v Write=%v Idle=%v",
			srv.ReadHeaderTimeout, srv.ReadTimeout, srv.WriteTimeout, srv.IdleTimeout)
	}
}
