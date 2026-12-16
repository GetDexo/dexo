package manager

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
	"strings"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/ftp"
	"github.com/GetDexo/dexo/internal/secretref"
)

// This joins the manager's persisted vault reference with a real protected
// control and data connection. Package ftp separately tests partial resume,
// certificate rejection, and TLS downgrade behavior.
func TestFTPSCredentialRecoveryCompletesLiveTLSDownload(t *testing.T) {
	for _, scheme := range []string{"ftps", "ftpes"} {
		t.Run(scheme, func(t *testing.T) {
			want := bytes.Repeat([]byte("dexo-secure-file"), 1024)
			serverURL, roots, served := startManagerFTPSFixture(t, scheme, want)
			vault := &memoryVault{values: map[secretref.Ref][]byte{}}
			store := secretref.NewStore(vault)
			encoded, err := EncodeBasicCredential("alice", "private-password")
			if err != nil {
				t.Fatal(err)
			}
			ref, err := store.Put(context.Background(), encoded)
			clear(encoded)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			state := filepath.Join(dir, "state")
			output := filepath.Join(dir, "download.bin")
			initial, err := Open(state)
			if err != nil {
				t.Fatal(err)
			}
			initial.secrets = store
			job, err := initial.addFTPWithAuthAt(serverURL, output, "", nil, string(ref))
			if err != nil {
				t.Fatal(err)
			}
			vault.mu.Lock()
			vault.unavailable = true
			vault.mu.Unlock()

			locked, err := Open(state)
			if err != nil {
				t.Fatal(err)
			}
			locked.secrets = store
			lockedCtx, stopLocked := context.WithCancel(context.Background())
			lockedDone := make(chan struct{})
			go func() { locked.Run(lockedCtx); close(lockedDone) }()
			waitForState(t, locked, job.ID, Failed)
			failed, err := locked.Get(job.ID)
			if err != nil || failed.Error != "credential unavailable in native vault" {
				t.Fatalf("locked job: %+v, %v", failed, err)
			}
			stopLocked()
			<-lockedDone
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Fatalf("locked job published output: %v", err)
			}

			vault.mu.Lock()
			vault.unavailable = false
			vault.mu.Unlock()
			recovered, err := Open(state)
			if err != nil {
				t.Fatal(err)
			}
			recovered.secrets = store
			recovered.ftpRun = func(ctx context.Context, cfg ftp.Config) error {
				cfg.TLSConfig = &tls.Config{RootCAs: roots}
				return ftp.Download(ctx, cfg)
			}
			if _, err := recovered.Action(job.ID, "resume"); err != nil {
				t.Fatal(err)
			}
			recoveredCtx, stopRecovered := context.WithCancel(context.Background())
			recoveredDone := make(chan struct{})
			go func() { recovered.Run(recoveredCtx); close(recoveredDone) }()
			waitForState(t, recovered, job.ID, Completed)
			stopRecovered()
			<-recoveredDone
			select {
			case err := <-served:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("TLS fixture did not finish")
			}
			got, err := os.ReadFile(output)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("downloaded bytes differ: %v", err)
			}
			persisted, err := os.ReadFile(filepath.Join(state, "jobs.json"))
			if err != nil || !bytes.Contains(persisted, []byte(ref)) || bytes.Contains(persisted, []byte("private-password")) {
				t.Fatalf("persistent credential boundary failed: %v", err)
			}
		})
	}
}

func startManagerFTPSFixture(t *testing.T, scheme string, payload []byte) (string, *x509.CertPool, <-chan error) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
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
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	serverTLS := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	var listener net.Listener
	if scheme == "ftpes" {
		listener, err = net.Listen("tcp", "127.0.0.1:0")
	} else {
		listener, err = tls.Listen("tcp", "127.0.0.1:0", serverTLS)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	served := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			served <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		if scheme == "ftpes" {
			if _, err := fmt.Fprint(conn, "220 ready\r\n"); err != nil {
				served <- err
				return
			}
			line, err := bufio.NewReader(conn).ReadString('\n')
			if err != nil || line != "AUTH TLS\r\n" {
				served <- fmt.Errorf("expected AUTH TLS before credentials, got %q: %v", line, err)
				return
			}
			if _, err := fmt.Fprint(conn, "234 upgrading\r\n"); err != nil {
				served <- err
				return
			}
			conn = tls.Server(conn, serverTLS)
		}
		if err := conn.(*tls.Conn).Handshake(); err != nil {
			served <- err
			return
		}
		if scheme == "ftps" {
			if _, err := fmt.Fprint(conn, "220 ready\r\n"); err != nil {
				served <- err
				return
			}
		}
		reader := bufio.NewReader(conn)
		var dataListener net.Listener
		defer func() {
			if dataListener != nil {
				dataListener.Close()
			}
		}()
		commands := []string{"USER alice", "PASS private-password", "PBSZ 0", "PROT P", "TYPE I", "SIZE /file.bin", "MDTM /file.bin", "EPSV", "RETR /file.bin"}
		replies := []string{"331 password\r\n", "230 logged in\r\n", "200 ok\r\n", "200 ok\r\n", "200 binary\r\n", fmt.Sprintf("213 %d\r\n", len(payload)), "213 20261216010101\r\n"}
		for index, want := range commands {
			line, err := reader.ReadString('\n')
			if err != nil || strings.TrimSpace(line) != want {
				served <- fmt.Errorf("command %d: got %q, want %q: %v", index, line, want, err)
				return
			}
			switch want {
			case "EPSV":
				dataListener, err = tls.Listen("tcp", "127.0.0.1:0", serverTLS)
				if err != nil {
					served <- err
					return
				}
				_, err = fmt.Fprintf(conn, "229 Entering Extended Passive Mode (|||%d|)\r\n", dataListener.Addr().(*net.TCPAddr).Port)
			case "RETR /file.bin":
				if _, err = fmt.Fprint(conn, "150 opening\r\n"); err == nil {
					var dataConn net.Conn
					dataConn, err = dataListener.Accept()
					if err == nil {
						_ = dataConn.SetDeadline(time.Now().Add(5 * time.Second))
						err = dataConn.(*tls.Conn).Handshake()
						if err == nil {
							_, err = dataConn.Write(payload)
						}
						dataConn.Close()
					}
				}
				if err == nil {
					_, err = fmt.Fprint(conn, "226 done\r\n")
				}
			default:
				_, err = fmt.Fprint(conn, replies[index])
			}
			if err != nil {
				served <- err
				return
			}
		}
		served <- nil
	}()
	return fmt.Sprintf("%s://localhost:%d/file.bin", scheme, listener.Addr().(*net.TCPAddr).Port), roots, served
}
