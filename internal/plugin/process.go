package plugin

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	maxConcurrentProcesses = 6
	maxProcessStderrBytes  = 256 * 1024
	maxProcessStdoutLine   = 4 * 1024 * 1024
)

var safeEnvKeys = []string{
	"PATH", "PATHEXT", "SYSTEMROOT", "WINDIR",
	"TEMP", "TMP", "TMPDIR",
	"HOME", "USERPROFILE", "HOMEDRIVE", "HOMEPATH",
	"APPDATA", "LOCALAPPDATA", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME",
	"LANG", "LC_ALL", "LC_CTYPE",
	"SSL_CERT_FILE", "SSL_CERT_DIR",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY",
	"http_proxy", "https_proxy", "no_proxy",
}

// CanonicalProcessTargets deduplicates manifest permissions.process patterns into clean user-facing grant targets.
// For example, ["ffmpeg", "/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg"] collapses to ["ffmpeg"].
func CanonicalProcessTargets(declared []string) []string {
	if len(declared) == 0 {
		return nil
	}
	bareNames := map[string]bool{}
	for _, raw := range declared {
		p := strings.TrimSpace(strings.ReplaceAll(raw, `\`, `/`))
		if p == "" {
			continue
		}
		if !strings.Contains(p, "/") {
			bareNames[strings.ToLower(strings.TrimSuffix(p, ".exe"))] = true
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, raw := range declared {
		p := strings.TrimSpace(strings.ReplaceAll(raw, `\`, `/`))
		if p == "" {
			continue
		}
		target := p
		if strings.HasPrefix(p, "/") {
			base := strings.ToLower(strings.TrimSuffix(path.Base(p), ".exe"))
			if bareNames[base] {
				target = base
			}
		}
		key := strings.ToLower(target)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, target)
	}
	return out
}

// CheckProcessAvailable reports whether a declared executable target is resolvable on the host machine.
func CheckProcessAvailable(pluginDir, target string) (string, bool) {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" || isBlockedShellCommand(trimmed) {
		return "", false
	}
	slashed := strings.ReplaceAll(trimmed, `\`, `/`)
	if !strings.Contains(slashed, "/") {
		found, err := exec.LookPath(trimmed)
		if err != nil {
			return "", false
		}
		return found, true
	}
	if strings.HasPrefix(slashed, "/") {
		info, err := os.Stat(trimmed)
		if err != nil || info.IsDir() {
			return "", false
		}
		return trimmed, true
	}
	if pluginDir == "" || strings.ContainsAny(slashed, "*?[") {
		return "", false
	}
	resolved, err := ResolveContainedPath(pluginDir, slashed)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(resolved)
	if err != nil || info.IsDir() {
		return "", false
	}
	return resolved, true
}

// ProcessManager enforces manifest allowlists, user explicit grants, shell denylists,
// bounded concurrency, and clean lifecycle teardown for plugin-spawned child processes.
type ProcessManager struct {
	pluginDir string
	dataDir   string
	declared  []string

	mu            sync.RWMutex
	grants        []string
	active        map[*managedProcess]struct{}
	loopbackHosts map[string]int
	closed        bool
}

func newProcessManager(pluginDir, dataDir string, declared, grants []string) *ProcessManager {
	return &ProcessManager{
		pluginDir:     filepath.Clean(pluginDir),
		dataDir:       filepath.Clean(dataDir),
		declared:      slices.Clone(declared),
		grants:        slices.Clone(grants),
		active:        map[*managedProcess]struct{}{},
		loopbackHosts: map[string]int{},
	}
}

func (pm *ProcessManager) SetGrants(grants []string) {
	pm.mu.Lock()
	pm.grants = slices.Clone(grants)
	pm.mu.Unlock()
}

func (pm *ProcessManager) IsPluginLoopbackHost(hostPort string) bool {
	if hostPort == "" {
		return false
	}
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	return pm.loopbackHosts[strings.ToLower(strings.TrimSpace(hostPort))] > 0
}

func (pm *ProcessManager) CloseAll() {
	pm.mu.Lock()
	pm.closed = true
	list := make([]*managedProcess, 0, len(pm.active))
	for p := range pm.active {
		list = append(list, p)
	}
	pm.mu.Unlock()
	for _, p := range list {
		p.Kill()
	}
}

func (pm *ProcessManager) Spawn(command string, args []string) (*managedProcess, error) {
	cmdStr := strings.TrimSpace(command)
	if cmdStr == "" {
		return nil, errors.New("process command is empty")
	}
	if strings.ContainsAny(cmdStr, "\x00\r\n") {
		return nil, errors.New("process command contains invalid characters")
	}
	if isBlockedShellCommand(cmdStr) {
		return nil, fmt.Errorf("process execution not allowed: 禁止插件调用系统 Shell 或脚本宿主 %q", cmdStr)
	}
	for _, a := range args {
		if strings.ContainsRune(a, 0) {
			return nil, errors.New("process argument contains NUL byte")
		}
	}

	pm.mu.Lock()
	if pm.closed {
		pm.mu.Unlock()
		return nil, errPluginClosed
	}
	if !pm.matchesDeclaredLocked(cmdStr) {
		pm.mu.Unlock()
		return nil, fmt.Errorf("process execution not allowed: 程序 %q 未在插件 manifest permissions.process 白名单中声明", cmdStr)
	}
	if !pm.matchesGrantLocked(cmdStr) {
		pm.mu.Unlock()
		return nil, fmt.Errorf("process execution not allowed: 请先在插件详情中授权允许运行外部程序 %q", canonicalCmdLabel(cmdStr))
	}
	if len(pm.active) >= maxConcurrentProcesses {
		pm.mu.Unlock()
		return nil, fmt.Errorf("插件同时运行的子进程数量已达上限（%d）", maxConcurrentProcesses)
	}
	pm.mu.Unlock()

	resolved, err := pm.resolveBinary(cmdStr)
	if err != nil {
		return nil, err
	}
	if isBlockedShellCommand(resolved) {
		return nil, fmt.Errorf("process execution not allowed: 解析目标 %q 为受禁用的系统 Shell", filepath.Base(resolved))
	}
	if err := os.MkdirAll(pm.dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建插件工作目录失败：%w", err)
	}

	procCtx, procCancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(procCtx, resolved, args...)
	cmd.Dir = pm.dataDir
	cmd.Env = sanitizedProcessEnv()
	configureSubprocess(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		procCancel()
		return nil, fmt.Errorf("创建子进程 stdin 管道失败：%w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		procCancel()
		return nil, fmt.Errorf("创建子进程 stdout 管道失败：%w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		procCancel()
		return nil, fmt.Errorf("创建子进程 stderr 管道失败：%w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		procCancel()
		return nil, fmt.Errorf("启动外部程序 %q 失败：%w", cmdStr, err)
	}

	loopHosts := extractLoopbackHosts(args)
	mp := &managedProcess{
		mgr:        pm,
		cmd:        cmd,
		pid:        cmd.Process.Pid,
		cancel:     procCancel,
		stdin:      stdin,
		lines:      make(chan procLine, 32),
		waitDone:   make(chan struct{}),
		stderrDone: make(chan struct{}),
		stdoutDone: make(chan struct{}),
		loopHosts:  loopHosts,
	}

	pm.mu.Lock()
	if pm.closed {
		pm.mu.Unlock()
		mp.Kill()
		return nil, errPluginClosed
	}
	pm.active[mp] = struct{}{}
	for _, h := range loopHosts {
		pm.loopbackHosts[h]++
	}
	pm.mu.Unlock()

	go mp.pumpStdout(stdout)
	go mp.pumpStderr(stderr)
	go mp.waitLoop()
	return mp, nil
}

func (pm *ProcessManager) unregister(mp *managedProcess) {
	pm.mu.Lock()
	if _, ok := pm.active[mp]; ok {
		delete(pm.active, mp)
		for _, h := range mp.loopHosts {
			if pm.loopbackHosts[h] <= 1 {
				delete(pm.loopbackHosts, h)
			} else {
				pm.loopbackHosts[h]--
			}
		}
	}
	pm.mu.Unlock()
}

func (pm *ProcessManager) matchesDeclaredLocked(cmd string) bool {
	slashed := strings.ReplaceAll(cmd, `\`, `/`)
	for _, pat := range pm.declared {
		if processPatternMatches(pat, slashed) {
			return true
		}
	}
	return false
}

func (pm *ProcessManager) matchesGrantLocked(cmd string) bool {
	if len(pm.grants) == 0 {
		return false
	}
	slashed := strings.ReplaceAll(cmd, `\`, `/`)
	baseNoExt := strings.ToLower(strings.TrimSuffix(path.Base(slashed), ".exe"))
	for _, grant := range pm.grants {
		g := strings.TrimSpace(strings.ReplaceAll(grant, `\`, `/`))
		if g == "" {
			continue
		}
		if processPatternMatches(g, slashed) {
			return true
		}
		// Granting bare "ffmpeg" authorizes manifest-declared absolute paths for the same binary
		// (e.g. "/opt/homebrew/bin/ffmpeg") once matchesDeclaredLocked has already passed.
		if !strings.Contains(g, "/") {
			gNoExt := strings.ToLower(strings.TrimSuffix(g, ".exe"))
			if gNoExt == baseNoExt {
				return true
			}
		}
	}
	return false
}

func processPatternMatches(pattern, cmdSlashed string) bool {
	pat := strings.TrimSpace(strings.ReplaceAll(pattern, `\`, `/`))
	if pat == "" || cmdSlashed == "" {
		return false
	}
	if pat == cmdSlashed {
		return true
	}
	if !strings.Contains(pat, "/") && !strings.Contains(cmdSlashed, "/") {
		p := strings.ToLower(strings.TrimSuffix(pat, ".exe"))
		c := strings.ToLower(strings.TrimSuffix(cmdSlashed, ".exe"))
		if runtime.GOOS == "windows" {
			return p == c
		}
		return pat == cmdSlashed
	}
	if strings.ContainsAny(pat, "*?[") {
		matched, err := path.Match(pat, cmdSlashed)
		return err == nil && matched
	}
	return false
}

func (pm *ProcessManager) resolveBinary(cmd string) (string, error) {
	slashed := strings.ReplaceAll(cmd, `\`, `/`)
	if !strings.Contains(slashed, "/") {
		found, err := exec.LookPath(cmd)
		if err != nil {
			return "", fmt.Errorf("未在系统 PATH 中找到程序 %q（请先安装该工具并重启应用）", cmd)
		}
		return found, nil
	}
	if strings.HasPrefix(slashed, "/") {
		info, err := os.Stat(cmd)
		if err != nil || info.IsDir() {
			return "", fmt.Errorf("外部程序路径 %q 不存在或不可执行", cmd)
		}
		return cmd, nil
	}
	resolved, err := ResolveContainedPath(pm.pluginDir, slashed)
	if err != nil {
		return "", fmt.Errorf("插件内程序路径 %q 非法：%w", cmd, err)
	}
	info, err := os.Stat(resolved)
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("插件内程序 %q 不存在", cmd)
	}
	return resolved, nil
}

func canonicalCmdLabel(cmd string) string {
	slashed := strings.ReplaceAll(strings.TrimSpace(cmd), `\`, `/`)
	if strings.HasPrefix(slashed, "/") {
		return path.Base(slashed)
	}
	return slashed
}

func sanitizedProcessEnv() []string {
	out := make([]string, 0, len(safeEnvKeys))
	for _, k := range safeEnvKeys {
		if v, ok := os.LookupEnv(k); ok && v != "" {
			out = append(out, k+"="+v)
		}
	}
	return out
}

func extractLoopbackHosts(args []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, arg := range args {
		if !strings.Contains(arg, "://") {
			continue
		}
		u, err := url.Parse(strings.TrimSpace(arg))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		h := strings.ToLower(u.Hostname())
		if h != "127.0.0.1" && h != "localhost" {
			continue
		}
		p := u.Port()
		portNum, err := strconv.Atoi(p)
		if err != nil || portNum < 1024 || portNum > 65535 {
			continue
		}
		hp := "127.0.0.1:" + p
		if !seen[hp] {
			seen[hp] = true
			out = append(out, hp)
		}
		if h == "localhost" {
			lh := "localhost:" + p
			if !seen[lh] {
				seen[lh] = true
				out = append(out, lh)
			}
		}
	}
	return out
}

type procLine struct {
	text string
	eof  bool
}

type managedProcess struct {
	mgr       *ProcessManager
	cmd       *exec.Cmd
	pid       int
	cancel    context.CancelFunc
	loopHosts []string

	stdinMu     sync.Mutex
	stdin       io.WriteCloser
	stdinClosed bool

	lines      chan procLine
	stdoutDone chan struct{}
	stderrDone chan struct{}
	waitDone   chan struct{}

	stderrMu  sync.Mutex
	stderrBuf bytes.Buffer

	exitMu   sync.Mutex
	exitCode int

	killOnce sync.Once
}

func (p *managedProcess) PID() int { return p.pid }

func (p *managedProcess) Write(text string) error {
	p.stdinMu.Lock()
	defer p.stdinMu.Unlock()
	if p.stdinClosed || p.stdin == nil {
		return errors.New("stdin is already closed")
	}
	_, err := io.WriteString(p.stdin, text)
	return err
}

func (p *managedProcess) CloseStdin() {
	p.stdinMu.Lock()
	defer p.stdinMu.Unlock()
	if !p.stdinClosed && p.stdin != nil {
		p.stdinClosed = true
		_ = p.stdin.Close()
	}
}

func (p *managedProcess) Kill() {
	p.killOnce.Do(func() {
		p.CloseStdin()
		p.cancel()
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
	})
}

func (p *managedProcess) ErrorOutput() string {
	p.stderrMu.Lock()
	defer p.stderrMu.Unlock()
	return RedactText(p.stderrBuf.String())
}

func (p *managedProcess) ExitCode() int {
	<-p.waitDone
	p.exitMu.Lock()
	defer p.exitMu.Unlock()
	return p.exitCode
}

func (p *managedProcess) pumpStdout(r io.ReadCloser) {
	defer close(p.stdoutDone)
	defer close(p.lines)
	defer func() { _ = r.Close() }()

	br := bufio.NewReaderSize(r, 16*1024)
	for {
		line, err := readBoundedLine(br, maxProcessStdoutLine)
		if len(line) > 0 || err == nil {
			trimmed := strings.TrimRight(line, "\r\n")
			p.lines <- procLine{text: trimmed}
		}
		if err != nil {
			return
		}
	}
}

func readBoundedLine(br *bufio.Reader, limit int) (string, error) {
	var buf bytes.Buffer
	for {
		chunk, isPrefix, err := br.ReadLine()
		if len(chunk) > 0 {
			remain := limit - buf.Len()
			if remain > 0 {
				if len(chunk) > remain {
					buf.Write(chunk[:remain])
				} else {
					buf.Write(chunk)
				}
			}
		}
		if err != nil {
			return buf.String(), err
		}
		if !isPrefix {
			return buf.String(), nil
		}
	}
}

func (p *managedProcess) pumpStderr(r io.ReadCloser) {
	defer close(p.stderrDone)
	defer func() { _ = r.Close() }()
	var chunk [4096]byte
	for {
		n, err := r.Read(chunk[:])
		if n > 0 {
			p.stderrMu.Lock()
			if p.stderrBuf.Len()+n > maxProcessStderrBytes {
				// Keep the most recent stderr tail so long-running ffmpeg processes never grow unboundedly.
				keep := maxProcessStderrBytes / 2
				cur := p.stderrBuf.Bytes()
				if len(cur) > keep {
					cur = cur[len(cur)-keep:]
				}
				tail := append([]byte(nil), cur...)
				p.stderrBuf.Reset()
				p.stderrBuf.Write(tail)
			}
			p.stderrBuf.Write(chunk[:n])
			p.stderrMu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (p *managedProcess) waitLoop() {
	defer close(p.waitDone)
	defer p.mgr.unregister(p)
	defer p.cancel()

	<-p.stdoutDone
	<-p.stderrDone
	err := p.cmd.Wait()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			code = -1
		}
	}
	p.exitMu.Lock()
	p.exitCode = code
	p.exitMu.Unlock()
}
