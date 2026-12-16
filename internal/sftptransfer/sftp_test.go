package sftptransfer

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

type fixture struct {
	address    string
	hostSigner ssh.Signer
	agentPath  string
	close      func()
}

func startFixture(t *testing.T) fixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("test fixture requires a Unix SSH agent socket")
	}
	_, userKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	userSigner, err := ssh.NewSignerFromKey(userKey)
	if err != nil {
		t.Fatal(err)
	}
	_, hostKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	serverConfig := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if bytes.Equal(key.Marshal(), userSigner.PublicKey().Marshal()) {
			return nil, nil
		}
		return nil, errors.New("unknown client key")
	}}
	serverConfig.AddHostKey(hostSigner)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	agentDir, err := os.MkdirTemp("/tmp", "dexo-agent-")
	if err != nil {
		t.Fatal(err)
	}
	agentPath := filepath.Join(agentDir, "sock")
	agentListener, err := net.Listen("unix", agentPath)
	if err != nil {
		listener.Close()
		t.Fatal(err)
	}
	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: userKey}); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	workers.Add(2)
	go func() {
		defer workers.Done()
		for {
			conn, err := agentListener.Accept()
			if err != nil {
				return
			}
			workers.Add(1)
			go func() { defer workers.Done(); defer conn.Close(); _ = agent.ServeAgent(keyring, conn) }()
		}
	}()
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
				_, channels, requests, err := ssh.NewServerConn(conn, serverConfig)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(requests)
				for ch := range channels {
					if ch.ChannelType() != "session" {
						ch.Reject(ssh.UnknownChannelType, "session required")
						continue
					}
					channel, reqs, err := ch.Accept()
					if err != nil {
						return
					}
					for request := range reqs {
						ok := request.Type == "subsystem" && len(request.Payload) >= 4 && string(request.Payload[4:]) == "sftp"
						request.Reply(ok, nil)
						if ok {
							server, err := sftp.NewServer(channel)
							if err == nil {
								_ = server.Serve()
								server.Close()
							}
							return
						}
					}
				}
			}()
		}
	}()
	return fixture{address: listener.Addr().String(), hostSigner: hostSigner, agentPath: agentPath, close: func() {
		listener.Close()
		agentListener.Close()
		workers.Wait()
		os.RemoveAll(agentDir)
	}}
}

func knownHostsFile(t *testing.T, address string, signer ssh.Signer) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "known_hosts")
	line := knownhosts.Line([]string{knownhosts.Normalize(address)}, signer.PublicKey()) + "\n"
	if err := os.WriteFile(path, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAgentAndKnownHostsDownload(t *testing.T) {
	f := startFixture(t)
	defer f.close()
	t.Setenv("SSH_AUTH_SOCK", f.agentPath)
	want := bytes.Repeat([]byte("dexo"), 16000)
	remote := filepath.Join(t.TempDir(), "remote.bin")
	if err := os.WriteFile(remote, want, 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfg := Config{URL: "sftp://test@" + f.address + remote, Output: filepath.Join(dir, "out.bin"), ResumePath: filepath.Join(dir, ".part"), KnownHosts: knownHostsFile(t, f.address, f.hostSigner)}
	if err := Download(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(cfg.Output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("download mismatch: %v", err)
	}
	_, wrongKey, _ := ed25519.GenerateKey(rand.Reader)
	wrongSigner, _ := ssh.NewSignerFromKey(wrongKey)
	cfg.Output = filepath.Join(dir, "wrong.bin")
	cfg.ResumePath = filepath.Join(dir, ".wrong.part")
	cfg.KnownHosts = knownHostsFile(t, f.address, wrongSigner)
	if err := Download(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "host key") {
		t.Fatalf("expected host key rejection, got %v", err)
	}
	if _, err := os.Stat(cfg.Output); !os.IsNotExist(err) {
		t.Fatalf("untrusted host published output: %v", err)
	}
}

func TestCanceledTransferResumes(t *testing.T) {
	f := startFixture(t)
	defer f.close()
	t.Setenv("SSH_AUTH_SOCK", f.agentPath)
	want := bytes.Repeat([]byte("x"), 2<<20)
	remote := filepath.Join(t.TempDir(), "large.bin")
	if err := os.WriteFile(remote, want, 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfg := Config{URL: "sftp://test@" + f.address + remote, Output: filepath.Join(dir, "out.bin"), ResumePath: filepath.Join(dir, ".part"), KnownHosts: knownHostsFile(t, f.address, f.hostSigner)}
	ctx, cancel := context.WithCancel(context.Background())
	cfg.OnProgress = func(done, _ int64) {
		if done >= 64<<10 {
			cancel()
		}
	}
	if err := Download(ctx, cfg); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	info, err := os.Stat(cfg.ResumePath)
	if err != nil || info.Size() == 0 || info.Size() >= int64(len(want)) {
		t.Fatalf("expected retained partial: %v, %v", info, err)
	}
	firstProgress := int64(-1)
	cfg.OnProgress = func(done, _ int64) {
		if firstProgress < 0 {
			firstProgress = done
		}
	}
	if err := Download(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if firstProgress != info.Size() {
		t.Fatalf("resumed at %d, want %d", firstProgress, info.Size())
	}
	got, err := os.ReadFile(cfg.Output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("resumed file mismatch: %v", err)
	}
}

func TestRejectsPasswords(t *testing.T) {
	for _, raw := range []string{"sftp://user:secret@example.com/file", "sftp://user:@example.com/file", "sftp://example.com/file", "sftp://user@example.com/file%0aQUIT", "ftp://user@example.com/file"} {
		if _, err := ValidateURL(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	if _, err := ValidateURL(fmt.Sprintf("sftp://user@localhost:%d/file", 65536)); err == nil {
		t.Fatal("accepted invalid port")
	}
}

func TestCorruptedPartialRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".part")
	want := metadata{URL: "sftp://user@example.com/file", Size: 6, Modified: 1797403430}
	file, _, err := openPartial(path, want)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if err := savePartial(file, path+".json", want); err != nil {
		t.Fatal(err)
	}
	file.Close()
	if err := os.WriteFile(path, []byte("xyz"), 0600); err != nil {
		t.Fatal(err)
	}
	file, offset, err := openPartial(path, want)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if offset != 0 {
		t.Fatalf("corrupted partial resumed at %d", offset)
	}
	if info, err := file.Stat(); err != nil || info.Size() != 0 {
		t.Fatalf("partial not truncated: %v, %v", info, err)
	}
}
