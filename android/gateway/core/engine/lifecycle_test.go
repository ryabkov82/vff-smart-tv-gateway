package engine

import (
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/config"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/secret"
)

func TestFailedStartKeepsErrorUntilUserStop(t *testing.T) {
	e := newTestEngine(t)
	if err := e.Start("192.168.0.10", 24); err == nil {
		t.Fatal("expected start failure")
	}
	snap := e.Snapshot()
	if snap.State != StateError || snap.Message == "" {
		t.Fatalf("error lost: %#v", snap)
	}
	if snap.CoreRunning || snap.SNIListening {
		t.Fatal("failed start must release core and listener")
	}
	msg := snap.Message
	if e.Snapshot().Message != msg {
		t.Fatal("diagnostic message must stay until the next user action")
	}
	if err := e.Stop(); err != nil {
		t.Fatal(err)
	}
	after := e.Snapshot()
	if after.State != StateError || after.Message != msg {
		t.Fatalf("stop must keep failed-start diagnostic: %#v", after)
	}
}

func TestDoubleStartAndStopAreSafe(t *testing.T) {
	e := newTestEngine(t)
	SetStateForTest(e, StateRunning)
	if err := e.Start("192.168.0.10", 24); err != nil {
		t.Fatalf("second start while running must be ignored: %v", err)
	}
	e.mu.Lock()
	state := e.state
	e.mu.Unlock()
	if state != StateRunning {
		t.Fatalf("state=%s", state)
	}
	if err := e.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := e.Stop(); err != nil {
		t.Fatal(err)
	}
	if e.Snapshot().State != StateStopped {
		t.Fatalf("state=%s", e.Snapshot().State)
	}
	if err := e.Start("192.168.0.10", 24); err == nil {
		t.Fatal("start after stop without subscription must fail")
	}
	if e.Snapshot().State != StateError {
		t.Fatalf("state=%s", e.Snapshot().State)
	}
}

func TestStopDuringStartDoesNotBecomeRunning(t *testing.T) {
	e := newTestEngine(t)
	hold := make(chan struct{})
	SetStartHoldForTest(hold)
	defer SetStartHoldForTest(nil)

	done := make(chan error, 1)
	go func() { done <- e.Start("192.168.0.10", 24) }()
	deadline := time.Now().Add(2 * time.Second)
	for e.Snapshot().State != StateStarting && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if e.Snapshot().State != StateStarting {
		t.Fatalf("state=%s", e.Snapshot().State)
	}
	if err := e.Stop(); err != nil {
		t.Fatal(err)
	}
	close(hold)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("start did not finish after stop")
	}
	snap := e.Snapshot()
	if snap.State == StateRunning {
		t.Fatal("cancelled start must not become running")
	}
	if snap.CoreRunning || snap.SNIListening {
		t.Fatal("cancelled start must release resources")
	}
}

func TestPartialStartFailureReleasesResources(t *testing.T) {
	e := newTestEngine(t)
	if err := e.Start("8.8.8.8", 24); err == nil {
		t.Fatal("public address must be rejected")
	}
	snap := e.Snapshot()
	if snap.State != StateError {
		t.Fatalf("state=%s", snap.State)
	}
	if snap.Message == "" {
		t.Fatal("missing error message")
	}
	assertNoGatewaySockets(t)
}

func TestSubscriptionChangesBlockedWhileGatewayBusy(t *testing.T) {
	e := newTestEngine(t)
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "testdata", "subscription", "vff-xray.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := secret.WriteFile(secret.CachePath(config.SecretDir(e.home)), body); err != nil {
		t.Fatal(err)
	}
	if err := secret.WriteFile(secret.URLPath(config.SecretDir(e.home)), []byte("https://example.test/sub\n")); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{StateStarting, StateRunning, StateStopping} {
		SetStateForTest(e, state)
		if _, _, err := e.Import("https://example.test/other"); err == nil {
			t.Fatalf("import must be blocked in %s", state)
		}
		if _, _, err := e.Refresh(); err == nil {
			t.Fatalf("refresh must be blocked in %s", state)
		}
		if err := e.DeleteSubscription(); err == nil {
			t.Fatalf("delete must be blocked in %s", state)
		}
		if err := e.Select(0); err == nil {
			t.Fatalf("select must be blocked in %s", state)
		}
		if !e.Snapshot().ConfigLocked {
			t.Fatalf("config must be locked in %s", state)
		}
	}
	SetStateForTest(e, StateStopped)
	if err := e.Select(0); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentStartStop(t *testing.T) {
	e := newTestEngine(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = e.Start("192.168.0.10", 24)
		}()
		go func() {
			defer wg.Done()
			_ = e.Stop()
		}()
	}
	wg.Wait()
	_ = e.Stop()
	snap := e.Snapshot()
	if snap.CoreRunning || snap.SNIListening {
		t.Fatal("resources remained after concurrent start/stop")
	}
	assertNoGatewaySockets(t)
}

func TestStopWithReasonKeepsNetworkMessage(t *testing.T) {
	e := newTestEngine(t)
	SetStateForTest(e, StateRunning)
	if err := e.StopWithReason("Wi-Fi адрес изменился. Обновите экспериментальный DNS и запустите шлюз снова."); err != nil {
		t.Fatal(err)
	}
	snap := e.Snapshot()
	if snap.State != StateError {
		t.Fatalf("state=%s", snap.State)
	}
	if snap.Message == "" || snap.CoreRunning || snap.SNIListening {
		t.Fatalf("unexpected snapshot %#v", snap)
	}
}

func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	home := t.TempDir()
	e := New(home)
	if err := e.Init(); err != nil {
		t.Fatal(err)
	}
	return e
}

func assertNoGatewaySockets(t *testing.T) {
	t.Helper()
	for _, addr := range []string{"127.0.0.1:18780"} {
		conn, err := net.DialTimeout("tcp", addr, 150*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			t.Fatalf("socket still open: %s", addr)
		}
	}
}
