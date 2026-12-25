//go:build windows

package storage

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const cryptProtectUIForbidden uint32 = 0x1

func protect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, nil
	}

	inBlob := windows.DataBlob{
		Size: uint32(len(plain)),
		Data: &plain[0],
	}
	var outBlob windows.DataBlob
	if err := windows.CryptProtectData(&inBlob, nil, nil, 0, nil, cryptProtectUIForbidden, &outBlob); err != nil {
		return nil, err
	}
	if outBlob.Data != nil {
		defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
	}

	res := make([]byte, outBlob.Size)
	copy(res, unsafe.Slice(outBlob.Data, outBlob.Size))
	return res, nil
}

func unprotect(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, nil
	}

	inBlob := windows.DataBlob{
		Size: uint32(len(cipher)),
		Data: &cipher[0],
	}
	var outBlob windows.DataBlob
	if err := windows.CryptUnprotectData(&inBlob, nil, nil, 0, nil, cryptProtectUIForbidden, &outBlob); err != nil {
		return nil, err
	}
	if outBlob.Data != nil {
		defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
	}

	res := make([]byte, outBlob.Size)
	copy(res, unsafe.Slice(outBlob.Data, outBlob.Size))
	return res, nil
}
