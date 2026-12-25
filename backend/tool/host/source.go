package host

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type source interface {
	ReadFile(context.Context, string) ([]byte, error)
	ReadDir(context.Context, string) ([]string, error)
	ReadLink(context.Context, string) (string, error)
	StatFS(context.Context, string) (fsStat, error)
	Close() error
}

type fsStat struct{ Total, Free, Available uint64 }

type localSource struct{}

func (localSource) ReadFile(_ context.Context, path string) ([]byte, error) { return os.ReadFile(path) }
func (localSource) ReadDir(_ context.Context, path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		paths = append(paths, filepath.Join(path, entry.Name()))
	}
	return paths, nil
}
func (localSource) ReadLink(_ context.Context, path string) (string, error) { return os.Readlink(path) }
func (localSource) StatFS(_ context.Context, path string) (fsStat, error) {
	var stat syscallStatfs
	if err := statfs(path, &stat); err != nil {
		return fsStat{}, err
	}
	return fsStat{Total: stat.blocks * uint64(stat.blockSize), Free: stat.bfree * uint64(stat.blockSize), Available: stat.bavail * uint64(stat.blockSize)}, nil
}
func (localSource) Close() error { return nil }

// The tiny wrapper keeps source.go independent of platform-specific syscall
// fields while retaining Linux statfs semantics in statfs_linux.go.
type syscallStatfs struct{ blocks, bfree, bavail, blockSize uint64 }

type sshSource struct{ client *ssh.Client }

const batchFileBegin = "__OPSK_FILE_BEGIN__"
const batchFileEnd = "__OPSK_FILE_END__"

// ReadFiles batches small, read-only procfs files into one SSH channel. A
// remote command per file is noticeably expensive on high-latency links.
func (s *sshSource) ReadFiles(ctx context.Context, paths []string) (map[string][]byte, error) {
	if len(paths) == 0 {
		return map[string][]byte{}, nil
	}
	var command strings.Builder
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		command.WriteString("if [ -r ")
		command.WriteString(shellQuote(path))
		command.WriteString(" ]; then printf '")
		command.WriteString(batchFileBegin)
		command.WriteString("%s\\n' ")
		command.WriteString(shellQuote(path))
		command.WriteString("; cat -- ")
		command.WriteString(shellQuote(path))
		command.WriteString("; printf '\\n")
		command.WriteString(batchFileEnd)
		command.WriteString("\\n'; fi\n")
	}
	raw, err := s.run(ctx, command.String(), 8<<20)
	if err != nil {
		return nil, err
	}
	return parseBatchFiles(raw), nil
}

func parseBatchFiles(raw []byte) map[string][]byte {
	files := make(map[string][]byte)
	remaining := string(raw)
	for {
		begin := strings.Index(remaining, batchFileBegin)
		if begin < 0 {
			break
		}
		remaining = remaining[begin+len(batchFileBegin):]
		lineEnd := strings.IndexByte(remaining, '\n')
		if lineEnd < 0 {
			break
		}
		path := strings.TrimSpace(remaining[:lineEnd])
		remaining = remaining[lineEnd+1:]
		end := strings.Index(remaining, batchFileEnd)
		if end < 0 {
			break
		}
		value := remaining[:end]
		value = strings.TrimPrefix(value, "\n")
		value = strings.TrimSuffix(value, "\n")
		files[path] = []byte(value)
		remaining = remaining[end+len(batchFileEnd):]
	}
	return files
}

const (
	remoteProcessBegin = "__OPSK_PROCESS_BEGIN__"
	remoteProcessEnd   = "__OPSK_PROCESS_END__"
	remoteFSBegin      = "__OPSK_FS_BEGIN__"
	remoteFSEnd        = "__OPSK_FS_END__"
)

func (s *sshSource) ReadSnapshot(ctx context.Context, paths []string) (remoteSnapshot, error) {
	var command strings.Builder
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		command.WriteString("if [ -r ")
		command.WriteString(shellQuote(path))
		command.WriteString(" ]; then printf '")
		command.WriteString(batchFileBegin)
		command.WriteString("%s\\n' ")
		command.WriteString(shellQuote(path))
		command.WriteString("; cat -- ")
		command.WriteString(shellQuote(path))
		command.WriteString("; printf '\\n")
		command.WriteString(batchFileEnd)
		command.WriteString("\\n'; fi\n")
	}
	command.WriteString("printf '")
	command.WriteString(remoteProcessBegin)
	command.WriteString("\\n'; ps -eo state= --no-headers; printf '\\n")
	command.WriteString(remoteProcessEnd)
	command.WriteString("\\n'; printf '")
	command.WriteString(remoteFSBegin)
	command.WriteString("\\n'; stat -f -c '%S %b %f %a' -- /; printf '\\n")
	command.WriteString(remoteFSEnd)
	command.WriteString("\\n'\n")
	raw, err := s.run(ctx, command.String(), 8<<20)
	if err != nil {
		return remoteSnapshot{}, err
	}
	files := parseBatchFiles(raw)
	processRaw, processOK := parseSection(raw, remoteProcessBegin, remoteProcessEnd)
	fsRaw, fsOK := parseSection(raw, remoteFSBegin, remoteFSEnd)
	var snapshot remoteSnapshot
	snapshot.files = files
	if processOK {
		snapshot.proc, snapshot.procOK = parseProcessSummary(string(processRaw))
	}
	if fsOK {
		snapshot.fs, snapshot.fsOK = parseFSStat(string(fsRaw))
	}
	return snapshot, nil
}

func parseSection(raw []byte, begin, end string) ([]byte, bool) {
	value := string(raw)
	start := strings.Index(value, begin)
	if start < 0 {
		return nil, false
	}
	value = value[start+len(begin):]
	if newline := strings.IndexByte(value, '\n'); newline >= 0 {
		value = value[newline+1:]
	} else {
		return nil, false
	}
	stop := strings.Index(value, end)
	if stop < 0 {
		return nil, false
	}
	return []byte(strings.TrimSuffix(strings.TrimSuffix(value[:stop], "\n"), "\r")), true
}

func parseProcessSummary(raw string) (ProcessSummary, bool) {
	var summary ProcessSummary
	for _, state := range strings.Fields(raw) {
		summary.Total++
		switch state[:1] {
		case "R":
			summary.Running++
		case "T":
			summary.Stopped++
		case "Z":
			summary.Zombie++
		default:
			summary.Sleeping++
		}
	}
	return summary, summary.Total > 0
}

func parseFSStat(raw string) (fsStat, bool) {
	fields := strings.Fields(raw)
	if len(fields) != 4 {
		return fsStat{}, false
	}
	values := make([]uint64, 4)
	for i, field := range fields {
		value, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return fsStat{}, false
		}
		values[i] = value
	}
	return fsStat{Total: values[0] * values[1], Free: values[0] * values[2], Available: values[0] * values[3]}, true
}

func (s *sshSource) ProcessSummary(ctx context.Context) (ProcessSummary, error) {
	output, err := s.run(ctx, "ps -eo state= --no-headers", 1<<20)
	if err != nil {
		return ProcessSummary{}, err
	}
	summary, ok := parseProcessSummary(string(output))
	if !ok {
		return ProcessSummary{}, errors.New("invalid remote process summary")
	}
	return summary, nil
}

func (s *sshSource) ReadProcesses(ctx context.Context, pid int) ([]byte, error) {
	command := "ps -eo pid=,ppid=,state=,uid=,nlwp=,rss=,vsz=,etimes=,pcpu=,time=,comm=,args= --no-headers"
	if pid > 0 {
		command = fmt.Sprintf("ps -p %d -o pid=,ppid=,state=,uid=,nlwp=,rss=,vsz=,etimes=,pcpu=,time=,comm=,args= --no-headers", pid)
	}
	return s.run(ctx, command, MaxReadBytes)
}

func (s *sshSource) ReadProcessExtras(ctx context.Context, pids []int) (map[int]processExtras, error) {
	var command strings.Builder
	for _, pid := range pids {
		if pid <= 0 {
			continue
		}
		command.WriteString(fmt.Sprintf("printf '%s\\t%d\\t%%s\\t%%s\\t%%s\\t%%s\\t%%s\\t%%s\\n' ", processExtraMarker, pid))
		command.WriteString("\"$(readlink -- /proc/")
		command.WriteString(strconv.Itoa(pid))
		command.WriteString("/exe 2>/dev/null || true)\" ")
		command.WriteString("\"$(readlink -- /proc/")
		command.WriteString(strconv.Itoa(pid))
		command.WriteString("/cwd 2>/dev/null || true)\" ")
		command.WriteString("\"$(readlink -- /proc/")
		command.WriteString(strconv.Itoa(pid))
		command.WriteString("/root 2>/dev/null || true)\" ")
		command.WriteString("\"$(find /proc/")
		command.WriteString(strconv.Itoa(pid))
		command.WriteString("/fd -mindepth 1 -maxdepth 1 -type l 2>/dev/null | wc -l)\" ")
		command.WriteString("\"$(awk '$1 == \\\"read_bytes:\\\" {print $2}' /proc/")
		command.WriteString(strconv.Itoa(pid))
		command.WriteString("/io 2>/dev/null || true)\" ")
		command.WriteString("\"$(awk '$1 == \\\"write_bytes:\\\" {print $2}' /proc/")
		command.WriteString(strconv.Itoa(pid))
		command.WriteString("/io 2>/dev/null || true)\"\n")
	}
	raw, err := s.run(ctx, command.String(), MaxReadBytes)
	if err != nil {
		return nil, err
	}
	return parseProcessExtras(raw), nil
}

const processExtraMarker = "__OPSK_PROCESS_EXTRA__"

func parseProcessExtras(raw []byte) map[int]processExtras {
	result := make(map[int]processExtras)
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if !strings.HasPrefix(line, processExtraMarker+"\t") {
			continue
		}
		fields := strings.SplitN(strings.TrimPrefix(line, processExtraMarker+"\t"), "\t", 7)
		if len(fields) != 7 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		result[pid] = processExtras{Executable: fields[1], CWD: fields[2], Root: fields[3], FileDescriptors: parseIntField(fields[4]), ReadBytes: parseUintField(fields[5]), WriteBytes: parseUintField(fields[6])}
	}
	return result
}

func (s *sshSource) ReadFile(ctx context.Context, path string) ([]byte, error) {
	return s.run(ctx, "cat -- "+shellQuote(path), MaxReadBytes)
}
func (s *sshSource) ReadDir(ctx context.Context, path string) ([]string, error) {
	output, err := s.run(ctx, "find -- "+shellQuote(path)+" -mindepth 1 -maxdepth 1 -printf '%f\\n'", 1<<20)
	if err != nil {
		return nil, err
	}
	items := make([]string, 0)
	for _, line := range strings.Split(string(output), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			items = append(items, filepath.Join(path, line))
		}
	}
	return items, nil
}
func (s *sshSource) ReadLink(ctx context.Context, path string) (string, error) {
	output, err := s.run(ctx, "readlink -- "+shellQuote(path), 16<<10)
	return strings.TrimSpace(string(output)), err
}
func (s *sshSource) StatFS(ctx context.Context, path string) (fsStat, error) {
	output, err := s.run(ctx, "stat -f -c '%S %b %f %a' -- "+shellQuote(path), 1024)
	if err != nil {
		return fsStat{}, err
	}
	value, ok := parseFSStat(string(output))
	if !ok {
		return fsStat{}, errors.New("invalid remote filesystem statistics")
	}
	return value, nil
}
func (s *sshSource) Close() error {
	if s == nil || s.client == nil {
		return nil
	}
	return s.client.Close()
}
func (s *sshSource) run(ctx context.Context, command string, limit int64) ([]byte, error) {
	if s == nil || s.client == nil {
		return nil, ErrSSHUnavailable
	}
	session, err := s.client.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()
	var output bytes.Buffer
	session.Stdout = &output
	if err := session.Start(command); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	select {
	case <-ctx.Done():
		_ = session.Signal(ssh.SIGKILL)
		return nil, ctx.Err()
	case err := <-done:
		if err != nil {
			return nil, err
		}
	}
	if int64(output.Len()) > limit {
		return nil, fmt.Errorf("remote response exceeds %d bytes", limit)
	}
	return output.Bytes(), nil
}

func openSource(ctx context.Context, input ConnectionInput) (source, Target, error) {
	input, target, err := resolveInput(input)
	if err != nil {
		return nil, Target{}, err
	}
	if target.Mode == "local" {
		return localSource{}, target, nil
	}
	return openSSH(ctx, input, target)
}
func openSSH(ctx context.Context, input ConnectionInput, target Target) (source, Target, error) {
	connectCtx, cancel := timeoutContext(ctx, input)
	defer cancel()
	clientConfig, cleanup, err := sshConfig(input)
	if err != nil {
		return nil, Target{}, err
	}
	address := net.JoinHostPort(input.Host, strconv.Itoa(input.Port))
	client, err := (&net.Dialer{}).DialContext(connectCtx, "tcp", address)
	if err != nil {
		cleanup()
		return nil, Target{}, fmt.Errorf("dial SSH host: %w", err)
	}
	defer cleanup()
	if deadline, ok := connectCtx.Deadline(); ok {
		_ = client.SetDeadline(deadline)
	}
	conn, chans, requests, err := ssh.NewClientConn(client, address, clientConfig)
	if err != nil {
		_ = client.Close()
		return nil, Target{}, fmt.Errorf("SSH handshake: %w", err)
	}
	_ = client.SetDeadline(time.Time{})
	sshClient := ssh.NewClient(conn, chans, requests)
	return &sshSource{client: sshClient}, target, nil
}

func sshConfig(input ConnectionInput) (*ssh.ClientConfig, func(), error) {
	var auth ssh.AuthMethod
	switch input.AuthMethod {
	case "password":
		auth = ssh.Password(input.Password)
	case "key":
		key, err := privateKeyBytes(input.PrivateKey)
		if err != nil {
			return nil, func() {}, err
		}
		var signer ssh.Signer
		if input.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(key, []byte(input.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(key)
		}
		if err != nil {
			return nil, func() {}, fmt.Errorf("parse SSH private key: %w", err)
		}
		auth = ssh.PublicKeys(signer)
	default:
		return nil, func() {}, fmt.Errorf("%w: unsupported auth method", ErrInvalidArgument)
	}
	hostKeyCallback, cleanup, err := knownHostsCallback(input.KnownHosts)
	if err != nil {
		return nil, func() {}, err
	}
	return &ssh.ClientConfig{User: input.Username, Auth: []ssh.AuthMethod{auth}, HostKeyCallback: hostKeyCallback, Timeout: time.Duration(input.TimeoutSeconds) * time.Second}, cleanup, nil
}

func privateKeyBytes(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("%w: private_key is empty", ErrInvalidArgument)
	}
	if obviousPath(raw) {
		return nil, fmt.Errorf("%w: private_key must be file content, not a path", ErrInvalidArgument)
	}
	if bytes.Contains([]byte(raw), []byte("PRIVATE KEY")) {
		return []byte(raw), nil
	}
	if decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(raw), "")); err == nil && bytes.Contains(decoded, []byte("PRIVATE KEY")) {
		return decoded, nil
	}
	return nil, fmt.Errorf("%w: private_key must be PEM or Base64 encoded private key content", ErrInvalidArgument)
}

func knownHostsCallback(raw string) (ssh.HostKeyCallback, func(), error) {
	raw = strings.TrimSpace(raw)
	provided := raw != ""
	if raw == "" {
		// known_hosts is optional for Direct resources. An explicitly supplied
		// file is always verified; an empty value keeps compatibility with SSH
		// targets that do not have a managed host-key inventory.
		return ssh.InsecureIgnoreHostKey(), func() {}, nil
	}
	if provided && looksLikePath(raw) {
		return nil, func() {}, fmt.Errorf("%w: known_hosts must be file content, not a path", ErrInvalidArgument)
	}
	path := raw
	cleanup := func() {}
	if provided {
		file, err := os.CreateTemp("", "opsseek-host-known-hosts-")
		if err != nil {
			return nil, func() {}, err
		}
		path = file.Name()
		cleanup = func() { _ = os.Remove(path) }
		if err := file.Chmod(0o600); err != nil {
			file.Close()
			cleanup()
			return nil, func() {}, err
		}
		if _, err := file.WriteString(raw + "\n"); err != nil {
			file.Close()
			cleanup()
			return nil, func() {}, err
		}
		if err := file.Close(); err != nil {
			cleanup()
			return nil, func() {}, err
		}
	}
	callback, err := knownhosts.New(path)
	if err != nil {
		cleanup()
		return nil, func() {}, fmt.Errorf("load known_hosts: %w", err)
	}
	return callback, cleanup, nil
}

func looksLikePath(value string) bool {
	return obviousPath(value) || !strings.ContainsAny(value, " \t\r\n")
}

func obviousPath(value string) bool {
	if filepath.IsAbs(value) || strings.HasPrefix(value, "~/") || strings.HasPrefix(value, "./") || strings.HasPrefix(value, "../") {
		return true
	}
	if len(value) >= 3 && value[1] == ':' && (value[2] == '\\' || value[2] == '/') {
		return true
	}
	if info, err := os.Stat(value); err == nil && !info.IsDir() {
		return true
	}
	return false
}

func lookupUser(uid uint64, passwd []byte) string {
	for _, line := range strings.Split(string(passwd), "\n") {
		fields := strings.SplitN(line, ":", 4)
		if len(fields) >= 3 && fields[2] == strconv.FormatUint(uid, 10) {
			return fields[0]
		}
	}
	if current, err := user.LookupId(strconv.FormatUint(uid, 10)); err == nil {
		return current.Username
	}
	return ""
}

func readLimited(ctx context.Context, src source, path string) ([]byte, error) {
	data, err := src.ReadFile(ctx, path)
	if err != nil {
		return nil, err
	}
	if len(data) > MaxReadBytes {
		return data[:MaxReadBytes], fmt.Errorf("response exceeds %d bytes", MaxReadBytes)
	}
	return data, nil
}

func parseUintField(value string) uint64 {
	parsed, _ := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	return parsed
}
func parseIntField(value string) int {
	parsed, _ := strconv.Atoi(strings.TrimSpace(value))
	return parsed
}
func contextOrBackground(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}
