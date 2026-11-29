// Copyright (C) 2026 kewe87
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package main

import "golang.org/x/sys/windows"

// processSID is the user SID of this process's token.
func processSID() (string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}
