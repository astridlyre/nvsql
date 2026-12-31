package dbtest

import (
	"net"
	"os"
	"testing"
)

// Elsewhere returns an address of this machine that looks like that of another one,
// because it leads through the network.
func Elsewhere(t *testing.T) string {
	t.Helper()
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && !network.IP.IsLoopback() && network.IP.To4() != nil {
			return network.IP.String()
		}
	}
	if os.Getenv("NVSQL_REQUIRE_DB") != "" {
		t.Fatal("this machine has no network")
	}
	t.Skip("this machine has no network")
	return ""
}
