//go:build !darwin

package main

import "errors"

func desktopConfirm(title, details string, check bool) error {
	return errors.New("desktop confirmation requires macOS")
}
