package secure

import "errors"

// Keyring seals with the active key and opens ciphertext using its recorded version.
// Constructed keyrings are immutable and safe for concurrent use.
type Keyring struct {
	version int16
	active  *sealer
	keys    map[int16]*sealer
}

// NewKeyring validates the active and previous AES-256-GCM keys.
func NewKeyring(activeVersion int16, activeKey []byte, previous map[int16][]byte) (*Keyring, error) {
	if activeVersion <= 0 {
		return nil, errors.New("active key version must be positive")
	}
	active, err := newSealer(activeKey)
	if err != nil {
		return nil, err
	}
	k := &Keyring{version: activeVersion, active: active, keys: make(map[int16]*sealer, len(previous)+1)}
	k.keys[activeVersion] = active
	for version, key := range previous {
		if version <= 0 || version == activeVersion {
			return nil, errors.New("previous key versions must be positive and distinct from the active version")
		}
		s, err := newSealer(key)
		if err != nil {
			return nil, err
		}
		k.keys[version] = s
	}
	return k, nil
}

// Version returns the version used for newly sealed values.
func (k *Keyring) Version() int16 { return k.version }

// Seal encrypts plaintext with the active key, binding it to aad.
func (k *Keyring) Seal(plaintext, aad []byte) []byte { return k.active.Seal(plaintext, aad) }

// Open decrypts a value with its recorded key version and owner binding.
func (k *Keyring) Open(version int16, sealed, aad []byte) ([]byte, error) {
	s, ok := k.keys[version]
	if !ok {
		return nil, errors.New("unknown sealing key version")
	}
	return s.Open(sealed, aad)
}
