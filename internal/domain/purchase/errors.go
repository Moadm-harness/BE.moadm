package purchase

import "errors"

var ErrInvalidSignature = errors.New("invalid payment webhook signature")
