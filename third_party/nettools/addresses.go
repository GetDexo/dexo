// SPDX-License-Identifier: Apache-2.0

package nettools

import (
	"encoding/binary"
	"net"
	"strconv"
)

// DottedPortToBinary encodes an IPv4 address and port as a six-byte compact
// peer address. Invalid or non-IPv4 addresses produce an empty string.
func DottedPortToBinary(address string) string {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return ""
	}
	ip := net.ParseIP(host).To4()
	port, err := strconv.ParseUint(portText, 10, 16)
	if ip == nil || err != nil || port == 0 {
		return ""
	}
	var compact [6]byte
	copy(compact[:4], ip)
	binary.BigEndian.PutUint16(compact[4:], uint16(port))
	return string(compact[:])
}

// BinaryToDottedPort decodes a six-byte compact IPv4 peer address.
// Malformed input produces an empty string.
func BinaryToDottedPort(compact string) string {
	if len(compact) != 6 {
		return ""
	}
	port := binary.BigEndian.Uint16([]byte(compact[4:]))
	if port == 0 {
		return ""
	}
	return net.JoinHostPort(net.IP([]byte(compact[:4])).String(), strconv.Itoa(int(port)))
}
