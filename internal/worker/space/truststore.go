package space

import (
	"crypto/sha1"
	"encoding/binary"
	"encoding/pem"
	"fmt"
	"time"
)

// trustStorePassword is the password Java's own trust store has; it only
// checks the file's integrity.
const trustStorePassword = "changeit"

// trustStore is the certificates of a PEM bundle as the key store file Java
// reads (JKS): the JVM takes no PEM file for its trust. nil when the bundle
// holds none.
func trustStore(bundle []byte, now time.Time) []byte {
	var entries []byte
	n := uint32(0)
	str := func(b []byte, s string) []byte { return append(binary.BigEndian.AppendUint16(b, uint16(len(s))), s...) }
	for {
		var block *pem.Block
		if block, bundle = pem.Decode(bundle); block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		n++
		entries = binary.BigEndian.AppendUint32(entries, 2) // a trusted certificate
		entries = str(entries, fmt.Sprintf("ca%d", n))
		entries = binary.BigEndian.AppendUint64(entries, uint64(now.UnixMilli()))
		entries = str(entries, "X.509")
		entries = binary.BigEndian.AppendUint32(entries, uint32(len(block.Bytes)))
		entries = append(entries, block.Bytes...)
	}
	if n == 0 {
		return nil
	}
	out := binary.BigEndian.AppendUint32(nil, 0xFEEDFEED)
	out = binary.BigEndian.AppendUint32(out, 2)
	out = binary.BigEndian.AppendUint32(out, n)
	out = append(out, entries...)
	// The digest the format prescribes: the password in UTF-16, a fixed
	// phrase and the content.
	h := sha1.New()
	for _, c := range trustStorePassword {
		h.Write([]byte{0, byte(c)})
	}
	h.Write([]byte("Mighty Aphrodite"))
	h.Write(out)
	return h.Sum(out)
}
