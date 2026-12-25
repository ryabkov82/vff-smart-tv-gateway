package main

import (
	"fmt"
	"os"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/extdns"
)

func main() {
	if err := extdns.Run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
