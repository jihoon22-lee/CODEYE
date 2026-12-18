// Package gotoolchaintest builds the checksum-database records a cached Go
// toolchain is verified against, signed by a key of the test's own.
package gotoolchaintest

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gotoolchain"
)

const name = "sum.golang.org"

var (
	signer    ed25519.PrivateKey
	signerPub []byte
)

// Key makes the toolchain check trust a key of the test's own (the same one
// for the rest of the test) and returns it.
func Key(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	if signer != nil {
		return signer
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signer, signerPub = priv, append([]byte{1}, pub...)
	restore := gotoolchain.SetVerifierKey(fmt.Sprintf("%s+%08x+%s", name, keyHash(signerPub), base64.StdEncoding.EncodeToString(signerPub)))
	t.Cleanup(func() { restore(); signer = nil })
	return signer
}

func keyHash(key []byte) uint32 {
	h := sha256.New()
	h.Write([]byte(name + "\n"))
	h.Write(key)
	return binary.BigEndian.Uint32(h.Sum(nil))
}

func leafOf(data string) []byte {
	h := sha256.Sum256(append([]byte{0}, data...))
	return h[:]
}

func nodeHash(l, r []byte) []byte {
	h := sha256.New()
	h.Write([]byte{1})
	h.Write(l)
	h.Write(r)
	return h.Sum(nil)
}

func rootOf(leaves [][]byte) []byte {
	if len(leaves) == 1 {
		return leaves[0]
	}
	k := 1
	for k*2 < len(leaves) {
		k *= 2
	}
	return nodeHash(rootOf(leaves[:k]), rootOf(leaves[k:]))
}

// Lookup and Tile are the cached files LogRecord writes.
func Lookup(mc, module, version string) string {
	return filepath.Join(mc, "cache", "download", "sumdb", name, "lookup", filepath.FromSlash(module)+"@"+version)
}
func Tile(mc string) string {
	return filepath.Join(mc, "cache", "download", "sumdb", name, "tile", "8", "0", "000.p", "7")
}

// LogRecord writes what the go command caches after looking a module version
// up in the checksum database: the lookup record, its tree head signed by the
// current test key, and the tile of leaf hashes (a tree of seven leaves; the
// record is leaf 3).
func LogRecord(t *testing.T, mc, module, version, hash string) {
	t.Helper()
	Key(t)
	logSignedBy(t, mc, module, version, hash, signer, signerPub)
}

// LogRecordUntrusted is LogRecord signed by a key the check does not trust,
// as a log rewritten by whoever planted a toolchain would be.
func LogRecordUntrusted(t *testing.T, mc, module, version, hash string) {
	t.Helper()
	Key(t)
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	logSignedBy(t, mc, module, version, hash, priv, append([]byte{1}, pub...))
}

func logSignedBy(t *testing.T, mc, module, version, hash string, priv ed25519.PrivateKey, key []byte) {
	t.Helper()
	record := module + " " + version + " " + hash + "\n" + module + " " + version + "/go.mod h1:aGFzaA==\n"
	leaves := [][]byte{leafOf("a\n"), leafOf("b\n"), leafOf("c\n"), leafOf(record), leafOf("e\n"), leafOf("f\n"), leafOf("g\n")}
	text := fmt.Sprintf("go.sum database tree\n%d\n%s\n", len(leaves), base64.StdEncoding.EncodeToString(rootOf(leaves)))
	sig := binary.BigEndian.AppendUint32(nil, keyHash(key))
	sig = append(sig, ed25519.Sign(priv, []byte(text))...)
	note := text + "\n— " + name + " " + base64.StdEncoding.EncodeToString(sig) + "\n"
	write := func(p string, b []byte) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(Lookup(mc, module, version), []byte("3\n"+record+"\n"+note))
	var tile []byte
	for _, l := range leaves {
		tile = append(tile, l...)
	}
	write(filepath.Join(filepath.Dir(Tile(mc)), strconv.Itoa(len(leaves))), tile)
}

// Record logs the hash of the extracted toolchain at root (a directory
// <modcache>/golang.org/toolchain@<version>).
func Record(t *testing.T, root string) { record(t, root, LogRecord) }

// RecordUntrusted is Record with LogRecordUntrusted.
func RecordUntrusted(t *testing.T, root string) { record(t, root, LogRecordUntrusted) }

func record(t *testing.T, root string, log func(*testing.T, string, string, string, string)) {
	t.Helper()
	dirName := filepath.Base(root)
	h, err := gotoolchain.DirHash(root, "golang.org/"+dirName)
	if err != nil {
		t.Fatal(err)
	}
	log(t, filepath.Dir(filepath.Dir(root)), "golang.org/toolchain", strings.TrimPrefix(dirName, "toolchain@"), h)
}
