package ftp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func ftpsTestCertificate(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	privateDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.X509KeyPair(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: privateDER}))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(mustParseCertificate(t, der))
	return cert, pool
}

func mustParseCertificate(t *testing.T, der []byte) *x509.Certificate {
	t.Helper()
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func TestFTPSPrivateDataAndResume(t *testing.T) {
	for _, scheme := range []string{"ftps", "ftpes"} {
		t.Run(scheme, func(t *testing.T) { testFTPSPrivateDataAndResume(t, scheme) })
	}
}

func testFTPSPrivateDataAndResume(t *testing.T, scheme string) {
	cert, roots := ftpsTestCertificate(t)
	serverTLS := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	var listener net.Listener
	var err error
	if scheme == "ftpes" {
		listener, err = net.Listen("tcp", "127.0.0.1:0")
	} else {
		listener, err = tls.Listen("tcp", "127.0.0.1:0", serverTLS)
	}
	if err != nil {
		t.Fatal(err)
	}
	want := bytes.Repeat([]byte("dexo-ftps"), 30000)
	var workers sync.WaitGroup
	var mu sync.Mutex
	var rests []int64
	var protectedData bool
	workers.Add(1)
	go func() {
		defer workers.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer conn.Close()
				if scheme == "ftpes" {
					fmt.Fprint(conn, "220 ready\r\n")
					line, err := bufio.NewReader(conn).ReadString('\n')
					if err != nil || line != "AUTH TLS\r\n" {
						return
					}
					fmt.Fprint(conn, "234 upgrading\r\n")
					conn = tls.Server(conn, serverTLS)
				}
				if err := conn.(*tls.Conn).Handshake(); err != nil {
					return
				}
				if scheme == "ftps" {
					fmt.Fprint(conn, "220 ready\r\n")
				}
				reader := bufio.NewReader(conn)
				var dataListener net.Listener
				defer func() {
					if dataListener != nil {
						dataListener.Close()
					}
				}()
				var offset int64
				var protected bool
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					command, arg, _ := strings.Cut(strings.TrimSpace(line), " ")
					switch command {
					case "USER":
						if arg != "alice" {
							fmt.Fprint(conn, "530 denied\r\n")
							return
						}
						fmt.Fprint(conn, "331 password\r\n")
					case "PASS":
						if arg != "secret" {
							fmt.Fprint(conn, "530 denied\r\n")
							return
						}
						fmt.Fprint(conn, "230 logged in\r\n")
					case "PBSZ":
						if arg != "0" {
							return
						}
						fmt.Fprint(conn, "200 ok\r\n")
					case "PROT":
						if arg != "P" {
							return
						}
						protected = true
						fmt.Fprint(conn, "200 ok\r\n")
					case "TYPE":
						fmt.Fprint(conn, "200 binary\r\n")
					case "SIZE":
						fmt.Fprintf(conn, "213 %d\r\n", len(want))
					case "MDTM":
						fmt.Fprint(conn, "213 20261216010101\r\n")
					case "EPSV":
						dataListener, err = tls.Listen("tcp", "127.0.0.1:0", serverTLS)
						if err != nil {
							return
						}
						fmt.Fprintf(conn, "229 Entering Extended Passive Mode (|||%d|)\r\n", dataListener.Addr().(*net.TCPAddr).Port)
					case "REST":
						offset, err = strconv.ParseInt(arg, 10, 64)
						if err != nil {
							return
						}
						mu.Lock()
						rests = append(rests, offset)
						mu.Unlock()
						fmt.Fprint(conn, "350 resume\r\n")
					case "RETR":
						if !protected || arg != "/file.bin" {
							fmt.Fprint(conn, "534 private data required\r\n")
							return
						}
						fmt.Fprint(conn, "150 opening\r\n")
						dataConn, err := dataListener.Accept()
						if err != nil {
							return
						}
						if err := dataConn.(*tls.Conn).Handshake(); err != nil {
							dataConn.Close()
							return
						}
						mu.Lock()
						protectedData = true
						mu.Unlock()
						for pos := int(offset); pos < len(want); {
							end := min(pos+8192, len(want))
							n, err := dataConn.Write(want[pos:end])
							pos += n
							if err != nil {
								break
							}
							time.Sleep(time.Millisecond)
						}
						dataConn.Close()
						dataListener.Close()
						dataListener = nil
						fmt.Fprint(conn, "226 done\r\n")
					default:
						fmt.Fprint(conn, "502 unsupported\r\n")
					}
				}
			}()
		}
	}()
	defer func() { listener.Close(); workers.Wait() }()
	dir := t.TempDir()
	cfg := Config{URL: fmt.Sprintf("%s://localhost:%d/file.bin", scheme, listener.Addr().(*net.TCPAddr).Port), Output: filepath.Join(dir, "file.bin"), ResumePath: filepath.Join(dir, ".partial"), Username: "alice", Password: "secret", TLSConfig: &tls.Config{RootCAs: roots}}
	ctx, cancel := context.WithCancel(context.Background())
	cfg.OnProgress = func(done, total int64) {
		if done >= 64<<10 {
			cancel()
		}
	}
	if err := Download(ctx, cfg); err != context.Canceled {
		t.Fatalf("cancellation: %v", err)
	}
	info, err := os.Stat(cfg.ResumePath)
	if err != nil || info.Size() == 0 {
		t.Fatalf("partial: %v %v", info, err)
	}
	cfg.OnProgress = nil
	if err := Download(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(cfg.Output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("download: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !protectedData || len(rests) != 1 || rests[0] != info.Size() {
		t.Fatalf("TLS data or resume missing: protected=%v REST=%v", protectedData, rests)
	}
}

func TestFTPSRejectsPlaintextCredentialAndDisabledVerification(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{URL: "ftp://localhost/file.bin", Output: filepath.Join(dir, "file.bin"), ResumePath: filepath.Join(dir, ".partial"), Username: "alice", Password: "secret"}
	if err := Download(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "ftps://") {
		t.Fatalf("plaintext credentials: %v", err)
	}
	cfg.URL = "ftps://localhost/file.bin"
	cfg.TLSConfig = &tls.Config{InsecureSkipVerify: true}
	if err := Download(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "verification") {
		t.Fatalf("disabled verification: %v", err)
	}
}

func TestFTPSUntrustedCertificateStopsBeforeLogin(t *testing.T) {
	cert, _ := ftpsTestCertificate(t)
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	commands := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.(*tls.Conn).Handshake()
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		line, _ := bufio.NewReader(conn).ReadString('\n')
		commands <- line
	}()
	dir := t.TempDir()
	cfg := Config{URL: fmt.Sprintf("ftps://localhost:%d/file.bin", listener.Addr().(*net.TCPAddr).Port), Output: filepath.Join(dir, "file.bin"), ResumePath: filepath.Join(dir, ".partial"), Username: "alice", Password: "secret"}
	if err := Download(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "TLS handshake") {
		t.Fatalf("untrusted certificate: %v", err)
	}
	select {
	case command := <-commands:
		if command != "" {
			t.Fatalf("sent command before trusted TLS: %q", command)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not finish")
	}
}

func TestFTPESRefusesDowngradeBeforeLogin(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	commands := make(chan []string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		fmt.Fprint(conn, "220 ready\r\n")
		reader := bufio.NewReader(conn)
		first, _ := reader.ReadString('\n')
		fmt.Fprint(conn, "534 TLS unavailable\r\n")
		_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		second, _ := reader.ReadString('\n')
		commands <- []string{first, second}
	}()
	dir := t.TempDir()
	cfg := Config{URL: fmt.Sprintf("ftpes://localhost:%d/file.bin", listener.Addr().(*net.TCPAddr).Port), Output: filepath.Join(dir, "file.bin"), ResumePath: filepath.Join(dir, ".partial"), Username: "alice", Password: "secret"}
	if err := Download(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "AUTH TLS upgrade") {
		t.Fatalf("downgrade: %v", err)
	}
	select {
	case lines := <-commands:
		if lines[0] != "AUTH TLS\r\n" || lines[1] != "" {
			t.Fatalf("commands before TLS: %q", lines)
		}
	case <-time.After(time.Second):
		t.Fatal("server did not finish")
	}
}

func TestFTPESRejectsClearDataFallback(t *testing.T) {
	cert, roots := ftpsTestCertificate(t)
	serverTLS := &tls.Config{Certificates: []tls.Certificate{cert}}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	commands := make(chan []string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		fmt.Fprint(conn, "220 ready\r\n")
		reader := bufio.NewReader(conn)
		first, _ := reader.ReadString('\n')
		if first != "AUTH TLS\r\n" {
			commands <- []string{first}
			return
		}
		fmt.Fprint(conn, "234 upgrading\r\n")
		secure := tls.Server(conn, serverTLS)
		if secure.Handshake() != nil {
			commands <- []string{first}
			return
		}
		reader = bufio.NewReader(secure)
		seen := []string{strings.TrimSpace(first)}
		for _, reply := range []string{"331 password\r\n", "230 logged in\r\n", "200 ok\r\n", "534 private data unavailable\r\n"} {
			line, err := reader.ReadString('\n')
			if err != nil {
				break
			}
			seen = append(seen, strings.TrimSpace(line))
			fmt.Fprint(secure, reply)
		}
		_ = secure.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		line, _ := reader.ReadString('\n')
		if line != "" {
			seen = append(seen, strings.TrimSpace(line))
		}
		commands <- seen
	}()
	dir := t.TempDir()
	cfg := Config{URL: fmt.Sprintf("ftpes://localhost:%d/file.bin", listener.Addr().(*net.TCPAddr).Port), Output: filepath.Join(dir, "file.bin"), ResumePath: filepath.Join(dir, ".partial"), Username: "alice", Password: "secret", TLSConfig: &tls.Config{RootCAs: roots}}
	if err := Download(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "private data setup") {
		t.Fatalf("clear data fallback: %v", err)
	}
	select {
	case seen := <-commands:
		want := []string{"AUTH TLS", "USER alice", "PASS secret", "PBSZ 0", "PROT P"}
		if fmt.Sprint(seen) != fmt.Sprint(want) {
			t.Fatalf("unexpected commands: %q", seen)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not finish")
	}
	if _, err := os.Stat(cfg.Output); !os.IsNotExist(err) {
		t.Fatalf("published without protected data: %v", err)
	}
}
