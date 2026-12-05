package transformer

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Formatter formats written files, after the PHP Formatter. files are
// absolute paths.
type Formatter interface {
	Format(ctx context.Context, files []string) error
}

// FormatterFunc adapts a function to a [Formatter].
type FormatterFunc func(ctx context.Context, files []string) error

// Format implements [Formatter].
func (f FormatterFunc) Format(ctx context.Context, files []string) error { return f(ctx, files) }

// CommandFormatter formats files by running a command with the files'
// paths appended.
type CommandFormatter struct {
	// Command is the program and its arguments.
	Command []string
	// Dir is the directory the command runs in. Empty means the current
	// directory.
	Dir string
}

// Format implements [Formatter].
func (f CommandFormatter) Format(ctx context.Context, files []string) error {
	if len(files) == 0 || len(f.Command) == 0 {
		return nil
	}
	args := append(append([]string{}, f.Command[1:]...), files...)
	cmd := exec.CommandContext(ctx, f.Command[0], args...)
	cmd.Dir = f.Dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("typescript: %s: %w: %s", strings.Join(f.Command, " "), err, strings.TrimSpace(out.String()))
	}

	return nil
}

// PrettierFormatter returns a formatter that runs
// npx --yes prettier --write, as the PHP PrettierFormatter does.
func PrettierFormatter() CommandFormatter {
	return CommandFormatter{Command: []string{"npx", "--yes", "prettier", "--write"}}
}

// EslintFormatter returns a formatter that runs
// npx --yes eslint --fix --no-ignore, as the PHP EslintFormatter does.
func EslintFormatter() CommandFormatter {
	return CommandFormatter{Command: []string{"npx", "--yes", "eslint", "--fix", "--no-ignore"}}
}
