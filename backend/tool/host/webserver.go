package host

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"

	"strings"
	"time"
)

// WebServer identifies one service on the target host. Only the resource
// owner (SSH) or local administrator (MCP) supplies these locations.
type WebServer struct {
	Service string `json:"service_name"`
	Config  string `json:"config_path"`
	Access  string `json:"access_log"`
	Error   string `json:"error_log"`
	Stub    string `json:"stub_url"`
}

type WebQuery struct {
	Log   string `json:"log,omitempty"`
	Lines int    `json:"lines,omitempty"`
}

func (w WebServer) Validate() error {
	if !regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.@-]{0,99}$").MatchString(w.Service) {
		return errors.New("invalid service name")
	}
	for _, p := range []string{w.Config, w.Access, w.Error} {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p || strings.ContainsAny(p, "\r\n\x00") {
			return errors.New("absolute file paths required")
		}
	}
	if !strings.HasSuffix(w.Config, ".conf") || !strings.HasSuffix(w.Access, ".log") || !strings.HasSuffix(w.Error, ".log") {
		return errors.New("expected .conf or .log file")
	}
	if w.Stub != "" {
		u, err := url.Parse(w.Stub)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || (u.Hostname() != "127.0.0.1" && u.Hostname() != "::1" && u.Hostname() != "localhost") {
			return errors.New("stub_status requires a loopback HTTP(S) URL")
		}
	}
	return nil
}

func (w WebServer) command(name string, q WebQuery) ([]string, error) {
	switch name {
	case "health":
		return []string{"systemctl", "show", "--no-pager", "--property=LoadState,ActiveState,SubState,MainPID,ActiveEnterTimestamp", "--", w.Service}, nil
	case "config":
		return []string{"head", "-c", "65537", "--", w.Config}, nil
	case "logs":
		path := w.Error
		if q.Log == "access" {
			path = w.Access
		} else if q.Log != "" && q.Log != "error" {
			return nil, errors.New("invalid log selection")
		}
		if q.Lines == 0 {
			q.Lines = 50
		}
		if q.Lines < 1 || q.Lines > 200 {
			return nil, errors.New("log lines must be between 1 and 200")
		}
		return []string{"tail", "-c", "65537", "--", path}, nil
	case "stub_status":
		if w.Stub == "" {
			return nil, errors.New("stub_status is not configured")
		}
		return []string{"curl", "-q", "--globoff", "--noproxy", "*", "--max-time", "5", "--max-filesize", "4096", "--fail", "--silent", "--", w.Stub}, nil
	}
	return nil, errors.New("unsupported web server operation")
}

func (w WebServer) Read(ctx context.Context, sshInput *ConnectionInput, name string, q WebQuery) (map[string]any, error) {
	if err := w.Validate(); err != nil {
		return nil, err
	}
	if name == "stub_status" && w.Stub == "" {
		return map[string]any{"configured": false}, nil
	}
	args, err := w.command(name, q)
	if err != nil {
		return nil, err
	}
	timeout := 15 * time.Second
	if sshInput != nil && sshInput.TimeoutSeconds > 0 {
		timeout = time.Duration(min(60, sshInput.TimeoutSeconds)) * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var raw []byte
	if sshInput == nil {
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		pipe, e := cmd.StdoutPipe()
		if e != nil {
			return nil, e
		}
		if e = cmd.Start(); e != nil {
			return nil, e
		}
		raw, err = io.ReadAll(io.LimitReader(pipe, 65538))
		_ = pipe.Close()
		if e = cmd.Wait(); e != nil {
			return nil, errors.New("local web service inspection failed")
		}
	} else {
		in := *sshInput
		if in.Host == "" || strings.EqualFold(in.Host, "local") || in.Username == "" || in.KnownHosts == "" {
			return nil, errors.New("SSH target, user and known_hosts required")
		}
		if in.Port == 0 {
			in.Port = 22
		}
		src, _, e := openSSH(ctx, in, Target{Mode: "ssh", Host: in.Host, Port: in.Port, Username: in.Username})
		if e != nil {
			return nil, e
		}
		defer src.Close()
		for i := range args {
			args[i] = shellQuote(args[i])
		}
		remote := src.(*sshSource)
		stop := context.AfterFunc(ctx, func() { _ = remote.Close() })
		defer stop()
		raw, err = remote.run(ctx, strings.Join(args, " "), 65537)
	}
	if err != nil {
		return nil, errors.New("web service inspection failed")
	}
	return webOutput(name, q, raw)
}

var privateDirective = regexp.MustCompile("(?i)(authorization|cookie|password|passwd|secret|token|api[_-]?key|private.key|auth_basic_user_file|ssl_certificate_key|://[^/ ]+@|-----BEGIN|-----END)")

func webOutput(name string, q WebQuery, raw []byte) (map[string]any, error) {
	if name == "stub_status" {
		var active, accepts, handled, requests, reading, writing, waiting uint64
		n, err := fmt.Sscanf(string(raw), "Active connections: %d\nserver accepts handled requests\n%d %d %d\nReading: %d Writing: %d Waiting: %d", &active, &accepts, &handled, &requests, &reading, &writing, &waiting)
		if err != nil || n != 7 {
			return nil, errors.New("invalid stub_status response")
		}
		return map[string]any{"configured": true, "active": active, "accepts": accepts, "handled": handled, "requests": requests, "reading": reading, "writing": writing, "waiting": waiting}, nil
	}
	if name == "health" {
		result := map[string]any{}
		for _, line := range strings.Split(string(raw), "\n") {
			key, value, ok := strings.Cut(line, "=")
			if ok {
				result[key] = value
			}
		}
		if result["LoadState"] != "loaded" || result["ActiveState"] == nil {
			return nil, errors.New("service unit unavailable")
		}
		return result, nil
	}
	truncated := len(raw) > 65536
	if truncated && name == "config" {
		raw = raw[:65536]
	}
	lines := strings.Split(string(bytes.TrimRight(raw, "\n")), "\n")
	if name == "logs" {
		if q.Lines == 0 {
			q.Lines = 50
		}
		if truncated && len(lines) > 0 {
			lines = lines[1:]
		}
		if len(lines) > q.Lines {
			lines = lines[len(lines)-q.Lines:]
			truncated = true
		}
	}
	pem := false
	for i, line := range lines {
		if strings.Contains(line, "-----BEGIN") {
			pem = true
		}
		if pem || privateDirective.MatchString(line) {
			lines[i] = "[redacted]"
		}
		if strings.Contains(line, "-----END") {
			pem = false
		}
	}
	return map[string]any{"content": strings.Join(lines, "\n"), "truncated": truncated}, nil
}
