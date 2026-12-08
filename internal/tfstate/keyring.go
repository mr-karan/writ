package tfstate

import "slices"

// Keyring writes with the current key and reads with it or a previous key.
type Keyring struct {
	current  *Key
	previous []*Key
}

func NewKeyring(current *Key, previous ...*Key) *Keyring {
	return &Keyring{current: current, previous: slices.Clone(previous)}
}

func (k *Keyring) SealState(plain []byte, env, stack string, version int64) []byte {
	return k.current.SealState(plain, env, stack, version)
}

func (k *Keyring) OpenState(sealed []byte, env, stack string, version int64) ([]byte, error) {
	plain, _, err := openWithKeys(k, func(key *Key) ([]byte, error) {
		return key.OpenState(sealed, env, stack, version)
	})
	return plain, err
}

func (k *Keyring) SealPlan(saved []byte, id, env, stack string) []byte {
	return k.current.SealPlan(saved, id, env, stack)
}

func (k *Keyring) OpenPlan(sealed []byte, id, env, stack string) ([]byte, error) {
	plain, _, err := openWithKeys(k, func(key *Key) ([]byte, error) {
		return key.OpenPlan(sealed, id, env, stack)
	})
	return plain, err
}

func (k *Keyring) SealIndexSecrets(secrets []string, env, stack string, version int64) []byte {
	return k.current.SealIndexSecrets(secrets, env, stack, version)
}

func (k *Keyring) OpenIndexSecrets(sealed []byte, env, stack string, version int64) ([]string, error) {
	plain, _, err := openWithKeys(k, func(key *Key) ([]byte, error) {
		return key.openIndexSecrets(sealed, env, stack, version)
	})
	if err != nil {
		return nil, err
	}
	return decodeIndexSecrets(plain, env, stack, version)
}

// RekeyState reports whether the current key opened sealed. It only
// returns a replacement when a previous key opened sealed and dryRun is false.
func (k *Keyring) RekeyState(sealed []byte, env, stack string, version int64, dryRun bool) ([]byte, bool, error) {
	plain, current, err := openWithKeys(k, func(key *Key) ([]byte, error) {
		return key.OpenState(sealed, env, stack, version)
	})
	if err != nil || current || dryRun {
		return nil, current, err
	}
	return k.SealState(plain, env, stack, version), false, nil
}

func (k *Keyring) RekeyPlan(sealed []byte, id, env, stack string, dryRun bool) ([]byte, bool, error) {
	plain, current, err := openWithKeys(k, func(key *Key) ([]byte, error) {
		return key.OpenPlan(sealed, id, env, stack)
	})
	if err != nil || current || dryRun {
		return nil, current, err
	}
	return k.SealPlan(plain, id, env, stack), false, nil
}

func (k *Keyring) RekeyIndexSecrets(sealed []byte, env, stack string, version int64, dryRun bool) ([]byte, bool, error) {
	plain, current, err := openWithKeys(k, func(key *Key) ([]byte, error) {
		return key.openIndexSecrets(sealed, env, stack, version)
	})
	if err != nil || current || dryRun {
		return nil, current, err
	}
	return sealWith(k.current.secrets, plain, indexSecretsFor(env, stack, version)), false, nil
}

func openWithKeys(k *Keyring, open func(*Key) ([]byte, error)) (plain []byte, current bool, err error) {
	plain, err = open(k.current)
	if err == nil {
		return plain, true, nil
	}
	for _, key := range k.previous {
		if value, err := open(key); err == nil {
			return value, false, nil
		}
	}
	return plain, false, err
}
