package vaultmcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/access"
	"github.com/Moadm-harness/BE.moadm/internal/contract"
	"github.com/Moadm-harness/BE.moadm/internal/prompt"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

const (
	reasonIdle            = "idle"
	reasonConnecting      = "connecting"
	reasonConnected       = "connected"
	reasonNotInitialized  = "not_initialized"
	reasonNotLoggedIn     = "not_logged_in"
	reasonInsecureURL     = "insecure_url"
	reasonLocked          = "locked"
	reasonAccountTampered = "account_tampered"
	reasonUnreachable     = "server_unreachable"

	// Why: codes the SDK uses for its own closing and transport errors; any other JSON-RPC error is the server's answer.
	codeClientClosing = -32003
	codeServerClosing = -32004
	codeRejected      = -32005

	unlockLabel = "마스터 비밀번호 (서버로 보낼 비밀값의 잠금 해제)"
)

func status(reason string, quiet bool) remoteOut {
	return remoteOut{Connected: reason == reasonConnected, Reason: reason, Hint: hint(reason, quiet, 0)}
}

func hint(reason string, quiet bool, cooldown time.Duration) string {
	const relogin = "'moadm-vault login <서버 주소>'를 실행한 뒤에 AI 도구에서 이 MCP 서버를 다시 연결하십시오"
	switch reason {
	case reasonNotInitialized:
		return "'moadm-vault init'을 실행한 뒤에 AI 도구에서 이 MCP 서버를 다시 연결하십시오"
	case reasonNotLoggedIn, reasonInsecureURL, reasonAccountTampered:
		return relogin
	case reasonLocked:
		return fmt.Sprintf("AI 도구에서 이 MCP 서버를 다시 연결하고 창에 비밀번호를 입력하십시오 (창을 취소한 뒤 %d초가 지나야 창이 다시 뜹니다)", int(cooldown.Seconds()))
	case reasonUnreachable:
		return "서버 주소, 네트워크, 계정의 키를 확인하고 vault_list_secrets를 다시 호출하십시오"
	case reasonConnecting:
		if quiet {
			return "서버에 다시 연결하는 중입니다"
		}
		return "PC에 뜬 비밀번호 창을 확인하십시오"
	case reasonIdle:
		return "도구 목록을 요청하면 서버 연결을 시작합니다"
	}
	return ""
}

func (s *Server) statusLocked(snap *vault.Snapshot) remoteOut {
	reason := reasonIdle
	switch {
	case s.phase == phaseConnected:
		reason = reasonConnected
	case s.phase == phaseConnecting:
		reason = reasonConnecting
	case !snap.HasAccount():
		reason = reasonNotLoggedIn
	case s.phase == phaseFailed && s.reason != reasonNotInitialized && s.reason != reasonNotLoggedIn:
		reason = s.reason
	}
	return remoteOut{Connected: reason == reasonConnected, Reason: reason, Hint: hint(reason, s.quiet, s.d.PromptCooldown)}
}

func (s *Server) beforeToolsList(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method == methodToolsList {
			s.waitForRemote(ctx)
		}
		return next(ctx, method, req)
	}
}

// Why: the AI tool times out while a dialog is open, so the list answers after ListWait and list_changed follows.
func (s *Server) waitForRemote(ctx context.Context) {
	done := s.requestConnect()
	if done == nil {
		return
	}
	t := time.NewTimer(s.d.ListWait)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	case <-ctx.Done():
	case <-s.bg.Done():
	}
}

func (s *Server) requestConnect() <-chan struct{} {
	s.mu.Lock()
	connected := s.phase == phaseConnected && s.attempt == nil
	s.mu.Unlock()
	var snap *vault.Snapshot
	if connected {
		snap, _ = s.d.Vault.Snapshot()
	}

	s.mu.Lock()
	var stale RemoteSession
	defer func() {
		s.mu.Unlock()
		closeSession(stale)
	}()
	if s.closed {
		return nil
	}
	if s.attempt != nil {
		return s.attempt
	}
	if s.phase == phaseConnected {
		if snap != nil && !s.staleLocked(snap) {
			return nil
		}
		stale = s.dropLocked()
	}
	return s.startAttemptLocked()
}

func closeSession(sess RemoteSession) {
	if sess != nil {
		_ = sess.Close()
	}
}

func (s *Server) staleLocked(snap *vault.Snapshot) bool {
	return s.material != nil && (s.material.Recipient != snap.Recipient() || s.materialHash != snap.AccountHash())
}

// Why: a re-login or a replaced key makes the unlocked material stale; the next attempt opens a new dialog without a cooldown.
func (s *Server) dropLocked() RemoteSession {
	s.removeRemoteToolsLocked()
	sess := s.session
	s.session = nil
	s.material = nil
	s.phase, s.reason = phaseFailed, reasonLocked
	s.cooldownUntil = time.Time{}
	return sess
}

func (s *Server) removeRemoteToolsLocked() {
	if len(s.remote) == 0 {
		return
	}
	names := make([]string, 0, len(s.remote))
	for name := range s.remote {
		names = append(names, name)
	}
	s.mcp.RemoveTools(names...)
	s.remote = map[string][]string{}
}

func (s *Server) startAttemptLocked() chan struct{} {
	done := make(chan struct{})
	s.attempt = done
	s.phase = phaseConnecting
	s.quiet = s.material != nil
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.connect()
	}()
	return done
}

func (s *Server) finish(apply func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	apply()
	if s.attempt != nil {
		close(s.attempt)
		s.attempt = nil
	}
}

func (s *Server) fail(reason string, keepMaterial bool) {
	s.finish(func() {
		s.phase, s.reason = phaseFailed, reason
		if !keepMaterial {
			s.material = nil
		}
	})
}

func (s *Server) connect() {
	snap, err := s.d.Vault.Snapshot()
	switch {
	case errors.Is(err, vault.ErrNotInitialized):
		s.fail(reasonNotInitialized, false)
		return
	case err != nil:
		s.finish(func() { s.phase, s.reason = phaseIdle, "" })
		return
	case !snap.HasAccount():
		s.fail(reasonNotLoggedIn, false)
		return
	}
	if _, err := vault.NormalizeServerURL(snap.ServerURL()); err != nil {
		s.fail(reasonInsecureURL, false)
		return
	}

	s.mu.Lock()
	if s.staleLocked(snap) {
		s.material = nil
	}
	material := s.material
	blocked := material == nil && s.blockedLocked(snap)
	s.mu.Unlock()
	if blocked {
		s.finish(func() { s.phase = phaseFailed })
		return
	}

	if material == nil {
		var ok bool
		if material, ok = s.unlock(snap); !ok {
			return
		}
	}
	sess, err := s.d.Dial(s.bg, material.ServerURL, material.AccountKey)
	if err != nil {
		s.fail(reasonUnreachable, true)
		return
	}
	tools, err := sess.ListTools(s.bg)
	if err != nil {
		closeSession(sess)
		s.fail(reasonUnreachable, true)
		return
	}
	s.connected(sess, tools)
}

func (s *Server) blockedLocked(snap *vault.Snapshot) bool {
	if s.tamperedHash != nil {
		if *s.tamperedHash == snap.AccountHash() {
			return true
		}
		s.tamperedHash = nil
	}
	if !s.cooldownUntil.IsZero() {
		if s.d.Now().Before(s.cooldownUntil) && snap.Recipient() == s.lockedRecipient && snap.AccountHash() == s.lockedHash {
			return true
		}
		s.cooldownUntil = time.Time{}
	}
	return false
}

func (s *Server) unlock(snap *vault.Snapshot) (*vault.RemoteMaterial, bool) {
	g := s.d.Guard
	pw, err := g.Prompter.Password(s.bg, prompt.Request{Action: "unlock", Channel: channel, Host: snap.ServerURL(), Label: unlockLabel})
	if err != nil {
		if s.bg.Err() != nil {
			s.fail(reasonLocked, false)
			return nil, false
		}
		g.Record("unlock", nil, channel, access.DeniedResult(err))
		s.lockWithCooldown(snap)
		return nil, false
	}
	rm, err := s.d.Vault.UnlockRemote(pw)
	switch {
	case errors.Is(err, vault.ErrWrongPassword):
		g.Record("unlock", nil, channel, access.ResultWrongPassword)
		s.lockWithCooldown(snap)
		return nil, false
	case errors.Is(err, vault.ErrAccountTampered):
		g.Record("unlock", nil, channel, access.ResultAccountTampered)
		h := snap.AccountHash()
		s.finish(func() { s.phase, s.reason, s.material, s.tamperedHash = phaseFailed, reasonAccountTampered, nil, &h })
		return nil, false
	case errors.Is(err, vault.ErrNotLoggedIn):
		g.Record("unlock", nil, channel, access.ResultError)
		s.fail(reasonNotLoggedIn, false)
		return nil, false
	case err != nil:
		g.Record("unlock", nil, channel, access.ResultError)
		s.finish(func() { s.phase, s.reason, s.material = phaseIdle, "", nil })
		return nil, false
	}
	g.Record("unlock", sortedNames(rm.Values), channel, access.ResultOK)
	s.mu.Lock()
	s.material, s.materialHash = rm, snap.AccountHash()
	s.mu.Unlock()
	return rm, true
}

func (s *Server) lockWithCooldown(snap *vault.Snapshot) {
	s.finish(func() {
		s.phase, s.reason, s.material = phaseFailed, reasonLocked, nil
		s.cooldownUntil = s.d.Now().Add(s.d.PromptCooldown)
		s.lockedRecipient, s.lockedHash = snap.Recipient(), snap.AccountHash()
	})
}

func (s *Server) connected(sess RemoteSession, tools []*mcp.Tool) {
	var orphan RemoteSession
	s.finish(func() {
		if s.closed {
			orphan = sess
			return
		}
		for _, t := range tools {
			if _, dup := s.remote[t.Name]; dup {
				continue
			}
			if required, ok := validRemoteTool(t); ok && s.addRemoteTool(t, required) {
				s.remote[t.Name] = required
			}
		}
		s.session = sess
		s.phase, s.reason = phaseConnected, ""
	})
	closeSession(orphan)
}

func validRemoteTool(t *mcp.Tool) ([]string, bool) {
	if t == nil || t.Name == "" || t.Name == toolList || t.Name == toolGet || !objectSchema(t.InputSchema) {
		return nil, false
	}
	return requiredNames(t.Meta)
}

func objectSchema(schema any) bool {
	m, ok := schema.(map[string]any)
	if !ok {
		b, err := json.Marshal(schema)
		if err != nil || json.Unmarshal(b, &m) != nil {
			return false
		}
	}
	return m["type"] == "object"
}

func requiredNames(meta mcp.Meta) ([]string, bool) {
	raw, present := meta[contract.MetaKeyRequired]
	if !present || raw == nil {
		return []string{}, true
	}
	var list []string
	switch v := raw.(type) {
	case []string:
		list = v
	case []any:
		for _, e := range v {
			name, ok := e.(string)
			if !ok {
				return nil, false
			}
			list = append(list, name)
		}
	default:
		return nil, false
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for _, name := range list {
		if !contract.ValidName(name) {
			return nil, false
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out, true
}

// Why: a malformed server tool makes AddTool panic; one bad tool must not take down the local MCP server.
func (s *Server) addRemoteTool(t *mcp.Tool, required []string) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	tool := *t
	name := tool.Name
	s.mcp.AddTool(&tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return s.callRemote(ctx, name, required, req.Params.Arguments), nil
	})
	return true
}

func sortedNames(values map[string]vault.CachedValue) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

type callState struct {
	snap     *vault.Snapshot
	session  RemoteSession
	material *vault.RemoteMaterial
}

func (s *Server) callRemote(ctx context.Context, tool string, required []string, args json.RawMessage) *mcp.CallToolResult {
	st, res := s.callState()
	if res != nil {
		return res
	}
	ok, problems := selectSecrets(required, st.snap, st.material.MACKey)
	if len(problems) > 0 {
		return problemResult(problems)
	}
	if len(s.missing(st.material, ok, st.snap)) > 0 {
		if res := s.decryptMissing(ctx, st.material, ok, required, st.snap); res != nil {
			return res
		}
		// Why: the dialog may have stayed open while the user ran remote deny, update or login, so check the file again.
		if st, res = s.callState(); res != nil {
			return res
		}
		if ok, problems = selectSecrets(required, st.snap, st.material.MACKey); len(problems) > 0 {
			return problemResult(problems)
		}
		if len(s.missing(st.material, ok, st.snap)) > 0 {
			return toolError("비밀값이 방금 바뀌었습니다. 도구를 다시 호출하십시오")
		}
	}

	values, redact := s.outgoing(ok, st.material)
	if err := s.d.Guard.Write("remote_send", ok, channel, access.ResultOK); err != nil {
		return toolError("접근 기록을 쓸 수 없어서 서버로 보내지 않았습니다")
	}
	res, err := st.session.CallTool(ctx, tool, args, values)
	if err != nil {
		switch {
		case serverAnswered(err):
			return toolError(redactText(err.Error(), redact))
		case ctx.Err() != nil:
			return toolError("요청이 취소되었습니다")
		}
		s.markUnreachable(st.session)
		return toolError("Moadm 서버에 연결할 수 없습니다. " + hint(reasonUnreachable, false, 0))
	}
	return redactResult(res, redact)
}

func (s *Server) callState() (callState, *mcp.CallToolResult) {
	snap, err := s.d.Vault.Snapshot()
	if err != nil {
		return callState{}, toolError(toolMessage(err, ""))
	}
	s.mu.Lock()
	var stale RemoteSession
	defer func() {
		s.mu.Unlock()
		closeSession(stale)
	}()
	if s.phase != phaseConnected || s.session == nil || s.material == nil {
		return callState{}, toolError("Moadm 서버에 연결되어 있지 않습니다. AI 도구에서 도구 목록을 다시 요청하십시오")
	}
	if s.staleLocked(snap) {
		stale = s.dropLocked()
		return callState{}, toolError("저장 파일의 계정 또는 키가 바뀌어서 보내지 않았습니다. AI 도구에서 도구 목록을 다시 요청하면 비밀번호 창이 뜹니다")
	}
	return callState{snap: snap, session: s.session, material: s.material}, nil
}

func (s *Server) missing(material *vault.RemoteMaterial, names []string, snap *vault.Snapshot) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, name := range names {
		cv, ok := material.Values[name]
		if !ok || cv.CiphertextHash != snap.CiphertextHash(name) {
			out = append(out, name)
		}
	}
	return out
}

func (s *Server) decryptMissing(ctx context.Context, material *vault.RemoteMaterial, names, required []string, snap *vault.Snapshot) *mcp.CallToolResult {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	need := s.missing(material, names, snap)
	if len(need) == 0 {
		return nil
	}
	g := s.d.Guard
	pw, err := g.Prompter.Password(ctx, prompt.Request{Action: "unlock", Name: strings.Join(need, ","), Channel: channel, Host: material.ServerURL, Label: unlockLabel})
	if err != nil {
		g.Record("unlock", required, channel, access.DeniedResult(err))
		return toolError(toolMessage(err, ""))
	}
	values, err := s.d.Vault.DecryptAllowed(pw, need)
	if err != nil {
		g.Record("unlock", required, channel, access.ErrorResult(err))
		if errors.Is(err, vault.ErrNotRemoteAllowed) || errors.Is(err, vault.ErrNotFound) {
			return nil
		}
		return toolError(toolMessage(err, ""))
	}
	g.Record("unlock", required, channel, access.ResultOK)
	s.mu.Lock()
	for name, cv := range values {
		material.Values[name] = cv
	}
	s.mu.Unlock()
	return nil
}

func (s *Server) outgoing(names []string, material *vault.RemoteMaterial) (map[string]string, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	values := make(map[string]string, len(names))
	redact := []string{material.AccountKey}
	for _, name := range names {
		v := material.Values[name].Value
		values[name] = v
		redact = append(redact, v)
	}
	return values, redact
}

func (s *Server) markUnreachable(sess RemoteSession) {
	s.mu.Lock()
	if s.session != sess {
		s.mu.Unlock()
		return
	}
	s.removeRemoteToolsLocked()
	s.session = nil
	s.phase, s.reason = phaseFailed, reasonUnreachable
	s.mu.Unlock()
	closeSession(sess)
}

func serverAnswered(err error) bool {
	var we *jsonrpc.Error
	if !errors.As(err, &we) {
		return false
	}
	switch we.Code {
	case codeClientClosing, codeServerClosing, codeRejected:
		return false
	}
	return true
}

func problemResult(problems []SecretProblem) *mcp.CallToolResult {
	var b strings.Builder
	b.WriteString("서버로 보내지 않았습니다. 이 도구에 필요한 비밀값을 준비하십시오.")
	for _, p := range problems {
		b.WriteString("\n- " + p.Name + ": " + p.Hint)
	}
	return toolError(b.String())
}
