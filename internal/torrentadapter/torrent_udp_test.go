package torrentadapter

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zeebo/bencode"
)

// A real UDP tracker response tests the BEP 15 peer-discovery path used by
// public v1 torrents. The peer and payload remain entirely on loopback.
func TestMagnetDownloadsThroughUDPTracker(t *testing.T) {
	meta, middle, _ := localSelectionSeeder(t)
	preview, err := PreviewBytes(meta)
	if err != nil {
		t.Fatal(err)
	}
	seedPort := seederPortFromHTTPTracker(t, meta)
	trackerURL, announces := localUDPTracker(t, mustHash(t, preview.InfoHash), seedPort)

	magnet := "magnet:?xt=urn:btih:" + preview.InfoHash + "&tr=" + url.QueryEscape(trackerURL)
	output, state := t.TempDir(), t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	files, err := Run(ctx, Config{
		ID: "udp-job", Source: magnet, Dir: output, StateDir: state, DisableDHT: true,
	})
	if err != nil {
		t.Fatalf("UDP tracker magnet download: %v", err)
	}
	if announces.Load() == 0 {
		t.Fatal("Dexo never announced to the UDP tracker")
	}
	if len(files) != 3 {
		t.Fatalf("completed paths = %v, want three torrent files", files)
	}
	got, err := os.ReadFile(filepath.Join(output, "udp-job", "bundle", "middle.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, middle) {
		t.Fatal("downloaded bytes differ from the seeder's verified torrent payload")
	}
	for _, marker := range []string{ownerStatePath(state, "udp-job"), ownerOutputPath(filepath.Join(output, "udp-job"), "udp-job")} {
		if _, err := os.Lstat(marker); !os.IsNotExist(err) {
			t.Fatalf("completed full torrent kept ownership marker %s: %v", marker, err)
		}
	}
}

func seederPortFromHTTPTracker(t *testing.T, meta []byte) uint16 {
	t.Helper()
	var envelope struct {
		Announce string `bencode:"announce"`
	}
	if err := bencode.DecodeBytes(meta, &envelope); err != nil {
		t.Fatal(err)
	}
	response, err := (&http.Client{Timeout: 2 * time.Second}).Get(envelope.Announce)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1024))
	if err != nil {
		t.Fatal(err)
	}
	var peers struct {
		Peers string `bencode:"peers"`
	}
	if err := bencode.DecodeBytes(body, &peers); err != nil {
		t.Fatal(err)
	}
	if len(peers.Peers) != 6 {
		t.Fatalf("seeder tracker peers = %d bytes, want one compact IPv4 peer", len(peers.Peers))
	}
	return binary.BigEndian.Uint16([]byte(peers.Peers)[4:6])
}

func localUDPTracker(t *testing.T, wantHash []byte, seedPort uint16) (string, *atomic.Int32) {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	var announces atomic.Int32
	const connectionID = uint64(0x1234567890abcdef)
	go func() {
		buffer := make([]byte, 512)
		for {
			n, peer, err := conn.ReadFromUDP(buffer)
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if err != nil || n < 16 {
				continue
			}
			action := binary.BigEndian.Uint32(buffer[8:12])
			transaction := binary.BigEndian.Uint32(buffer[12:16])
			switch action {
			case 0: // BEP 15 connect
				if binary.BigEndian.Uint64(buffer[:8]) != 0x41727101980 {
					continue
				}
				reply := make([]byte, 16)
				binary.BigEndian.PutUint32(reply[4:8], transaction)
				binary.BigEndian.PutUint64(reply[8:16], connectionID)
				_, _ = conn.WriteToUDP(reply, peer)
			case 1: // BEP 15 IPv4 announce and compact peer response
				if n < 98 || binary.BigEndian.Uint64(buffer[:8]) != connectionID || string(buffer[16:36]) != string(wantHash) {
					continue
				}
				announces.Add(1)
				reply := make([]byte, 26)
				binary.BigEndian.PutUint32(reply[0:4], 1)
				binary.BigEndian.PutUint32(reply[4:8], transaction)
				binary.BigEndian.PutUint32(reply[8:12], 1) // one-second reannounce interval
				binary.BigEndian.PutUint32(reply[16:20], 1)
				copy(reply[20:24], []byte{127, 0, 0, 1})
				binary.BigEndian.PutUint16(reply[24:26], seedPort)
				_, _ = conn.WriteToUDP(reply, peer)
			}
		}
	}()
	return fmt.Sprintf("udp://127.0.0.1:%d/announce", conn.LocalAddr().(*net.UDPAddr).Port), &announces
}
