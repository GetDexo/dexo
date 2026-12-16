package ftp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type testServer struct {
	listener net.Listener
	data     []byte
	epsv     bool
	slow     bool
	rest     chan int64
	workers  sync.WaitGroup
}

func startServer(t *testing.T, data []byte, epsv, slow bool) *testServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &testServer{listener: listener, data: data, epsv: epsv, slow: slow, rest: make(chan int64, 10)}
	s.workers.Add(1)
	go func() {
		defer s.workers.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			s.workers.Add(1)
			go func() { defer s.workers.Done(); s.serve(conn) }()
		}
	}()
	t.Cleanup(func() { listener.Close(); s.workers.Wait() })
	return s
}

func (s *testServer) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	fmt.Fprint(conn, "220 test FTP ready\r\n")
	var dataListener net.Listener
	defer func() {
		if dataListener != nil {
			dataListener.Close()
		}
	}()
	var offset int64
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		command, arg, _ := strings.Cut(line, " ")
		switch command {
		case "USER":
			if arg != "anonymous" {
				fmt.Fprint(conn, "530 anonymous only\r\n")
				return
			}
			fmt.Fprint(conn, "331 password needed\r\n")
		case "PASS":
			fmt.Fprint(conn, "230 logged in\r\n")
		case "TYPE":
			fmt.Fprint(conn, "200 binary\r\n")
		case "SIZE":
			fmt.Fprintf(conn, "213 %d\r\n", len(s.data))
		case "MDTM":
			fmt.Fprint(conn, "213 20261216010101\r\n")
		case "EPSV", "PASV":
			if command == "EPSV" && !s.epsv {
				fmt.Fprint(conn, "502 EPSV unavailable\r\n")
				continue
			}
			if dataListener != nil {
				dataListener.Close()
			}
			dataListener, err = net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				return
			}
			port := dataListener.Addr().(*net.TCPAddr).Port
			if command == "EPSV" {
				fmt.Fprintf(conn, "229 Entering Extended Passive Mode (|||%d|)\r\n", port)
			} else {
				// Deliberately advertise another IP. The client must use the control peer.
				fmt.Fprintf(conn, "227 Entering Passive Mode (127,0,0,2,%d,%d)\r\n", port/256, port%256)
			}
		case "REST":
			offset, err = strconv.ParseInt(arg, 10, 64)
			if err != nil {
				fmt.Fprint(conn, "501 invalid offset\r\n")
				continue
			}
			s.rest <- offset
			fmt.Fprint(conn, "350 restart accepted\r\n")
		case "RETR":
			if dataListener == nil || arg != "/file.bin" {
				fmt.Fprint(conn, "550 no file\r\n")
				continue
			}
			fmt.Fprint(conn, "150 opening data\r\n")
			dataConn, err := dataListener.Accept()
			if err != nil {
				return
			}
			for pos := int(offset); pos < len(s.data); {
				end := min(pos+8192, len(s.data))
				n, err := dataConn.Write(s.data[pos:end])
				pos += n
				if err != nil {
					break
				}
				if s.slow {
					time.Sleep(2 * time.Millisecond)
				}
			}
			dataConn.Close()
			dataListener.Close()
			dataListener = nil
			offset = 0
			fmt.Fprint(conn, "226 done\r\n")
		case "QUIT":
			fmt.Fprint(conn, "221 bye\r\n")
			return
		default:
			fmt.Fprint(conn, "502 unsupported\r\n")
		}
	}
}

func TestDownloadEPSVAndPASVFallback(t *testing.T) {
	for _, epsv := range []bool{true, false} {
		t.Run(fmt.Sprint("epsv=", epsv), func(t *testing.T) {
			want := bytes.Repeat([]byte("dexo"), 20000)
			s := startServer(t, want, epsv, false)
			dir := t.TempDir()
			output := filepath.Join(dir, "file.bin")
			cfg := Config{URL: "ftp://" + s.listener.Addr().String() + "/file.bin", Output: output, ResumePath: filepath.Join(dir, ".partial")}
			if err := Download(context.Background(), cfg); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(output)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("download mismatch: %v", err)
			}
			if _, err := os.Stat(cfg.ResumePath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("partial left after success: %v", err)
			}
		})
	}
}

func TestCanceledDownloadResumes(t *testing.T) {
	want := bytes.Repeat([]byte("x"), 2<<20)
	s := startServer(t, want, true, true)
	dir := t.TempDir()
	cfg := Config{URL: "ftp://" + s.listener.Addr().String() + "/file.bin", Output: filepath.Join(dir, "file.bin"), ResumePath: filepath.Join(dir, ".partial")}
	ctx, cancel := context.WithCancel(context.Background())
	cfg.OnProgress = func(done, total int64) {
		if done >= 64<<10 {
			cancel()
		}
	}
	if err := Download(ctx, cfg); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	info, err := os.Stat(cfg.ResumePath)
	if err != nil || info.Size() == 0 || info.Size() >= int64(len(want)) {
		t.Fatalf("expected partial data, got %v, %v", info, err)
	}
	cfg.OnProgress = nil
	if err := Download(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	select {
	case offset := <-s.rest:
		if offset != info.Size() {
			t.Fatalf("REST offset %d, want %d", offset, info.Size())
		}
	default:
		t.Fatal("server did not receive REST")
	}
	got, err := os.ReadFile(cfg.Output)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("resumed download mismatch: %v", err)
	}
}

func TestRejectsCredentialsAndCommandInjection(t *testing.T) {
	for _, raw := range []string{"ftp://user:secret@example.com/file", "ftp://example.com/file%0d%0aQUIT", "ftp://example.com/", "ftps://user:secret@example.com/file", "ftpes://user:secret@example.com/file"} {
		if _, err := ValidateURL(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestCorruptedPartialRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".partial")
	want := metadata{URL: "ftp://example.com/file.bin", Size: 6, MDTM: "20261216010101"}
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
		t.Fatalf("corrupted partial was not truncated: %v, %v", info, err)
	}
}
