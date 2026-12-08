package hub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gomesh/internal/agent"
	"gomesh/internal/protocol"
	"gomesh/internal/server/store"

	"github.com/gorilla/websocket"
)

func TestRemoteDesktopStream(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_hub.db")

	st, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}
	defer st.Close()

	h := New(st)
	defer h.Stop()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws/agent", func(w http.ResponseWriter, r *http.Request) {
		h.HandleAgentWS(w, r)
	})
	mux.HandleFunc("GET /ws/desktop", func(w http.ResponseWriter, r *http.Request) {
		h.HandleDesktopWS(w, r)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/agent"

	// Start agent in background
	ag, err := agent.NewClient(wsURL, tempDir)
	if err != nil {
		t.Fatalf("failed to create agent: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go ag.Run(ctx)

	// Wait for agent to become online
	var devID string
	for i := 0; i < 20; i++ {
		devices, err := st.ListDevices(context.Background())
		if err == nil && len(devices) > 0 && devices[0].Status == "online" {
			devID = devices[0].ID
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if devID == "" {
		t.Fatalf("agent did not become online")
	}

	// Connect browser desktop WebSocket client
	deskWSURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/desktop?device_id=" + devID
	browserConn, _, err := websocket.DefaultDialer.Dial(deskWSURL, nil)
	if err != nil {
		t.Fatalf("failed connecting desktop ws: %v", err)
	}
	defer browserConn.Close()

	// Wait for at least 1 desktop frame
	browserConn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var frame protocol.DesktopFramePayload
	err = browserConn.ReadJSON(&frame)
	if err != nil {
		t.Fatalf("failed reading desktop frame: %v", err)
	}

	if frame.Format != "jpeg" {
		t.Errorf("expected frame format jpeg, got %s", frame.Format)
	}
	if frame.Width <= 0 || frame.Height <= 0 {
		t.Errorf("expected valid resolution, got %dx%d", frame.Width, frame.Height)
	}
	if frame.Data == "" {
		t.Errorf("expected non-empty frame data")
	}

	// Send an input event
	input := protocol.DesktopInputPayload{
		Event: "mousemove",
		X:     100,
		Y:     100,
	}
	if err := browserConn.WriteJSON(input); err != nil {
		t.Fatalf("failed sending desktop input: %v", err)
	}
}

func TestRemoteDesktopReopenSession(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_reopen.db")

	st, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}
	defer st.Close()

	h := New(st)
	defer h.Stop()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws/agent", func(w http.ResponseWriter, r *http.Request) {
		h.HandleAgentWS(w, r)
	})
	mux.HandleFunc("GET /ws/desktop", func(w http.ResponseWriter, r *http.Request) {
		h.HandleDesktopWS(w, r)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/agent"
	ag, err := agent.NewClient(wsURL, tempDir)
	if err != nil {
		t.Fatalf("failed to create agent: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go ag.Run(ctx)

	var devID string
	for i := 0; i < 20; i++ {
		devices, err := st.ListDevices(context.Background())
		if err == nil && len(devices) > 0 && devices[0].Status == "online" {
			devID = devices[0].ID
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if devID == "" {
		t.Fatalf("agent did not become online")
	}

	deskWSURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/desktop?device_id=" + devID

	// Session 1
	conn1, _, err := websocket.DefaultDialer.Dial(deskWSURL, nil)
	if err != nil {
		t.Fatalf("failed connecting desktop ws 1: %v", err)
	}
	conn1.SetReadDeadline(time.Now().Add(5 * time.Second))
	var frame1 protocol.DesktopFramePayload
	if err := conn1.ReadJSON(&frame1); err != nil {
		conn1.Close()
		t.Fatalf("failed reading desktop frame 1: %v", err)
	}
	conn1.Close()

	// Immediately reopen Session 2 without sleeping long
	conn2, _, err := websocket.DefaultDialer.Dial(deskWSURL, nil)
	if err != nil {
		t.Fatalf("failed connecting desktop ws 2: %v", err)
	}
	defer conn2.Close()

	conn2.SetReadDeadline(time.Now().Add(5 * time.Second))
	var frame2 protocol.DesktopFramePayload
	if err := conn2.ReadJSON(&frame2); err != nil {
		t.Fatalf("failed reading desktop frame 2 after reopen: %v", err)
	}
	if frame2.Format != "jpeg" || frame2.Data == "" {
		t.Errorf("expected valid jpeg frame on reopened session, got format=%q len=%d", frame2.Format, len(frame2.Data))
	}
}

func TestHubReconnectKeepsDeviceOnline(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test_reconnect.db")

	st, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("failed to init store: %v", err)
	}
	defer st.Close()

	tok, err := st.CreateEnrollmentToken(context.Background(), "reconnect test", "test", 1)
	if err != nil {
		t.Fatalf("failed creating token: %v", err)
	}

	h := New(st)
	defer h.Stop()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws/agent", func(w http.ResponseWriter, r *http.Request) {
		h.HandleAgentWS(w, r)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/agent"
	hwUUID := "reconnect-hw-uuid-1234"

	dialAndHello := func() *websocket.Conn {
		conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatalf("dial agent ws failed: %v", err)
		}
		hello := protocol.HelloPayload{
			DeviceID:     hwUUID,
			HardwareUUID: hwUUID,
			Hostname:     "win11-test",
			OS:           "windows",
			Arch:         "amd64",
			AgentVersion: "v0.1.9",
			Token:        tok.Token,
		}
		if err := conn.WriteJSON(protocol.NewEnvelope(protocol.TypeHello, hello)); err != nil {
			t.Fatalf("write hello failed: %v", err)
		}
		var ack protocol.Envelope
		if err := conn.ReadJSON(&ack); err != nil {
			t.Fatalf("read hello ack failed: %v", err)
		}
		return conn
	}

	conn1 := dialAndHello()
	defer conn1.Close()

	// Reconnect immediately with same HardwareUUID/DeviceID before conn1 finishes closing
	conn2 := dialAndHello()
	defer conn2.Close()

	// Wait for conn1's defer cleanup to finish
	time.Sleep(150 * time.Millisecond)

	if _, ok := h.GetAgent(hwUUID); !ok {
		t.Fatalf("expected reconnected agent session %s to remain active in hub", hwUUID)
	}

	devices, err := st.ListDevices(context.Background())
	if err != nil || len(devices) != 1 {
		t.Fatalf("expected 1 device in store, got err=%v len=%d", err, len(devices))
	}
	if devices[0].Status != "online" {
		t.Fatalf("expected device status 'online' after reconnect, got %q", devices[0].Status)
	}
}
