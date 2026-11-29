package vault

import "errors"

// ErrNotInitialized means the vault file does not exist yet.
var ErrNotInitialized = errors.New("vault: not initialized")

// ErrAlreadyInitialized means the vault file already exists.
var ErrAlreadyInitialized = errors.New("vault: already initialized")

// ErrExists means a secret with the name already exists.
var ErrExists = errors.New("vault: secret exists")

// ErrNotFound means no secret has the name.
var ErrNotFound = errors.New("vault: secret not found")

// ErrInvalidName means the secret name breaks the name rule.
var ErrInvalidName = errors.New("vault: invalid name")

// ErrInvalidValue means the value is empty, too long or not UTF-8.
var ErrInvalidValue = errors.New("vault: invalid value")

// ErrInvalidServerURL means the server address is not allowed.
var ErrInvalidServerURL = errors.New("vault: invalid server url")

// ErrWeakPassword means the new master password is too short.
var ErrWeakPassword = errors.New("vault: weak password")

// ErrPasswordMismatch means the two new passwords differ.
var ErrPasswordMismatch = errors.New("vault: password mismatch")

// ErrWrongPassword means the master password is wrong.
var ErrWrongPassword = errors.New("vault: wrong password")

// ErrCorrupt means the vault file cannot be trusted or parsed.
var ErrCorrupt = errors.New("vault: corrupt file")

// ErrUnsupportedVersion means the vault file has an unknown version.
var ErrUnsupportedVersion = errors.New("vault: unsupported version")

// ErrNotRemoteAllowed means the secret may not be sent to the server.
var ErrNotRemoteAllowed = errors.New("vault: not remote allowed")

// ErrNotLoggedIn means no account is stored.
var ErrNotLoggedIn = errors.New("vault: not logged in")

// ErrAccountTampered means the stored account does not match its MAC.
var ErrAccountTampered = errors.New("vault: account tampered")

// ErrBusy means the vault lock was not acquired in time.
var ErrBusy = errors.New("vault: busy")
