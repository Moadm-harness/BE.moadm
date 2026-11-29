package cli

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/access"
	"github.com/Moadm-harness/BE.moadm/internal/contract"
	"github.com/Moadm-harness/BE.moadm/internal/prompt"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

const (
	channel    = "cli"
	namePlace  = "<이름>"
	timeLayout = "2006-01-02 15:04:05"
	usageText  = `사용법: moadm-vault <명령> [인자]

  init                    마스터 비밀번호를 정하고 저장소를 만듭니다
  passwd                  마스터 비밀번호를 바꿉니다
  set <이름>              새 비밀값을 등록합니다 (값은 숨김 입력 또는 stdin)
  list                    이름, 서버 전송 허용, 시각을 보여 줍니다 (값은 보여 주지 않습니다)
  get <이름>              원문을 stdout에 씁니다
  update <이름>           값을 바꿉니다
  delete <이름>           비밀값을 지웁니다
  remote allow <이름>     서버 전송을 허용합니다
  remote deny <이름>      서버 전송을 금지합니다
  login <서버 주소>       Moadm 계정의 키와 서버 주소를 저장합니다
  mcp                     로컬 MCP 서버(stdio)로 동작합니다
`
)

// Deps are the dependencies of Run.
type Deps struct {
	Vault      *vault.Vault
	Guard      *access.Guard
	ReadSecret func() (string, error)
	Stdout     io.Writer
	Stderr     io.Writer
}

var (
	errNoCommand      = errors.New("명령이 없습니다")
	errUnknownCommand = errors.New("모르는 명령입니다")
	errArgCount       = errors.New("인자의 개수가 맞지 않습니다")
	errValueInArgs    = errors.New("값을 명령 인자로 넘기지 마십시오. 셸 기록과 프로세스 목록에 남습니다. 숨김 입력이나 stdin으로 넣으십시오")
)

type runner struct {
	ctx  context.Context
	d    Deps
	name string
}

// Run executes one moadm-vault command and returns the exit code.
func Run(ctx context.Context, args []string, d Deps) int {
	r := &runner{ctx: ctx, d: d}
	err := r.dispatch(args)
	if err == nil {
		return 0
	}
	r.printf(d.Stderr, "moadm-vault: %s\n", message(err, r.name))
	if errors.Is(err, errNoCommand) || errors.Is(err, errUnknownCommand) || errors.Is(err, errArgCount) {
		r.printf(d.Stderr, "\n%s", usageText)
	}
	return 1
}

// Why: one conversion for this channel; the vault errors carry the guidance, only the name placeholder is filled in.
func message(err error, name string) string {
	if msg := prompt.Message(err); msg != "" {
		return msg
	}
	msg := err.Error()
	if name != "" {
		msg = strings.ReplaceAll(msg, namePlace, name)
	}
	return msg
}

func (r *runner) dispatch(args []string) error {
	if len(args) == 0 {
		return errNoCommand
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		r.printf(r.d.Stdout, "%s", usageText)
		return nil
	case "init":
		return r.withArgs(rest, 0, func() error { return r.initVault() })
	case "passwd":
		return r.withArgs(rest, 0, func() error { return r.passwd() })
	case "set":
		if len(rest) > 1 {
			return errValueInArgs
		}
		return r.withArgs(rest, 1, func() error { return r.set(rest[0]) })
	case "list":
		return r.withArgs(rest, 0, func() error { return r.list() })
	case "get":
		return r.withArgs(rest, 1, func() error { return r.get(rest[0]) })
	case "update":
		return r.withArgs(rest, 1, func() error { return r.update(rest[0]) })
	case "delete":
		return r.withArgs(rest, 1, func() error { return r.remove(rest[0]) })
	case "remote":
		if len(rest) == 2 && rest[0] == "allow" {
			return r.remoteAllow(rest[1])
		}
		if len(rest) == 2 && rest[0] == "deny" {
			return r.remoteDeny(rest[1])
		}
		return errArgCount
	case "login":
		return r.withArgs(rest, 1, func() error { return r.login(rest[0]) })
	}
	return errUnknownCommand
}

func (r *runner) withArgs(rest []string, n int, run func() error) error {
	if len(rest) != n {
		return errArgCount
	}
	return run()
}

func (r *runner) printf(w io.Writer, format string, a ...any) {
	if w != nil {
		_, _ = fmt.Fprintf(w, format, a...)
	}
}

func (r *runner) requireInit() error {
	ok, err := r.d.Vault.Initialized()
	if err != nil {
		return err
	}
	if !ok {
		return vault.ErrNotInitialized
	}
	return nil
}

// Why: names are checked before anything is logged, so a mistyped value never lands in access.log.
func (r *runner) useName(name string) error {
	if err := r.requireInit(); err != nil {
		return err
	}
	if !contract.ValidName(name) {
		return vault.ErrInvalidName
	}
	r.name = name
	return nil
}

func (r *runner) ask(action, label string) (string, error) {
	return r.d.Guard.Prompter.Password(r.ctx, prompt.Request{Action: action, Channel: channel, Label: label})
}

func (r *runner) record(action, name, result string) {
	var names []string
	if name != "" {
		names = []string{name}
	}
	r.d.Guard.Record(action, names, channel, result)
}

func (r *runner) readValue(what string) (string, error) {
	r.printf(r.d.Stderr, "%s을 입력하십시오 (숨김 입력 또는 stdin).\n", what)
	v, err := r.d.ReadSecret()
	if err != nil {
		return "", err
	}
	if !contract.ValidValue(v) {
		return "", vault.ErrInvalidValue
	}
	return v, nil
}

func (r *runner) exists(name string) func() error {
	return func() error {
		ok, err := r.d.Vault.Has(name)
		if err != nil {
			return err
		}
		if !ok {
			return vault.ErrNotFound
		}
		return nil
	}
}

func (r *runner) initVault() error {
	ok, err := r.d.Vault.Initialized()
	if err != nil {
		return err
	}
	if ok {
		return vault.ErrAlreadyInitialized
	}
	pw, err := r.ask("init", "새 마스터 비밀번호")
	if err != nil {
		r.record("init", "", access.DeniedResult(err))
		return err
	}
	again, err := r.ask("init", "새 마스터 비밀번호 (한 번 더)")
	if err != nil {
		r.record("init", "", access.DeniedResult(err))
		return err
	}
	if subtle.ConstantTimeCompare([]byte(pw), []byte(again)) != 1 {
		r.record("init", "", access.ResultError)
		return vault.ErrPasswordMismatch
	}
	if err := r.d.Vault.Init(pw); err != nil {
		r.record("init", "", access.ErrorResult(err))
		return err
	}
	r.record("init", "", access.ResultOK)
	r.printf(r.d.Stdout, "저장소를 만들었습니다. 마스터 비밀번호를 잊으면 복구할 수 없습니다.\n")
	return nil
}

func (r *runner) passwd() error {
	if err := r.requireInit(); err != nil {
		return err
	}
	labels := []string{"현재 마스터 비밀번호", "새 마스터 비밀번호", "새 마스터 비밀번호 (한 번 더)"}
	pws := make([]string, len(labels))
	for i, label := range labels {
		pw, err := r.ask("passwd", label)
		if err != nil {
			r.record("passwd", "", access.DeniedResult(err))
			return err
		}
		pws[i] = pw
	}
	if subtle.ConstantTimeCompare([]byte(pws[1]), []byte(pws[2])) != 1 {
		r.record("passwd", "", access.ResultError)
		return vault.ErrPasswordMismatch
	}
	if err := r.d.Vault.ChangePassword(pws[0], pws[1]); err != nil {
		r.record("passwd", "", access.ErrorResult(err))
		return err
	}
	r.record("passwd", "", access.ResultOK)
	r.printf(r.d.Stdout, "마스터 비밀번호를 바꿨습니다.\n")
	return nil
}

func (r *runner) set(name string) error {
	if err := r.useName(name); err != nil {
		return err
	}
	ok, err := r.d.Vault.Has(name)
	if err != nil {
		return err
	}
	if ok {
		return vault.ErrExists
	}
	value, err := r.readValue(name + "의 값")
	if err != nil {
		return err
	}
	if err := r.d.Vault.Set(name, value); err != nil {
		r.record("set", name, access.ErrorResult(err))
		return err
	}
	r.record("set", name, access.ResultOK)
	r.printf(r.d.Stdout, "%s을 등록했습니다. 서버 전송은 꺼져 있습니다 (켜려면 'moadm-vault remote allow %s').\n", name, name)
	return nil
}

func (r *runner) list() error {
	if err := r.requireInit(); err != nil {
		return err
	}
	infos, err := r.d.Vault.List()
	if err != nil {
		return err
	}
	if len(infos) == 0 {
		r.printf(r.d.Stdout, "등록한 비밀값이 없습니다. 'moadm-vault set <이름>'으로 등록하십시오.\n")
		return nil
	}
	tw := tabwriter.NewWriter(r.d.Stdout, 0, 4, 2, ' ', 0)
	r.printf(tw, "NAME\tREMOTE\tCREATED\tUPDATED\n")
	for _, i := range infos {
		remote := "off"
		if i.RemoteAllowed {
			remote = "on"
		}
		r.printf(tw, "%s\t%s\t%s\t%s\n", i.Name, remote, localTime(i.CreatedAt), localTime(i.UpdatedAt))
	}
	return tw.Flush()
}

func localTime(t time.Time) string { return t.Local().Format(timeLayout) }

func (r *runner) get(name string) error {
	if err := r.useName(name); err != nil {
		return err
	}
	var value string
	return r.d.Guard.Do(r.ctx, access.Op{
		Action:   "get",
		Name:     name,
		Channel:  channel,
		Precheck: r.exists(name),
		Run: func(pw string) (string, error) {
			v, err := r.d.Vault.Get(pw, name)
			value = v
			return "", err
		},
		ExposesValue: true,
		Emit: func() error {
			_, err := io.WriteString(r.d.Stdout, value)
			return err
		},
	})
}

func (r *runner) update(name string) error {
	if err := r.useName(name); err != nil {
		return err
	}
	var value string
	return r.d.Guard.Do(r.ctx, access.Op{
		Action:  "update",
		Name:    name,
		Channel: channel,
		Precheck: func() error {
			if err := r.exists(name)(); err != nil {
				return err
			}
			v, err := r.readValue(name + "의 새 값")
			value = v
			return err
		},
		Run: func(pw string) (string, error) {
			cleared, err := r.d.Vault.Update(pw, name, value)
			if err != nil || !cleared {
				return "", err
			}
			r.printf(r.d.Stderr, "경고: %s의 서버 전송 허용이 저장 파일에서 직접 바뀌어 있어서 껐습니다. 다시 허용하려면 'moadm-vault remote allow %s'를 실행하십시오.\n", name, name)
			return access.ResultRemoteAllowCleared, nil
		},
		Emit: func() error {
			r.printf(r.d.Stdout, "%s의 값을 바꿨습니다.\n", name)
			return nil
		},
	})
}

func (r *runner) remove(name string) error {
	if err := r.useName(name); err != nil {
		return err
	}
	return r.d.Guard.Do(r.ctx, access.Op{
		Action:   "delete",
		Name:     name,
		Channel:  channel,
		Precheck: r.exists(name),
		Run:      func(pw string) (string, error) { return "", r.d.Vault.Delete(pw, name) },
		Emit: func() error {
			r.printf(r.d.Stdout, "%s을 지웠습니다.\n", name)
			return nil
		},
	})
}

func (r *runner) remoteAllow(name string) error {
	if err := r.useName(name); err != nil {
		return err
	}
	return r.d.Guard.Do(r.ctx, access.Op{
		Action:   "remote_allow",
		Name:     name,
		Channel:  channel,
		Precheck: r.exists(name),
		Run:      func(pw string) (string, error) { return "", r.d.Vault.RemoteAllow(pw, name) },
		Emit: func() error {
			r.printf(r.d.Stdout, "%s의 서버 전송을 허용했습니다. 실행 중인 MCP에서는 다음 서버 도구 호출 때 비밀번호 창이 한 번 더 뜹니다.\n", name)
			return nil
		},
	})
}

func (r *runner) remoteDeny(name string) error {
	if err := r.useName(name); err != nil {
		return err
	}
	if err := r.d.Vault.RemoteDeny(name); err != nil {
		r.record("remote_deny", name, access.ErrorResult(err))
		return err
	}
	r.record("remote_deny", name, access.ResultOK)
	r.printf(r.d.Stdout, "%s의 서버 전송을 금지했습니다.\n", name)
	return nil
}

func (r *runner) login(rawURL string) error {
	if err := r.requireInit(); err != nil {
		return err
	}
	serverURL, err := vault.NormalizeServerURL(rawURL)
	if err != nil {
		return err
	}
	key, err := r.readValue("Moadm 계정의 키(mk_...)")
	if err != nil {
		return err
	}
	return r.d.Guard.Do(r.ctx, access.Op{
		Action:  "login",
		Channel: channel,
		Host:    serverURL,
		Run:     func(pw string) (string, error) { return "", r.d.Vault.Login(pw, serverURL, key) },
		Emit: func() error {
			r.printf(r.d.Stdout, "계정을 저장했습니다 (서버: %s). 실행 중인 MCP 서버는 AI 도구에서 다시 연결하십시오.\n", serverURL)
			return nil
		},
	})
}
