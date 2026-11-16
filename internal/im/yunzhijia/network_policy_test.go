package yunzhijia

import (
	"net"
	"testing"
)

func TestUnrestrictedNetworkEndpoint(t *testing.T) {
	t.Setenv("WEKNORA_NETWORK_UNRESTRICTED", "true")
	if _, err := validateEndpointURL("https://192.168.95.47:3453/api", "https", "example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := validateEndpointURL("http://192.168.95.47/api", "https", "example.com"); err == nil {
		t.Fatal("protocol validation disabled")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	conn, err := safeDialContext(t.Context(), "tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}
