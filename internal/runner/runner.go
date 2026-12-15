package runner

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

// RunStreaming executes a command with context cancellation and streams merged stdout/stderr
// lines to onLine. It automatically applies the configured network proxy env (system/manual/direct)
// and redacts homeDir from logs.
func RunStreaming(ctx context.Context, name string, args []string, extraEnv []string, homeDir string, onLine func(string)) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	env, proxySummary := BuildExternalNetworkEnv(ctx, extraEnv)
	cmd.Env = env

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", err
	}

	if onLine != nil {
		onLine(RedactHome(FormatCommand(name, args), homeDir) + " [" + proxySummary + "]")
	}

	if err := cmd.Start(); err != nil {
		return "", err
	}

	var mu sync.Mutex
	var allLines []string
	emit := func(line string) {
		redacted := RedactHome(line, homeDir)
		mu.Lock()
		allLines = append(allLines, redacted)
		mu.Unlock()
		if onLine != nil {
			onLine(redacted)
		}
	}

	var wg sync.WaitGroup
	readPipe := func(r io.Reader) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for sc.Scan() {
			text := strings.TrimRight(sc.Text(), "\r")
			if strings.TrimSpace(text) != "" {
				emit(text)
			}
		}
	}
	wg.Add(2)
	go readPipe(stdout)
	go readPipe(stderr)

	wg.Wait()
	waitErr := cmd.Wait()
	return strings.Join(allLines, "\n"), waitErr
}

// FormatCommand renders a command and its arguments for display in the activity log.
func FormatCommand(name string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, quoteIfNeeded(name))
	for _, a := range args {
		parts = append(parts, quoteIfNeeded(a))
	}
	return strings.Join(parts, " ")
}

func quoteIfNeeded(s string) string {
	if strings.ContainsAny(s, " \t\"'") {
		return fmt.Sprintf("%q", s)
	}
	return s
}

// RedactHome replaces homeDir with ~ in logs and command outputs.
func RedactHome(s, homeDir string) string {
	if s == "" || homeDir == "" {
		return s
	}
	return strings.ReplaceAll(s, homeDir, "~")
}
