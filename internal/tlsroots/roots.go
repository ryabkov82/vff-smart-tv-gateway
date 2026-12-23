package tlsroots

import (
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"fmt"
	"sync"
)

//go:embed cacert.pem
var mozillaPEM []byte

var (
	once sync.Once
	pool *x509.CertPool
	err  error
)

func Pool() (*x509.CertPool, error) {
	once.Do(func() {
		pool = x509.NewCertPool()
		if !pool.AppendCertsFromPEM(mozillaPEM) {
			err = fmt.Errorf("embedded ca bundle is invalid")
			pool = nil
		}
	})
	return pool, err
}

func Config(serverName string) (*tls.Config, error) {
	p, err := Pool()
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		ServerName: serverName,
		RootCAs:    p,
		MinVersion: tls.VersionTLS12,
	}, nil
}
