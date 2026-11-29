package prompt

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/ncruces/zenity"
)

const dialogTitle = "moadm-vault"

// NewDialog returns the Prompter that shows the operating system's password dialog.
func NewDialog() Prompter { return dialog{} }

type dialog struct{}

func (dialog) Password(ctx context.Context, r Request) (string, error) {
	if headless(runtime.GOOS, os.Getenv) {
		return "", ErrUnavailable
	}
	return withDialogTimeout(ctx, dialogTimeout, func(ctx context.Context) (string, error) {
		// Why: zenity.Password has a fixed "Password:" text on Windows; Entry can show the action, name and server.
		pw, err := zenity.Entry(dialogText(r),
			zenity.Title(dialogTitle),
			zenity.HideText(),
			zenity.OKLabel("확인"),
			zenity.CancelLabel("취소"),
			zenity.Context(ctx))
		switch {
		case err == nil:
			return pw, nil
		case errors.Is(err, zenity.ErrCanceled):
			return "", ErrCanceled
		case ctx.Err() != nil:
			return "", ctx.Err()
		default:
			return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
	})
}

func actionText(action string) string {
	switch action {
	case "init":
		return "새 저장소를 만듭니다."
	case "passwd":
		return "마스터 비밀번호를 바꿉니다."
	case "get":
		return "비밀값의 원문을 꺼냅니다."
	case "update":
		return "비밀값을 바꿉니다."
	case "delete":
		return "비밀값을 지웁니다."
	case "remote_allow":
		return "비밀값의 서버 전송을 허용합니다."
	case "login":
		return "Moadm 계정을 저장합니다."
	case "unlock":
		return "서버로 보낼 비밀값의 잠금을 풉니다."
	}
	return ""
}

var channelText = map[string]string{
	"cli": "터미널 명령",
	"mcp": "AI 도구 (MCP)",
}

func dialogText(r Request) string {
	var b strings.Builder
	if t := actionText(r.Action); t != "" {
		b.WriteString(t + "\n")
	}
	if r.Name != "" {
		b.WriteString("이름: " + r.Name + "\n")
	}
	if r.Host != "" {
		b.WriteString("서버: " + r.Host + "\n")
	}
	if c, ok := channelText[r.Channel]; ok {
		b.WriteString("요청한 곳: " + c + "\n")
	}
	label := r.Label
	if label == "" {
		label = "마스터 비밀번호"
	}
	b.WriteString(label + " 입력")
	return b.String()
}
