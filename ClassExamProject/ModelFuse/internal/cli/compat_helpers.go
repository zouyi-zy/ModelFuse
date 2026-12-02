package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

var stdin = func() *bufio.Reader { return bufio.NewReader(os.Stdin) }

func secret(what, prompt string, _ bool) (string, error) {
	if prompt != "" {
		fmt.Fprint(os.Stderr, prompt+": ")
	}
	line, err := stdin().ReadString('\n')
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("reading %s: %w", what, err)
	}
	return strings.TrimSpace(line), nil
}
