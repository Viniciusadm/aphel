package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

var input = bufio.NewReader(os.Stdin)

func Interactive() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

func ReadLine() (string, error) {
	line, err := input.ReadString('\n')
	if err == io.EOF {
		err = nil
	}
	return strings.TrimRight(line, "\r\n"), err
}

func ReadPassword(prompt string) (string, error) {
	if !Interactive() {
		return ReadLine()
	}
	fmt.Fprint(os.Stderr, prompt)
	defer fmt.Fprintln(os.Stderr)
	written, err := term.ReadPassword(int(os.Stdin.Fd()))
	return string(written), err
}
