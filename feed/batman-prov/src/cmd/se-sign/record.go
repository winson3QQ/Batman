package main

// The burn records and the dev root's key on the developer PC (docs/design/255-608b-config.md §5.1, §5.4): two
// separate directories, every file 0600, nothing in any repository or log.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// Record states.
const (
	recPending = "pending" // secret made; not yet confirmed to be the one in the chip
	recLocked  = "locked"  // the chip's CheckMac confirmed the secret (its data zone is locked)
	recSigned  = "signed"  // the certificate is signed and kept here; not yet confirmed in slot 8
	recBurned  = "burned"  // the node reported S4 with this certificate
)

type record struct {
	Serial string  `json:"serial"`
	Host   string  `json:"host"` // the node this chip was first seen on: its secret and bundle go to and come from no other
	State  string  `json:"state"`
	Secret string  `json:"secret"` // 64 hex; written once, never changed
	NodeID string  `json:"node_id,omitempty"`
	Bundle *bundle `json:"bundle,omitempty"`
	Cert   string  `json:"cert,omitempty"` // the whole DER, hex: a claimed node's certificate can only be repaired with it
}

var serialRE = regexp.MustCompile(`^[0-9a-f]{18}$`)

type store struct{ dir string }

func (s store) records() string { return filepath.Join(s.dir, "records") }
func (s store) root() string    { return filepath.Join(s.dir, "root") }

func (s store) init() error {
	for _, d := range []string{s.dir, s.records(), s.root()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
		fi, err := os.Lstat(d)
		if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
			return fmt.Errorf("%s must be a directory with mode 0700 (it holds secrets; NTFS does not keep modes — use the WSL file system)", d)
		}
	}
	return nil
}

func (s store) path(serial string) string { return filepath.Join(s.records(), serial+".json") }

func (s store) load(serial string) (*record, error) {
	if !serialRE.MatchString(serial) {
		return nil, fmt.Errorf("serial %q is not 18 hex characters", serial)
	}
	b, err := os.ReadFile(s.path(serial))
	if err != nil {
		return nil, err
	}
	var r record
	if err := json.Unmarshal(b, &r); err != nil || r.Serial != serial || len(r.Secret) != 64 {
		return nil, fmt.Errorf("record %s is damaged", serial)
	}
	return &r, nil
}

func writeFile0600(p string, b []byte) error {
	tmp := p + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (s store) save(r *record) error {
	b, _ := json.MarshalIndent(r, "", "  ")
	return writeFile0600(s.path(r.Serial), append(b, '\n'))
}

// create makes the record of a chip seen for the first time, with a new claim secret. An existing record is never
// replaced: its secret may already be locked into the chip.
func (s store) create(serial, host string) (*record, error) {
	if !serialRE.MatchString(serial) {
		return nil, fmt.Errorf("serial %q is not 18 hex characters", serial)
	}
	var sec [32]byte
	if _, err := rand.Read(sec[:]); err != nil {
		return nil, err
	}
	r := &record{Serial: serial, Host: host, State: recPending, Secret: hex.EncodeToString(sec[:])}
	b, _ := json.MarshalIndent(r, "", "  ")
	// O_EXCL on the record itself: of two runs that both found no record, only one makes it
	f, err := os.OpenFile(s.path(serial), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("record %s: %v", serial, err)
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return nil, err
	}
	return r, f.Close()
}

// lock takes the store for one command (exclusive, not waiting): two se-sign runs never read, change and save the
// records at the same time — one of them could otherwise overwrite the secret the other just locked into a chip
// (security review of slice 3, finding 2).
func (s store) lock() (func(), error) {
	f, err := os.OpenFile(filepath.Join(s.dir, "lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("another se-sign is running on this store")
	}
	return func() { f.Close() }, nil
}

func (s store) all() ([]*record, error) {
	ents, err := os.ReadDir(s.records())
	if err != nil {
		return nil, err
	}
	var out []*record
	for _, e := range ents {
		if n, ok := strings.CutSuffix(e.Name(), ".json"); ok {
			r, err := s.load(n)
			if err != nil {
				return nil, err
			}
			out = append(out, r)
		}
	}
	return out, nil
}

// ---- the dev root key: PKCS#8, AES-256-GCM under PBKDF2-HMAC-SHA256 of a passphrase --------------------------------

const kdfIter = 600_000

type sealedKey struct {
	KDF   string `json:"kdf"`
	Iter  int    `json:"iter"`
	Salt  string `json:"salt"`
	Nonce string `json:"nonce"`
	Box   string `json:"box"`
}

func seal(pass []byte, plain []byte) (sealedKey, error) {
	salt, nonce := make([]byte, 16), make([]byte, 12)
	rand.Read(salt)
	rand.Read(nonce)
	key, err := pbkdf2.Key(sha256.New, string(pass), salt, kdfIter, 32)
	if err != nil {
		return sealedKey{}, err
	}
	blk, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(blk)
	return sealedKey{KDF: "pbkdf2-hmac-sha256", Iter: kdfIter, Salt: hex.EncodeToString(salt), Nonce: hex.EncodeToString(nonce),
		Box: hex.EncodeToString(g.Seal(nil, nonce, plain, []byte("batman-dev-root-v1")))}, nil
}

func unseal(pass []byte, k sealedKey) ([]byte, error) {
	salt, e1 := hex.DecodeString(k.Salt)
	nonce, e2 := hex.DecodeString(k.Nonce)
	box, e3 := hex.DecodeString(k.Box)
	if e1 != nil || e2 != nil || e3 != nil || k.KDF != "pbkdf2-hmac-sha256" || k.Iter < 100_000 || len(nonce) != 12 {
		return nil, errors.New("the dev root key file is damaged")
	}
	key, err := pbkdf2.Key(sha256.New, string(pass), salt, k.Iter, 32)
	if err != nil {
		return nil, err
	}
	blk, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(blk)
	plain, err := g.Open(nil, nonce, box, []byte("batman-dev-root-v1"))
	if err != nil {
		return nil, errors.New("wrong passphrase (or a damaged key file)")
	}
	return plain, nil
}

func (s store) rootKeyPath() string { return filepath.Join(s.root(), "devroot.key.sealed") }
func (s store) rootPubPath() string { return filepath.Join(s.root(), "devroot.pub.hex") }

// newRoot makes the dev root once. It refuses to replace one: every certificate signed so far depends on it.
func (s store) newRoot(pass []byte) (string, error) {
	if _, err := os.Lstat(s.rootKeyPath()); err == nil {
		return "", errors.New("a dev root exists here: it is not replaced (config §5.3 says what replacing it costs)")
	}
	if len(pass) < 12 {
		return "", errors.New("the passphrase must be at least 12 characters")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", err
	}
	sk, err := seal(pass, der)
	if err != nil {
		return "", err
	}
	b, _ := json.MarshalIndent(sk, "", "  ")
	if err := writeFile0600(s.rootKeyPath(), append(b, '\n')); err != nil {
		return "", err
	}
	pub, _ := key.PublicKey.Bytes()
	h := hex.EncodeToString(pub)
	return h, writeFile0600(s.rootPubPath(), []byte(h+"\n"))
}

func (s store) openRoot(pass []byte) (*ecdsa.PrivateKey, error) {
	b, err := os.ReadFile(s.rootKeyPath())
	if err != nil {
		return nil, fmt.Errorf("no dev root here (run `se-sign root-new` once): %v", err)
	}
	var sk sealedKey
	if err := json.Unmarshal(b, &sk); err != nil {
		return nil, errors.New("the dev root key file is damaged")
	}
	der, err := unseal(pass, sk)
	if err != nil {
		return nil, err
	}
	k, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	key, ok := k.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("the dev root is not a P-256 key")
	}
	return key, nil
}
