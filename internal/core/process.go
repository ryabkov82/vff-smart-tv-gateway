package core

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/secret"
)

type Process struct {
	cmd     *exec.Cmd
	cfgPath string
	logFile *os.File
	job     jobHandle
	done    chan struct{}
	waitErr error
	stop    sync.Once
}

func Start(bin, runtimeDir string, cfg []byte, socksAddr string) (*Process, error) {
	if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
		return nil, err
	}
	if err := secret.Restrict(runtimeDir); err != nil {
		return nil, err
	}
	cfgPath := filepath.Join(runtimeDir, "xray-runtime.json")
	if err := os.WriteFile(cfgPath, cfg, 0o600); err != nil {
		return nil, err
	}
	if err := secret.Restrict(cfgPath); err != nil {
		_ = os.Remove(cfgPath)
		return nil, err
	}
	logPath := filepath.Join(runtimeDir, "xray-runtime.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		_ = os.Remove(cfgPath)
		return nil, err
	}
	if err := secret.Restrict(logPath); err != nil {
		_ = logFile.Close()
		_ = os.Remove(cfgPath)
		_ = os.Remove(logPath)
		return nil, err
	}
	cmd := exec.Command(bin, "run", "-c", cfgPath)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	configureCmd(cmd)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		_ = os.Remove(cfgPath)
		_ = os.Remove(logPath)
		return nil, err
	}
	job, err := attachJob(cmd)
	if err != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		_ = logFile.Close()
		_ = os.Remove(cfgPath)
		_ = os.Remove(logPath)
		return nil, err
	}
	p := &Process{cmd: cmd, cfgPath: cfgPath, job: job, logFile: logFile, done: make(chan struct{})}
	go func() {
		p.waitErr = cmd.Wait()
		close(p.done)
	}()
	if err := waitReady(socksAddr, 8*time.Second); err != nil {
		_ = p.Stop()
		return nil, err
	}
	return p, nil
}

func waitReady(addr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			c.Close()
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("xray socks is not ready")
}

func (p *Process) Kill() {
	if p != nil && p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
}

func (p *Process) Done() <-chan struct{} {
	if p == nil || p.done == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return p.done
}

func (p *Process) Stop() error {
	if p == nil {
		return nil
	}
	p.stop.Do(func() {
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		if p.done != nil {
			<-p.done
		}
		closeJob(p.job)
		if p.logFile != nil {
			_ = p.logFile.Close()
			p.logFile = nil
		}
		if p.cfgPath != "" {
			_ = os.Remove(p.cfgPath)
			_ = os.Remove(filepath.Join(filepath.Dir(p.cfgPath), "xray-runtime.log"))
		}
	})
	return nil
}

func PortFree(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("port busy: %s", addr)
	}
	return ln.Close()
}
