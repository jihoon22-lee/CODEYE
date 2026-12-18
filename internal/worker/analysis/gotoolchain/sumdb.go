package gotoolchain

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The Go checksum database's public Ed25519 verifier key. It is the key the
// go command itself trusts for sum.golang.org (knownGOSUMDB in
// cmd/go/internal/modfetch/key.go, in use since Go 1.13). Go 1.27.5 also
// requires an ML-DSA-44 signature on newer tree heads; this check verifies
// the Ed25519 one only.
const (
	sumdbName   = "sum.golang.org"
	tileHeight  = 8
	maxSumdbRec = 1 << 20
)

// sumdbKey is a variable only so a test can stand in a key of its own.
var sumdbKey = "sum.golang.org+033de0ae+Ac4zctda0e5eza+HJyk9SxEdh+s3Ux18htTTAD8OuAn8"

// verifyLogged proves, offline and from what the go command cached under
// <modcache>/cache/download/sumdb/sum.golang.org, that the checksum database
// logged "<module> <version> <hash>". Three things must hold: the cached
// lookup record's tree head carries a valid signature of the database's
// key; the record is the leaf of that tree, which is shown by recomputing the
// tree's root hash from the cached tiles; and the record names exactly that
// module version and hash. Anything missing or different is an error. Nothing
// is fetched.
func verifyLogged(modcache, module, version, hash string) error {
	root := filepath.Join(modcache, "cache", "download", "sumdb", sumdbName)
	raw, err := readLimited(filepath.Join(root, "lookup", module+"@"+version), maxSumdbRec)
	if err != nil {
		return err
	}
	idText, rest, ok := strings.Cut(string(raw), "\n")
	id, err := strconv.ParseInt(idText, 10, 64)
	if !ok || err != nil || id < 0 {
		return errors.New("lookup record has no id")
	}
	record, signed, ok := strings.Cut(rest, "\n\n")
	if !ok {
		return errors.New("lookup record has no tree head")
	}
	record += "\n"
	lines := strings.Split(strings.TrimSuffix(record, "\n"), "\n")
	if len(lines) < 1 || lines[0] != module+" "+version+" "+hash {
		return errors.New("logged record is not this module version and hash")
	}
	size, treeHash, err := verifyHead(signed)
	if err != nil {
		return err
	}
	if id >= size {
		return errors.New("record is outside the signed tree")
	}
	t := &tiles{dir: filepath.Join(root, "tile", strconv.Itoa(tileHeight)), cache: map[string][][]byte{}}
	leaf := sha256.Sum256(append([]byte{0}, record...))
	got, err := t.prove(0, size, id, leaf[:])
	if err != nil {
		return err
	}
	if !bytes.Equal(got, treeHash) {
		return errors.New("record is not in the signed tree")
	}
	return nil
}

// readLimited reads a cache file that must be a regular file (not a link,
// FIFO or device, which could block the read) of at most max bytes.
func readLimited(p string, max int64) ([]byte, error) {
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > max {
		return nil, errors.New("file unreadable")
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// The open file is the one that was checked, and the read stops at the cap
	// even if the file grew meanwhile.
	if now, err := f.Stat(); err != nil || !os.SameFile(st, now) || !now.Mode().IsRegular() {
		return nil, errors.New("file unreadable")
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(b)) > max {
		return nil, errors.New("file unreadable")
	}
	return b, nil
}

// verifyHead checks the signed note "go.sum database tree\n<size>\n<root>\n"
// followed by a blank line and signature lines, and returns the tree size and
// root hash.
func verifyHead(note string) (int64, []byte, error) {
	text, sigs, ok := strings.Cut(note, "\n\n")
	if !ok {
		return 0, nil, errors.New("tree head has no signature")
	}
	text += "\n"
	_, keyPart, _ := strings.Cut(sumdbKey, "+")
	hash16, key64, _ := strings.Cut(keyPart, "+")
	key, err := base64.StdEncoding.DecodeString(key64)
	if err != nil || len(key) != 33 || key[0] != 1 {
		return 0, nil, errors.New("verifier key malformed")
	}
	h := sha256.New()
	h.Write([]byte(sumdbName + "\n"))
	h.Write(key)
	want, err := strconv.ParseUint(hash16, 16, 32)
	if err != nil || binary.BigEndian.Uint32(h.Sum(nil)) != uint32(want) {
		return 0, nil, errors.New("verifier key hash mismatch")
	}
	verified := false
	for _, line := range strings.Split(strings.TrimSuffix(sigs, "\n"), "\n") {
		rest, found := strings.CutPrefix(line, "— "+sumdbName+" ")
		if !found {
			continue
		}
		b, err := base64.StdEncoding.DecodeString(rest)
		if err != nil || len(b) != 4+ed25519.SignatureSize || binary.BigEndian.Uint32(b) != uint32(want) {
			continue
		}
		if ed25519.Verify(key[1:], []byte(text), b[4:]) {
			verified = true
			break
		}
	}
	if !verified {
		return 0, nil, errors.New("tree head signature does not verify")
	}
	f := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(f) != 3 || f[0] != "go.sum database tree" {
		return 0, nil, errors.New("tree head malformed")
	}
	size, err := strconv.ParseInt(f[1], 10, 64)
	root, err2 := base64.StdEncoding.DecodeString(f[2])
	if err != nil || err2 != nil || size <= 0 || len(root) != sha256.Size {
		return 0, nil, errors.New("tree head malformed")
	}
	return size, root, nil
}

// tiles reads the hash tiles of the checksum database's transparency log
// from the go command's cache (tile/8/<level>/<n>[.p/<width>]).
type tiles struct {
	dir   string
	cache map[string][][]byte
}

// prove returns the root hash of the tree over leaves [lo, hi) given the hash
// of leaf `leaf`, using stored hashes for every subtree not containing it.
func (t *tiles) prove(lo, hi, leaf int64, leafHash []byte) ([]byte, error) {
	if hi-lo == 1 {
		return leafHash, nil
	}
	k := splitPoint(hi - lo)
	if leaf < lo+k {
		l, err := t.prove(lo, lo+k, leaf, leafHash)
		if err != nil {
			return nil, err
		}
		r, err := t.node(lo+k, hi)
		if err != nil {
			return nil, err
		}
		return nodeHash(l, r), nil
	}
	l, err := t.node(lo, lo+k)
	if err != nil {
		return nil, err
	}
	r, err := t.prove(lo+k, hi, leaf, leafHash)
	if err != nil {
		return nil, err
	}
	return nodeHash(l, r), nil
}

// node is the hash of the subtree over leaves [lo, hi).
func (t *tiles) node(lo, hi int64) ([]byte, error) {
	n := hi - lo
	if n&(n-1) == 0 && lo%n == 0 {
		return t.stored(lo, n)
	}
	k := splitPoint(n)
	l, err := t.node(lo, lo+k)
	if err != nil {
		return nil, err
	}
	r, err := t.node(lo+k, hi)
	if err != nil {
		return nil, err
	}
	return nodeHash(l, r), nil
}

// stored is the hash of the complete subtree of n (a power of two) leaves
// starting at leaf lo, built from the tile that holds those leaves' level.
func (t *tiles) stored(lo, n int64) ([]byte, error) {
	level := 0
	for m := n; m > 1; m >>= 1 {
		level++
	}
	tileLevel, row := level/tileHeight, level%tileHeight
	count := int64(1) << row
	start := lo / n * count // index at the tile level's bottom row
	tileN, off := start/(1<<tileHeight), start%(1<<tileHeight)
	row0, err := t.tile(tileLevel, tileN, int(off+count))
	if err != nil {
		return nil, err
	}
	return foldRow(row0[off : off+count]), nil
}

func foldRow(hashes [][]byte) []byte {
	for len(hashes) > 1 {
		next := make([][]byte, 0, len(hashes)/2)
		for i := 0; i < len(hashes); i += 2 {
			next = append(next, nodeHash(hashes[i], hashes[i+1]))
		}
		hashes = next
	}
	return hashes[0]
}

func nodeHash(l, r []byte) []byte {
	h := sha256.New()
	h.Write([]byte{1})
	h.Write(l)
	h.Write(r)
	return h.Sum(nil)
}

// splitPoint is the largest power of two smaller than n (n >= 2).
func splitPoint(n int64) int64 {
	k := int64(1)
	for k*2 < n {
		k *= 2
	}
	return k
}

// tile returns at least need hashes of tile (level, n): the full tile, or a
// partial one at least that wide.
func (t *tiles) tile(level int, n int64, need int) ([][]byte, error) {
	name := tilePath(level, n)
	if rows, ok := t.cache[name]; ok && len(rows) >= need {
		return rows, nil
	}
	rows, err := readTile(filepath.Join(t.dir, name), 1<<tileHeight)
	if err != nil {
		partials, _ := os.ReadDir(filepath.Join(t.dir, name+".p"))
		for _, e := range partials {
			w, werr := strconv.Atoi(e.Name())
			if werr != nil || w < need || w > 1<<tileHeight {
				continue
			}
			if rows, err = readTile(filepath.Join(t.dir, name+".p", e.Name()), w); err == nil {
				break
			}
		}
	}
	if err != nil || len(rows) < need {
		return nil, fmt.Errorf("tile %s is not cached", name)
	}
	t.cache[name] = rows
	return rows, nil
}

func readTile(p string, width int) ([][]byte, error) {
	b, err := readLimited(p, int64(width*sha256.Size))
	if err != nil {
		return nil, err
	}
	if len(b) != width*sha256.Size {
		return nil, errors.New("tile has the wrong size")
	}
	rows := make([][]byte, width)
	for i := range rows {
		rows[i] = b[i*sha256.Size : (i+1)*sha256.Size]
	}
	return rows, nil
}

// tilePath is the cache path of a tile below tile/8: <level>/<n>, with n in
// groups of three digits, all but the last prefixed by x.
func tilePath(level int, n int64) string {
	s := fmt.Sprintf("%03d", n%1000)
	for n /= 1000; n > 0; n /= 1000 {
		s = fmt.Sprintf("x%03d/%s", n%1000, s)
	}
	return strconv.Itoa(level) + "/" + s
}

// SetVerifierKey replaces the checksum database's verifier key and returns
// the function that puts the previous one back. Tests use it to stand in a
// key of their own; nothing in the product calls it.
func SetVerifierKey(key string) (restore func()) {
	old := sumdbKey
	sumdbKey = key
	return func() { sumdbKey = old }
}
