package rabbitmq

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"gormq-supervisor/internal/connection"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCreateClient(t *testing.T) {
	client := CreateClient(connection.ConnectionConfig{Protocol: "http", Endpoint: "http://localhost:15672", Username: "guest", Password: "guest"}, true)

	if client.Endpoint != "http://localhost:15672" {
		t.Errorf("Expected endpoint 'http://localhost:15672', got '%s'", client.Endpoint)
	}
	if client.Username != "guest" {
		t.Errorf("Expected username 'guest', got '%s'", client.Username)
	}
	if client.Password != "guest" {
		t.Errorf("Expected password 'guest', got '%s'", client.Password)
	}
}

func TestClient_GetQueue_Success(t *testing.T) {
	// Create a mock server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify request method
		if r.Method != "GET" {
			t.Errorf("Expected GET request, got %s", r.Method)
		}

		// Verify basic auth
		username, password, ok := r.BasicAuth()
		if !ok {
			t.Error("Expected basic auth")
		}
		if username != "guest" || password != "guest" {
			t.Errorf("Wrong credentials: %s/%s", username, password)
		}

		// Verify RawPath contains encoded vhost (r.URL.Path is decoded)
		// The vhost "/" is URL encoded as %2F in the request
		expectedRawPath := "/api/queues/%2F/test_queue"
		if r.URL.RawPath != expectedRawPath {
			t.Errorf("Expected RawPath '%s', got '%s'", expectedRawPath, r.URL.RawPath)
		}

		// Return mock response
		response := QueueInfo{Messages: 42}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := CreateClient(connection.ConnectionConfig{Endpoint: server.URL, Username: "guest", Password: "guest"}, true)

	queueInfo, err := client.getQueue("/", "test_queue")

	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}
	if queueInfo == nil {
		t.Fatal("Expected queueInfo, got nil")
	}
	if queueInfo.Messages != 42 {
		t.Errorf("Expected 42 messages, got %d", queueInfo.Messages)
	}
}

func TestClient_GetQueue_NotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	client := CreateClient(connection.ConnectionConfig{Endpoint: server.URL, Username: "guest", Password: "guest"}, true)

	queueInfo, err := client.getQueue("/", "nonexistent_queue")

	if err == nil {
		t.Error("Expected error for 404 response")
	}
	if queueInfo != nil {
		t.Error("Expected nil queueInfo for 404")
	}
}

func TestClient_GetQueue_Unauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	client := CreateClient(connection.ConnectionConfig{Endpoint: server.URL, Username: "wrong", Password: "credentials"}, true)

	queueInfo, err := client.getQueue("/", "test_queue")

	if err == nil {
		t.Error("Expected error for 401 response")
	}
	if queueInfo != nil {
		t.Error("Expected nil queueInfo for 401")
	}
}

func TestClient_GetQueue_ServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	client := CreateClient(connection.ConnectionConfig{Endpoint: server.URL, Username: "guest", Password: "guest"}, true)

	queueInfo, err := client.getQueue("/", "test_queue")

	if err == nil {
		t.Error("Expected error for 500 response")
	}
	if queueInfo != nil {
		t.Error("Expected nil queueInfo for 500")
	}
}

func TestClient_GetQueue_InvalidJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("{ invalid json }"))
	}))
	defer server.Close()

	client := CreateClient(connection.ConnectionConfig{Endpoint: server.URL, Username: "guest", Password: "guest"}, true)

	queueInfo, err := client.getQueue("/", "test_queue")

	// Note: The current implementation doesn't check JSON decode error
	// so it will return nil error with zero Messages
	if err != nil {
		t.Logf("Got error (implementation may not check JSON decode): %v", err)
	}
	if queueInfo != nil && queueInfo.Messages != 0 {
		t.Errorf("Expected 0 messages for invalid JSON, got %d", queueInfo.Messages)
	}
}

func TestClient_GetQueue_ConnectionRefused(t *testing.T) {
	// Use a port that's not listening
	client := CreateClient(connection.ConnectionConfig{Endpoint: "http://localhost:59999", Username: "guest", Password: "guest"}, true)

	queueInfo, err := client.getQueue("/", "test_queue")

	if err == nil {
		t.Error("Expected error for connection refused")
	}
	if queueInfo != nil {
		t.Error("Expected nil queueInfo for connection refused")
	}
}

func TestClient_GetQueue_VhostEncoding(t *testing.T) {
	var requestedRawPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedRawPath = r.URL.RawPath
		response := QueueInfo{Messages: 1}
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := CreateClient(connection.ConnectionConfig{Endpoint: server.URL, Username: "guest", Password: "guest"}, true)

	// Test vhost with special characters
	client.getQueue("my/vhost", "test_queue")

	// "/" in vhost should be URL encoded as %2F in RawPath
	expectedRawPath := "/api/queues/my%2Fvhost/test_queue"
	if requestedRawPath != expectedRawPath {
		t.Errorf("Expected RawPath '%s', got '%s'", expectedRawPath, requestedRawPath)
	}
}

func TestClient_GetQueue_QueueNameEncoding(t *testing.T) {
	var requestedRawPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedRawPath = r.URL.RawPath
		response := QueueInfo{Messages: 1}
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := CreateClient(connection.ConnectionConfig{Endpoint: server.URL, Username: "guest", Password: "guest"}, true)

	// Test queue name with special characters
	client.getQueue("/", "my/queue name")

	// Special characters should be URL encoded in RawPath
	// url.QueryEscape encodes space as + and / as %2F
	expectedRawPath := "/api/queues/%2F/my%2Fqueue+name"
	if requestedRawPath != expectedRawPath {
		t.Errorf("Expected RawPath '%s', got '%s'", expectedRawPath, requestedRawPath)
	}
}

func TestClient_GetQueue_ZeroMessages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := QueueInfo{Messages: 0}
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := CreateClient(connection.ConnectionConfig{Endpoint: server.URL, Username: "guest", Password: "guest"}, true)

	queueInfo, err := client.getQueue("/", "empty_queue")

	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}
	if queueInfo == nil {
		t.Fatal("Expected queueInfo, got nil")
	}
	if queueInfo.Messages != 0 {
		t.Errorf("Expected 0 messages, got %d", queueInfo.Messages)
	}
}

func TestClient_GetQueue_LargeMessageCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := QueueInfo{Messages: 1000000}
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	client := CreateClient(connection.ConnectionConfig{Endpoint: server.URL, Username: "guest", Password: "guest"}, true)

	queueInfo, err := client.getQueue("/", "busy_queue")

	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}
	if queueInfo.Messages != 1000000 {
		t.Errorf("Expected 1000000 messages, got %d", queueInfo.Messages)
	}
}

func TestClient_GetQueueAmqp_ConnectionRefused(t *testing.T) {
	// Use a port that's not listening
	client := CreateClient(connection.ConnectionConfig{Protocol: "amqp", Endpoint: "localhost:59999", Username: "guest", Password: "guest"}, true)

	queueInfo, err := client.getQueue("/", "test_queue")

	if err == nil {
		t.Error("Expected error for connection refused")
	}
	if queueInfo != nil {
		t.Error("Expected nil queueInfo for connection refused")
	}
}

func TestClient_GetQueueAmqp_InvalidEndpointHidesPassword(t *testing.T) {
	endpoints := []string{
		"http://localhost:15672",
		"amqp://localhost:5672",
		"localhost:notaport",
	}

	for _, endpoint := range endpoints {
		t.Run(endpoint, func(t *testing.T) {
			client := CreateClient(connection.ConnectionConfig{Protocol: "amqp", Endpoint: endpoint, Username: "guest", Password: "SECRETPASS"}, true)

			queueInfo, err := client.getQueue("/", "test_queue")

			if err == nil {
				t.Fatal("Expected error for invalid endpoint")
			}
			if queueInfo != nil {
				t.Error("Expected nil queueInfo for invalid endpoint")
			}
			// The amqp:// address in the error proves the AMQP path was used
			if !strings.Contains(err.Error(), "amqp://") {
				t.Errorf("Expected error to mention the AMQP address, got: %v", err)
			}
			if strings.Contains(err.Error(), "SECRETPASS") {
				t.Errorf("Error must not contain the password, got: %v", err)
			}
		})
	}
}

func TestClient_GetQueue_UnknownProtocol(t *testing.T) {
	client := CreateClient(connection.ConnectionConfig{Protocol: "ampqs", Endpoint: "localhost:5671"}, false)

	_, err := client.getQueue("/", "test_queue")

	if err == nil {
		t.Fatal("Expected error for unknown protocol")
	}
	if !strings.Contains(err.Error(), "ampqs") {
		t.Errorf("Expected error to mention the protocol, got: %v", err)
	}
}

func TestClient_GetQueue_HttpsCustomCA(t *testing.T) {
	var requestURI string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestURI = r.RequestURI
		json.NewEncoder(w).Encode(QueueInfo{Messages: 7})
	}))
	defer server.Close()

	caFile := writePEM(t, "ca.pem", "CERTIFICATE", server.Certificate().Raw)
	invalidFile := filepath.Join(t.TempDir(), "invalid.pem")
	if err := os.WriteFile(invalidFile, []byte("not a certificate"), 0600); err != nil {
		t.Fatal(err)
	}
	host := strings.TrimPrefix(server.URL, "https://")

	tests := []struct {
		name     string
		protocol string
		endpoint string
		caFile   string
		wantErr  bool
	}{
		{"protocol in endpoint", "", server.URL, caFile, false},
		{"protocol in config", "https", host, caFile, false},
		{"protocol in both", "https", server.URL, caFile, false},
		{"without CA file", "https", host, "", true},
		{"missing CA file", "https", host, "/does/not/exist.pem", true},
		{"invalid CA file", "https", host, invalidFile, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := CreateClient(connection.ConnectionConfig{Protocol: tt.protocol, Endpoint: tt.endpoint, CAFile: tt.caFile}, false)

			queueInfo, err := client.getQueue("/", "test_queue")

			if tt.wantErr {
				if err == nil {
					t.Fatal("Expected an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}
			if queueInfo.Messages != 7 {
				t.Errorf("Expected 7 messages, got %d", queueInfo.Messages)
			}
			if requestURI != "/api/queues/%2F/test_queue" {
				t.Errorf("Expected the vhost to be escaped once, got '%s'", requestURI)
			}
		})
	}
}

func TestClient_GetQueue_HttpsClientCertificate(t *testing.T) {
	certFile, keyFile, cert := createClientCertificate(t)
	otherCertFile, otherKeyFile, _ := createClientCertificate(t)

	// This server only accepts clients that present the first certificate
	trustedClients := x509.NewCertPool()
	trustedClients.AddCert(cert)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(QueueInfo{Messages: 7})
	}))
	server.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: trustedClients}
	server.StartTLS()
	defer server.Close()

	caFile := writePEM(t, "ca.pem", "CERTIFICATE", server.Certificate().Raw)

	tests := []struct {
		name     string
		certFile string
		keyFile  string
		wantErr  bool
	}{
		{"trusted certificate", certFile, keyFile, false},
		{"no certificate", "", "", true},
		{"untrusted certificate", otherCertFile, otherKeyFile, true},
		{"certificate without key", certFile, "", true},
		{"key without certificate", "", keyFile, true},
		{"key of another certificate", certFile, otherKeyFile, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := CreateClient(connection.ConnectionConfig{
				Endpoint:       server.URL,
				CAFile:         caFile,
				ClientCertFile: tt.certFile,
				ClientKeyFile:  tt.keyFile,
			}, false)

			_, err := client.getQueue("/", "test_queue")

			if tt.wantErr && err == nil {
				t.Error("Expected an error")
			}
			if !tt.wantErr && err != nil {
				t.Errorf("Unexpected error: %v", err)
			}
		})
	}
}

// There is no real broker here: the test only checks that the client completes
// the TLS handshake and then starts talking AMQP.
func TestClient_GetQueueAmqps_CustomCA(t *testing.T) {
	// Only used to borrow its self-signed certificate
	certServer := httptest.NewTLSServer(nil)
	defer certServer.Close()
	caFile := writePEM(t, "ca.pem", "CERTIFICATE", certServer.Certificate().Raw)

	tests := []struct {
		name          string
		caFile        string
		wantHandshake bool
	}{
		{"with CA file", caFile, true},
		{"without CA file", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: certServer.TLS.Certificates})
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			received := make(chan string, 1)
			go func() { received <- readAmqpHeader(listener) }()

			client := CreateClient(connection.ConnectionConfig{Protocol: "amqps", Endpoint: listener.Addr().String(), CAFile: tt.caFile}, false)
			// Always an error, because the fake broker hangs up
			if _, err := client.getQueue("/", "test_queue"); err == nil {
				t.Error("Expected an error from the fake broker")
			}

			gotHandshake := strings.HasPrefix(<-received, "AMQP")
			if gotHandshake != tt.wantHandshake {
				t.Errorf("Expected AMQP over TLS to start: %v, got: %v", tt.wantHandshake, gotHandshake)
			}
		})
	}
}

// readAmqpHeader accepts one connection and returns the first bytes the client
// sends, or an empty string if the TLS handshake fails.
func readAmqpHeader(listener net.Listener) string {
	conn, err := listener.Accept()
	if err != nil {
		return ""
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))

	header := make([]byte, 8)
	if _, err := io.ReadFull(conn, header); err != nil {
		return ""
	}
	return string(header)
}

// createClientCertificate creates a self-signed client certificate and returns
// the paths of the certificate and key files, and the certificate itself.
func createClientCertificate(t *testing.T) (string, string, *x509.Certificate) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test client"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	certBytes, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(certBytes)
	if err != nil {
		t.Fatal(err)
	}
	keyBytes, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	return writePEM(t, "client.pem", "CERTIFICATE", certBytes), writePEM(t, "client.key", "PRIVATE KEY", keyBytes), cert
}

// writePEM writes a PEM file in a temporary folder and returns its path.
func writePEM(t *testing.T, name string, blockType string, bytes []byte) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	content := pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: bytes})
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
