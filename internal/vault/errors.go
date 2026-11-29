package vault

import "errors"

// ErrNotInitialized means the vault file does not exist yet.
var ErrNotInitialized = errors.New("저장소가 아직 없습니다. 먼저 'moadm-vault init'을 실행하십시오")

// ErrAlreadyInitialized means the vault file already exists.
var ErrAlreadyInitialized = errors.New("저장소가 이미 있습니다. 비밀번호를 바꾸려면 'moadm-vault passwd'를 실행하십시오")

// ErrExists means a secret with the name already exists.
var ErrExists = errors.New("같은 이름의 비밀값이 이미 있습니다. 값을 바꾸려면 'moadm-vault update <이름>'을 실행하십시오")

// ErrNotFound means no secret has the name.
var ErrNotFound = errors.New("그 이름의 비밀값이 없습니다. 'moadm-vault list'로 이름을 확인하십시오")

// ErrInvalidName means the secret name breaks the name rule.
var ErrInvalidName = errors.New("이름은 영문자로 시작하고 영문자, 숫자, 밑줄(_)만 쓸 수 있습니다 (최대 64자)")

// ErrInvalidValue means the value is empty, too long or not UTF-8.
var ErrInvalidValue = errors.New("값은 1~8192바이트의 UTF-8 문자열이어야 합니다")

// ErrInvalidServerURL means the server address is not allowed.
var ErrInvalidServerURL = errors.New("서버 주소는 https://호스트[:포트] 형식이어야 합니다. http는 localhost와 loopback 주소에만 쓸 수 있습니다")

// ErrWeakPassword means the new master password is too short.
var ErrWeakPassword = errors.New("마스터 비밀번호는 8자 이상이어야 합니다")

// ErrPasswordMismatch means the two new passwords differ.
var ErrPasswordMismatch = errors.New("두 번 입력한 새 비밀번호가 다릅니다")

// ErrWrongPassword means the master password is wrong.
var ErrWrongPassword = errors.New("마스터 비밀번호가 틀렸습니다")

// ErrCorrupt means the vault file cannot be trusted or parsed.
var ErrCorrupt = errors.New("저장 파일이 손상되었거나 바뀌었습니다. 파일을 덮어쓰지 않았습니다")

// ErrUnsupportedVersion means the vault file has an unknown version.
var ErrUnsupportedVersion = errors.New("이 프로그램이 읽을 수 없는 저장 파일 버전입니다. 파일을 덮어쓰지 않았습니다")

// ErrNotRemoteAllowed means the secret may not be sent to the server.
var ErrNotRemoteAllowed = errors.New("서버 전송이 허용되지 않은 비밀값입니다. 'moadm-vault remote allow <이름>'을 실행하십시오")

// ErrNotLoggedIn means no account is stored.
var ErrNotLoggedIn = errors.New("저장된 계정이 없습니다. 'moadm-vault login <서버 주소>'를 실행하십시오")

// ErrAccountTampered means the stored account does not match its MAC.
var ErrAccountTampered = errors.New("저장된 계정 정보가 바뀌었습니다. 'moadm-vault login <서버 주소>'를 다시 실행하십시오")

// ErrBusy means the vault lock was not acquired in time.
var ErrBusy = errors.New("다른 moadm-vault 작업이 저장 파일을 쓰는 중입니다. 잠시 후에 다시 실행하십시오")
