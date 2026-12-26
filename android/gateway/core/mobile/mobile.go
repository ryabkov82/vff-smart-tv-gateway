package mobile

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/vpnforfriends/vff-smart-tv-gateway/android/gateway/core/engine"
)

var (
	mu   sync.Mutex
	inst *engine.Engine
)

func Init(home string) error {
	mu.Lock()
	defer mu.Unlock()
	e := engine.New(home)
	if err := e.Init(); err != nil {
		return err
	}
	inst = e
	return nil
}

func SnapshotJSON() (string, error) {
	e, err := current()
	if err != nil {
		return "", err
	}
	return marshal(e.Snapshot())
}

func ImportURL(rawURL string) (string, error) {
	e, err := current()
	if err != nil {
		return "", err
	}
	profiles, supported, err := e.Import(rawURL)
	if err != nil {
		return "", err
	}
	return marshal(map[string]int{"profiles": profiles, "supported": supported})
}

func Refresh() (string, error) {
	e, err := current()
	if err != nil {
		return "", err
	}
	profiles, supported, err := e.Refresh()
	if err != nil {
		return "", err
	}
	return marshal(map[string]int{"profiles": profiles, "supported": supported})
}

func DeleteSubscription() error {
	e, err := current()
	if err != nil {
		return err
	}
	return e.DeleteSubscription()
}

func ServersJSON() (string, error) {
	e, err := current()
	if err != nil {
		return "", err
	}
	servers, err := e.Servers()
	if err != nil {
		return "", err
	}
	return marshal(servers)
}

func Select(index int) error {
	e, err := current()
	if err != nil {
		return err
	}
	return e.Select(index)
}

func SetExternalDNS(value string) error {
	e, err := current()
	if err != nil {
		return err
	}
	return e.SetExternalDNS(value)
}

func Start(lanIP string, prefix int) error {
	e, err := current()
	if err != nil {
		return err
	}
	return e.Start(lanIP, prefix)
}

func Stop() error {
	e, err := current()
	if err != nil {
		return err
	}
	return e.Stop()
}

func StopWithReason(reason string) error {
	e, err := current()
	if err != nil {
		return err
	}
	return e.StopWithReason(reason)
}

func Healthy() error {
	e, err := current()
	if err != nil {
		return err
	}
	return e.Healthy()
}

func ProbeHTTPS() error {
	e, err := current()
	if err != nil {
		return err
	}
	return e.ProbeHTTPS()
}

func DomainsJSON() (string, error) {
	return marshal(engine.YouTubeDomains())
}

func Version() string {
	return engine.Version
}

func Redact(value string) string {
	return engine.Redact(value)
}

func current() (*engine.Engine, error) {
	mu.Lock()
	defer mu.Unlock()
	if inst == nil {
		return nil, fmt.Errorf("gateway core is not initialized")
	}
	return inst, nil
}

func marshal(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
