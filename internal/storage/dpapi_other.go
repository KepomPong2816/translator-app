//go:build !windows

package storage

func protect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, nil
	}
	res := make([]byte, len(plain))
	copy(res, plain)
	return res, nil
}

func unprotect(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, nil
	}
	res := make([]byte, len(cipher))
	copy(res, cipher)
	return res, nil
}
