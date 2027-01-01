package alerts

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"regexp"
	"time"
)

// The messages are those of docs/ALERT_RELAY.md of USP Mini, so every panel
// with the setting "Own alert server" understands them. Numbers are big-endian.
//
// Request of a panel: "USPH", version, length of the district, region (2
// bytes), district in UTF-8.
// Frame of the server: "USPA", version, level, 2 zero bytes, time in
// milliseconds since 1970 (8 bytes), signature (16 bytes).
const (
	messageVersion = 1
	headSize       = 8
	bodySize       = 16 // of a frame without its signature
	signatureSize  = 16
	maxDistrict    = 47
)

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9]{32}$`)

var errRequest = errors.New("this is not a request of a panel")

// NewKey makes a random key in the form that a panel accepts.
func NewKey() string { return (rand.Text() + rand.Text())[:32] }

// IsKey says whether a panel would accept the key.
func IsKey(key string) bool { return keyPattern.MatchString(key) }

// request is what a panel asks for. An empty district: the whole region.
type request struct {
	raw      []byte // as it came; the signature covers it
	region   int
	district string
}

// readRequest reads the request of a panel.
func readRequest(from io.Reader) (request, error) {
	head := make([]byte, headSize, headSize+maxDistrict)
	if _, err := io.ReadFull(from, head); err != nil {
		return request{}, err
	}
	size := int(head[5])
	if !bytes.Equal(head[:4], []byte("USPH")) || head[4] != messageVersion || size > maxDistrict {
		return request{}, errRequest
	}
	raw := head[:headSize+size]
	if _, err := io.ReadFull(from, raw[headSize:]); err != nil {
		return request{}, err
	}
	region := int(binary.BigEndian.Uint16(raw[6:]))
	return request{raw, region, districtKey(string(raw[headSize:]))}, nil
}

// frame makes one signed message. The signature covers the request too, so a
// message for one place does not pass as a message for another one.
func frame(key string, request []byte, level Level, now time.Time) []byte {
	made := append(make([]byte, 0, bodySize+signatureSize), "USPA"...)
	made = append(made, messageVersion, byte(level), 0, 0)
	made = binary.BigEndian.AppendUint64(made, uint64(now.UnixMilli()))
	code := hmac.New(sha256.New, []byte(key))
	code.Write(request)
	code.Write(made)
	return append(made, code.Sum(nil)[:signatureSize]...)
}
